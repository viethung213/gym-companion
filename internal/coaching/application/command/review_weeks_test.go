package command

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/guardrail"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/coaching/domain/service"
	"github.com/viethung213/gym-companion/internal/coaching/domain/taxonomy"
)

// weekOneEnd is when week 1 of reviewFixture is over (UTC roadmap).
func weekOneEnd() time.Time { return time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC) }

// weekTwoEnd is when week 2 of reviewFixtureN is over (UTC roadmap).
func weekTwoEnd() time.Time { return time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC) }

// reviewFixture is a 2-week UTC roadmap from Mon 2026-11-02: three scheduled
// training sessions a week (Mon/Wed/Fri 18:00) plus a recovery session in week 1.
func reviewFixture(t *testing.T) *roadmap.Roadmap {
	t.Helper()
	return reviewFixtureN(t, 2)
}

func reviewFixtureN(t *testing.T, numWeeks int) *roadmap.Roadmap {
	t.Helper()
	start := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	phases := []roadmap.Phase{roadmap.PhaseAccumulation, roadmap.PhaseOverload, roadmap.PhasePeak, roadmap.PhaseDeload}
	rpes := []float32{6.5, 7.5, 8.5, 5.5}

	weeks := make([]*roadmap.WeekPlan, 0, numWeeks)
	for wi := range numWeeks {
		ws := start.AddDate(0, 0, 7*wi)
		wid := "w" + string(rune('1'+wi))
		var days []*roadmap.DayPlan
		for di, offset := range []int{0, 2, 4} {
			date := ws.AddDate(0, 0, offset)
			did := wid + "-d" + string(rune('0'+di))
			sessions := []*roadmap.SessionPlan{reviewSession(t, wid+"-s"+string(rune('0'+di)), did, wid, date,
				roadmap.SessionKindTraining, rpes[wi])}
			if wi == 0 && di == 2 {
				sessions = append(sessions, reviewSession(t, "w1-rec", did, wid, date, roadmap.SessionKindRecovery, 3))
			}
			day, err := roadmap.RehydrateDayPlan(&roadmap.DayPlanInfo{
				DayPlanID: did, WeekPlanID: wid, RoadmapID: "rm-r", UserID: "u-r", ScheduledDate: date,
			}, sessions)
			if err != nil {
				t.Fatal(err)
			}
			days = append(days, day)
		}
		w, err := roadmap.RehydrateWeekPlan(&roadmap.WeekPlanInfo{
			WeekPlanID: wid, RoadmapID: "rm-r", UserID: "u-r", WeekNumber: int32(wi + 1),
			Phase: phases[wi], TargetRPE: rpes[wi], StartDate: ws, EndDate: ws.AddDate(0, 0, 7),
		}, days)
		if err != nil {
			t.Fatal(err)
		}
		weeks = append(weeks, w)
	}

	rm, err := roadmap.RehydrateRoadmap(&roadmap.Info{
		RoadmapID: "rm-r", UserID: "u-r", Status: roadmap.StatusActive,
		StartDate: start, EndDate: start.AddDate(0, 0, 28), CreatedAt: start,
	}, weeks)
	if err != nil {
		t.Fatal(err)
	}
	return rm
}

func reviewSession(t *testing.T, id, dayID, weekID string, date time.Time, kind roadmap.SessionKind, rpe float32) *roadmap.SessionPlan {
	t.Helper()
	sp, err := roadmap.NewSessionPlan(&roadmap.SessionPlanInfo{
		SessionPlanID: id, DayPlanID: dayID, WeekPlanID: weekID, RoadmapID: "rm-r", UserID: "u-r",
		ScheduledDate: date, SlotTime: "18:00-19:00", EstimatedDurationMinutes: 60, Kind: kind,
		Prescription: roadmap.WorkoutPrescription{MainExercises: []roadmap.PrescribedExercise{{
			ExerciseID: "ex-1", ExerciseName: "Squat", TargetSets: 3, TargetReps: 8, TargetWeight: 60, TargetRPE: rpe,
		}}},
	}, date)
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

// complete marks the given week-1 sessions done with the given SCR and ΔRPE.
func complete(t *testing.T, rm *roadmap.Roadmap, scr, delta float32, ids ...string) {
	t.Helper()
	for _, id := range ids {
		s, ok := rm.FindSession(id)
		if !ok {
			t.Fatalf("no session %s", id)
		}
		if err := s.MarkCompleted(scr, delta, weekOneEnd().Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
}

// adaptingAgent rewrites upcoming pending sessions and remembers the decision.
type adaptingAgent struct {
	fakeCoachAgent
	rm       *roadmap.Roadmap
	asOf     time.Time
	decision *service.AdaptationDecision // nil until Adapt is called
	failures int                         // Adapt fails this many times first, as when the model is overloaded
}

func (a *adaptingAgent) Adapt(_ context.Context, _ string, decision *service.AdaptationDecision) ([]*roadmap.SessionPlanInfo, error) {
	if a.failures > 0 {
		a.failures--
		return nil, errors.New("model overloaded")
	}
	a.decision = decision
	at := a.asOf
	if at.IsZero() {
		at = weekOneEnd()
	}
	pending := a.rm.UpcomingPendingSessions(at)
	drafts := make([]*roadmap.SessionPlanInfo, 0, len(pending))
	for _, s := range pending {
		info := s.Info()
		info.Reasoning = "adapted"
		drafts = append(drafts, &info)
	}
	return drafts, nil
}

func newReviewHandler(rm *roadmap.Roadmap, now time.Time) (*ReviewWeeksHandler, *adaptingAgent, *memRepo) {
	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: now}
	agent := &adaptingAgent{rm: rm}
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, agent,
		guardrail.NewEngine(service.NewOverloadValidator(), nil, nil), zoneProfiles{loc: time.UTC}, &captureOutbox{}, clock, nil,
		barbellCatalog(), nil)
	return NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock), agent, repo
}

// barbellCatalog resolves every exercise to a barbell lift.
func barbellCatalog() *exerciseCatalogMock {
	return &exerciseCatalogMock{fn: func(_ context.Context, id string) (port.Exercise, error) {
		return port.Exercise{ExerciseID: id, Name: id, PrimaryMuscle: taxonomy.MuscleGroupQuadriceps,
			Equipment: taxonomy.EquipmentBarbell, Level: taxonomy.LevelIntermediate, MeasurementType: "REPS"}, nil
	}}
}

// A fully trained week that felt noticeably lighter than planned (ΔRPE <= -1.0)
// progresses the remaining sessions deterministically in Go without calling the agent.
func TestReviewWeeks_CompletedWeekProgressesLoad(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, -1.5, "w1-s0", "w1-s1", "w1-s2")
	h, agent, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))

	res, err := h.Handle(context.Background(), "rm-r")
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(res.DueWeeks) != 1 || res.DueWeeks[0] != 1 {
		t.Fatalf("closed weeks = %v, want [1]", res.DueWeeks)
	}
	m := res.Metrics[0]
	if m.TotalSessions != 3 || m.SCR != 100 {
		t.Errorf("metrics = %+v, want 3 training sessions (recovery left out) at SCR 100", m)
	}
	if res.Adaptation == nil || res.Adaptation.Decision.Kind != service.AdaptationIncreaseLoad {
		t.Fatalf("adaptation = %+v, want IncreaseLoad", res.Adaptation)
	}
	if agent.decision != nil {
		t.Errorf("agent called with %+v, want deterministic IncreaseLoad without calling the model", agent.decision)
	}
	if s, _ := rm.FindSession("w2-s0"); s.Info().Prescription.MainExercises[0].TargetReps != 10 {
		t.Errorf("week 2 reps = %d, want 10 after deterministic progression", s.Info().Prescription.MainExercises[0].TargetReps)
	}
}

// Sessions left pending when the week ends were missed: they become SKIPPED
// and count as 0% done. One session out of three is no reason to adapt.
func TestReviewWeeks_MissedSessionsAreSkipped(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, 0, "w1-s0")
	h, agent, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))

	res, err := h.Handle(context.Background(), "rm-r")
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	for _, id := range []string{"w1-s1", "w1-s2", "w1-rec"} {
		if s, _ := rm.FindSession(id); s.Status() != roadmap.SessionPlanStatusSkipped {
			t.Errorf("%s = %s, want SKIPPED", id, s.Status())
		}
	}
	if got := res.Metrics[0].SCR; math.Abs(got-100.0/3) > 0.01 {
		t.Errorf("SCR = %v, want 33.3", got)
	}
	if res.Adaptation == nil || res.Adaptation.Decision.Kind != service.AdaptationNoOp || agent.decision != nil {
		t.Errorf("adaptation = %+v, agent got %+v: want a no-op without calling the agent", res.Adaptation, agent.decision)
	}
}

// Three sessions felt at RPE 9 (target 6.5 + 2.5) mean excessive fatigue:
// deloads only the next week (week 2) deterministically without calling the model,
// leaving week 3 PEAK untouched.
func TestReviewWeeks_ExhaustingWeekUnloads(t *testing.T) {
	rm := reviewFixtureN(t, 3)
	complete(t, rm, 100, 2.5, "w1-s0", "w1-s1", "w1-s2")
	h, agent, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))

	res, err := h.Handle(context.Background(), "rm-r")
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if res.Metrics[0].HighRPESessions != 3 {
		t.Errorf("high-RPE sessions = %d, want 3", res.Metrics[0].HighRPESessions)
	}
	if res.Adaptation == nil || res.Adaptation.Decision.Kind != service.AdaptationTriggerDeload {
		t.Fatalf("adaptation = %+v, want TriggerDeload", res.Adaptation)
	}
	if agent.decision != nil {
		t.Errorf("agent called with %+v, want deterministic TriggerDeload without calling the model", agent.decision)
	}
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2"} {
		s, _ := rm.FindSession(id)
		m := s.Info().Prescription.MainExercises[0]
		if m.TargetSets != 2 || m.TargetWeight != 52.5 || m.TargetRPE != 7.0 {
			t.Errorf("%s = %d sets %.1f kg RPE %.1f, want 2 sets 52.5 kg RPE 7.0", id, m.TargetSets, m.TargetWeight, m.TargetRPE)
		}
	}
	// Week 3 PEAK must not be cut by week 1's fatigue deload.
	if s, _ := rm.FindSession("w3-s0"); s.MainSets() != 3 || s.Info().Prescription.MainExercises[0].TargetWeight != 60 {
		t.Errorf("w3-s0 = %+v, want week 3 PEAK untouched", s.Info().Prescription.MainExercises[0])
	}
}

// A week closes only after the grace period, and never twice.
func TestReviewWeeks_GraceAndIdempotence(t *testing.T) {
	rm := reviewFixture(t)
	early, _, _ := newReviewHandler(rm, weekOneEnd().Add(time.Hour))
	if res, err := early.Handle(context.Background(), "rm-r"); err != nil || len(res.DueWeeks) != 0 {
		t.Fatalf("within the grace period: closed %v, err %v", res.DueWeeks, err)
	}

	h, _, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))
	if _, err := h.Handle(context.Background(), "rm-r"); err != nil {
		t.Fatal(err)
	}
	again, err := h.Handle(context.Background(), "rm-r")
	if err != nil || len(again.DueWeeks) != 0 {
		t.Errorf("second review closed %v (err %v), want nothing", again.DueWeeks, err)
	}
}

// A failed adaptation (model overloaded on ExpressFormat) leaves the weeks open,
// so the next run retries with the same metrics; weeks are stamped only once it worked.
func TestReviewWeeks_FailedAdaptationIsRetried(t *testing.T) {
	rm := reviewFixtureN(t, 3)
	// Two consecutive weeks with SCR < 50% (0/3 sessions done) trigger ExpressFormat (calls AI).
	h, agent, _ := newReviewHandler(rm, weekTwoEnd().Add(7*time.Hour))
	agent.asOf = weekTwoEnd()
	agent.failures = 1

	first, err := h.Handle(context.Background(), "rm-r")
	if err == nil || !first.Deferred {
		t.Fatalf("first run: err %v deferred %v, want a deferred failure", err, first.Deferred)
	}
	if rm.Weeks()[1].Reviewed() {
		t.Fatal("week 2 stamped reviewed although its adaptation failed")
	}

	second, err := h.Handle(context.Background(), "rm-r")
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if second.Adaptation == nil || second.Adaptation.Decision.Kind != service.AdaptationProposeExpressFormat {
		t.Fatalf("retry adaptation = %+v, want ProposeExpressFormat", second.Adaptation)
	}
	if !rm.Weeks()[1].Reviewed() {
		t.Error("week 2 not stamped after a successful retry")
	}
}

// Past the retry window the week closes anyway, so a lasting outage does not
// keep calling the model every run.
func TestReviewWeeks_GivesUpAfterRetryWindow(t *testing.T) {
	rm := reviewFixtureN(t, 3)
	h, agent, _ := newReviewHandler(rm, weekTwoEnd().Add(adaptRetryWindow+time.Hour))
	agent.asOf = weekTwoEnd()
	agent.failures = 1

	res, err := h.Handle(context.Background(), "rm-r")
	if err == nil || res.Deferred {
		t.Fatalf("err %v deferred %v, want the failure reported but not deferred", err, res.Deferred)
	}
	if !rm.Weeks()[1].Reviewed() {
		t.Error("week 2 left open past the retry window")
	}
}

// A week trained in full without any RPE gives no effort signal: the plan is
// held. Reading the missing ΔRPE as 0 ("on target") would raise the load every
// week with nothing to back it.
func TestReviewWeeks_UnratedWeekHoldsThePlan(t *testing.T) {
	rm := reviewFixture(t)
	for _, id := range []string{"w1-s0", "w1-s1", "w1-s2"} {
		s, _ := rm.FindSession(id)
		if err := s.MarkCompletedUnrated(100, weekOneEnd().Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	h, _, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))

	res, err := h.Handle(context.Background(), "rm-r")
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if m := res.Metrics[0]; m.SCR != 100 || !m.EffortUnreported {
		t.Errorf("metrics = %+v, want SCR 100 with effort unreported", m)
	}
	if res.Adaptation == nil || res.Adaptation.Decision.Kind != service.AdaptationNoOp {
		t.Errorf("adaptation = %+v, want the plan held (NoOp)", res.Adaptation)
	}
}

// The weeks reviewed are stamped in the same save as the adaptation, so a
// review whose own stamping fails is not adapted a second time on retry.
func TestReviewWeeks_AdaptationStampsTheWeek(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, -1.5, "w1-s0", "w1-s1", "w1-s2")
	h, agent, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))
	if _, err := h.Handle(context.Background(), "rm-r"); err != nil {
		t.Fatal(err)
	}
	if !rm.Weeks()[0].Reviewed() {
		t.Fatal("week 1 not stamped")
	}

	// Replay the adaptation for week 1, as a retry would: nothing is applied.
	agent.decision = nil
	again, err := h.adapt.Handle(context.Background(), ApplyAdaptiveCycleCommand{
		UserID: "u-r", Metrics: []service.WeeklyMetrics{{WeekNumber: 1, SCR: 100, AvgDeltaRPE: -1.5, TotalSessions: 3}},
		ReviewedWeekIDs: []string{rm.Weeks()[0].ID()},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !again.AlreadyApplied || agent.decision != nil {
		t.Errorf("replay: AlreadyApplied %v, agent got %+v; want a no-op", again.AlreadyApplied, agent.decision)
	}
}

// When the newest due week had no scheduled training, the latest metrics are an
// older week that was already adapted to: it must not be applied again.
func TestReviewWeeks_NoAdaptationWithoutMetricsForTheNewestWeek(t *testing.T) {
	rm := reviewFixture(t)
	h, agent, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))
	res := &ReviewWeeksResult{Metrics: []service.WeeklyMetrics{{WeekNumber: 1, SCR: 100, TotalSessions: 3}}}

	err := h.runAdaptation(context.Background(), rm, []*roadmap.WeekPlan{rm.Weeks()[1]}, res, weekOneEnd())
	if err != nil || res.Adaptation != nil || agent.decision != nil {
		t.Errorf("err %v adaptation %+v agent got %+v; want nothing applied", err, res.Adaptation, agent.decision)
	}
}

// RPE is relative to the plan: sessions felt just under one RPE above their
// target are hard but on plan, one RPE above is a fatigue signal.
func TestReviewWeeks_HighRPEIsRelativeToThePlan(t *testing.T) {
	for _, tc := range []struct {
		delta float32
		high  int
	}{{0.9, 0}, {1.0, 3}} {
		rm := reviewFixture(t)
		complete(t, rm, 100, tc.delta, "w1-s0", "w1-s1", "w1-s2")
		h, _, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))

		res, err := h.Handle(context.Background(), "rm-r")
		if err != nil {
			t.Fatalf("Handle: %v", err)
		}
		if got := res.Metrics[0].HighRPESessions; got != tc.high {
			t.Errorf("ΔRPE %+.1f over target 6.5: high-RPE sessions = %d, want %d", tc.delta, got, tc.high)
		}
	}
}

// A session stopped for pain is left out of the week: the app promises it
// does not count against the athlete. Stopped for lack of time, it counts.
func TestReviewWeeks_PainStopIsLeftOut(t *testing.T) {
	for _, tc := range []struct {
		reason string
		scr    float64
	}{{"pain: lower back", 100}, {"out-of-time", 200.0 / 3}} {
		rm := reviewFixture(t)
		complete(t, rm, 100, 0, "w1-s0", "w1-s1")
		s, _ := rm.FindSession("w1-s2")
		if err := s.MarkAborted(tc.reason); err != nil {
			t.Fatal(err)
		}
		h, _, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))

		res, err := h.Handle(context.Background(), "rm-r")
		if err != nil {
			t.Fatalf("Handle: %v", err)
		}
		if got := res.Metrics[0].SCR; math.Abs(got-tc.scr) > 0.01 {
			t.Errorf("%q: SCR = %v, want %v", tc.reason, got, tc.scr)
		}
	}
}

// A week trained as planned progresses the rest of the block by the rules,
// not by the model: week 2's barbell squat, 3 x 8 at 60 kg, gains reps in the
// hypertrophy range (8 -> 10) at the same load, whatever the model sent back.
func TestReviewWeeks_ProgressionFollowsTheRules(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, -1.5, "w1-s0", "w1-s1", "w1-s2")
	h, _, _ := newReviewHandler(rm, weekOneEnd().Add(8*time.Hour))

	res, err := h.Handle(context.Background(), "rm-r")
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if res.Adaptation == nil || res.Adaptation.Decision.Kind != service.AdaptationIncreaseLoad {
		t.Fatalf("adaptation = %+v, want IncreaseLoad", res.Adaptation)
	}
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2"} {
		s, _ := rm.FindSession(id)
		m := s.Info().Prescription.MainExercises[0]
		if m.TargetSets != 3 || m.TargetReps != 10 || m.TargetWeight != 60 {
			t.Errorf("%s: %dx%d at %.1f kg, want 3x10 at 60 kg", id, m.TargetSets, m.TargetReps, m.TargetWeight)
		}
	}
}

// An exercise an injury limits keeps its load: progression never adds work to
// an injured area (a mild knee injury touches the barbell squat).
func TestReviewWeeks_ProgressionHoldsAnInjuredExercise(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, -1.5, "w1-s0", "w1-s1", "w1-s2")
	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekOneEnd().Add(8 * time.Hour)}
	knee := injuredProfiles{loc: time.UTC, injuries: []port.InjuryStatus{
		{Region: taxonomy.JointRegionKnee, Severity: taxonomy.InjurySeverityMild},
	}}
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, &adaptingAgent{rm: rm},
		guardrail.NewEngine(service.NewOverloadValidator(), nil, nil), knee, &captureOutbox{}, clock, nil,
		barbellCatalog(), nil)

	if _, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r"); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	s, _ := rm.FindSession("w2-s0")
	if m := s.Info().Prescription.MainExercises[0]; m.TargetReps != 8 || m.TargetWeight != 60 {
		t.Errorf("injured squat %dx%d at %.1f kg, want held at 3x8 60 kg", m.TargetSets, m.TargetReps, m.TargetWeight)
	}
}

// Without a record the progressed load stays within the bound generation
// uses (UnrecordedLoadFactor x bodyweight): a 70 kg athlete at the top of the
// rep range on a 105 kg lift does not step past 105 kg.
func TestReviewWeeks_ProgressionWithoutARecordStaysUnderTheBodyweightBound(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, -1.5, "w1-s0", "w1-s1", "w1-s2")
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetWeight, p.MainExercises[0].TargetReps = 105, 12
		if err := s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekOneEnd()); err != nil {
			t.Fatal(err)
		}
	}
	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekOneEnd().Add(8 * time.Hour)}
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, &adaptingAgent{rm: rm},
		guardrail.NewEngine(service.NewOverloadValidator(), nil, nil), weighedProfiles{kg: 70}, &captureOutbox{}, clock, nil,
		barbellCatalog(), nil)

	if _, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r"); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	s, _ := rm.FindSession("w2-s0")
	if m := s.Info().Prescription.MainExercises[0]; m.TargetWeight != 105 {
		t.Errorf("load %.1f kg, want held at 105 kg (1.5 x 70 kg)", m.TargetWeight)
	}
}

// weighedProfiles reports a profile with the given bodyweight.
type weighedProfiles struct{ kg float64 }

func (p weighedProfiles) GetProfile(_ context.Context, userID string) (port.Profile, error) {
	return port.Profile{UserID: userID, Location: time.UTC, WeightKg: p.kg}, nil
}

// A failed personal-record read holds the loads (reps still climb): without
// the record ceiling a load step could be refused by the guardrail, whose own
// read may succeed, failing the whole adaptation.
func TestReviewWeeks_ProgressionHoldsLoadsWhenRecordsAreUnavailable(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, -1.5, "w1-s0", "w1-s1", "w1-s2")
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetReps = 12 // top of the range: next is a load step
		if err := s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekOneEnd()); err != nil {
			t.Fatal(err)
		}
	}
	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekOneEnd().Add(8 * time.Hour)}
	unavailable := func(context.Context, string) map[string]float64 { return nil }
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, &adaptingAgent{rm: rm},
		guardrail.NewEngine(service.NewOverloadValidator(), nil, nil), zoneProfiles{loc: time.UTC}, &captureOutbox{}, clock, nil,
		barbellCatalog(), unavailable)

	if _, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r"); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	s, _ := rm.FindSession("w2-s0")
	if m := s.Info().Prescription.MainExercises[0]; m.TargetWeight != 60 || m.TargetReps != 12 {
		t.Errorf("%dx%d at %.1f kg, want held at 3x12 60 kg", m.TargetSets, m.TargetReps, m.TargetWeight)
	}
}

// Even without calling AI, upcoming DELOAD, already-Eased, and injury-limited
// lines that exceed BR-AC-02 (+30% over PR) are clamped to a real load step
// before the guardrail runs so the weekly adaptation succeeds.
func TestReviewWeeks_ClampsOverCeilingOnDeloadEasedAndInjured(t *testing.T) {
	rm := reviewFixtureN(t, 4)
	complete(t, rm, 100, -1.5, "w1-s0", "w1-s1", "w1-s2")
	// Set an already-eased session in week 2, an over-ceiling peak in week 3,
	// and an over-ceiling DELOAD in week 4 (PR = 12 kg -> ceiling 15.6 kg -> dumbbell step 2 -> 14 kg).
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2", "w3-s0", "w3-s1", "w3-s2", "w4-s0", "w4-s1", "w4-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetWeight = 16
		p.MainExercises[0].TargetReps = 10
		if err := s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekOneEnd()); err != nil {
			t.Fatal(err)
		}
	}
	w2s0, _ := rm.FindSession("w2-s0")
	if _, err := rm.EaseUpcoming(map[string]float32{"ex-1": 2}, weekOneEnd().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Restore w2-s0 weight to 16 kg while keeping it Eased to prove ClampUpcomingLoads covers Eased sessions.
	pEased := w2s0.Info().Prescription
	pEased.MainExercises[0].TargetWeight = 16
	if err := w2s0.RewritePrescription(pEased, w2s0.Info().TargetMuscleGroups, w2s0.Info().Reasoning, weekOneEnd()); err != nil {
		t.Fatal(err)
	}

	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekOneEnd().Add(8 * time.Hour)}
	prs := func(context.Context, string) map[string]float64 { return map[string]float64{"ex-1": 12} }
	dbCat := &exerciseCatalogMock{fn: func(_ context.Context, id string) (port.Exercise, error) {
		return port.Exercise{ExerciseID: id, Name: id, PrimaryMuscle: taxonomy.MuscleGroupQuadriceps,
			Equipment: taxonomy.EquipmentDumbbell, Level: taxonomy.LevelBeginner, MeasurementType: "REPS"}, nil
	}}
	knee := injuredProfiles{loc: time.UTC, injuries: []port.InjuryStatus{
		{Region: taxonomy.JointRegionKnee, Severity: taxonomy.InjurySeverityMild},
	}}
	// Mild knee injury caps RPE <= 7; lower week 2/3 RPE to 7 so only BR-AC-02 is tested here.
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2", "w3-s0", "w3-s1", "w3-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetRPE = 7
		_ = s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekOneEnd())
	}
	_ = repo.Save(context.Background(), rm)

	agent := &adaptingAgent{rm: rm}
	guard := guardrail.NewEngine(service.NewOverloadValidator(), dbCat, prs)
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, agent, guard, knee, &captureOutbox{}, clock, nil, dbCat, prs)

	if _, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r"); err != nil {
		t.Fatalf("Handle failed (guardrail rejected over-ceiling line): %v", err)
	}
	if agent.decision != nil {
		t.Errorf("agent called with %+v, want 0 AI calls", agent.decision)
	}
	for _, id := range []string{"w2-s0", "w3-s0", "w4-s0"} {
		s, _ := rm.FindSession(id)
		if w := s.Info().Prescription.MainExercises[0].TargetWeight; w != 14 {
			t.Errorf("%s weight = %.1f kg, want 14.0 kg (clamped from 16 kg to dumbbell step under 15.6 kg)", id, w)
		}
	}
}

// When deterministic adaptation changes nothing (e.g. every upcoming session is
// already eased), the week is still stamped reviewed, but RoadmapAdjusted is not emitted.
func TestReviewWeeks_NoChangesDoesNotEmitRoadmapAdjusted(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, 2.5, "w1-s0", "w1-s1", "w1-s2")
	if _, err := rm.EaseUpcoming(map[string]float32{"ex-1": 2.5}, weekOneEnd().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekOneEnd().Add(8 * time.Hour)}
	outbox := &captureOutbox{}
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, &adaptingAgent{rm: rm},
		guardrail.NewEngine(service.NewOverloadValidator(), nil, nil), zoneProfiles{loc: time.UTC}, outbox, clock, nil,
		barbellCatalog(), nil)

	if _, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r"); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !rm.Weeks()[0].Reviewed() {
		t.Error("week 1 must still be stamped reviewed")
	}
	if len(outbox.events) != 0 {
		t.Errorf("outbox events = %v, want none when no session changed", outbox.events)
	}
}

// High fatigue (TriggerDeload) eases only week 2, but ClampUpcomingLoads still
// clamps untouched week 3 PEAK and week 4 DELOAD so BR-AC-02 approves the plan
// with 0 AI calls and emits RoadmapAdjusted.
func TestReviewWeeks_TriggerDeloadClampsUntouchedPeakAndDeloadWeeks(t *testing.T) {
	rm := reviewFixtureN(t, 4)
	complete(t, rm, 100, 2.5, "w1-s0", "w1-s1", "w1-s2")
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2", "w3-s0", "w3-s1", "w3-s2", "w4-s0", "w4-s1", "w4-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetWeight = 16
		p.MainExercises[0].TargetReps = 10
		if err := s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekOneEnd()); err != nil {
			t.Fatal(err)
		}
	}
	// Keep week 4 DELOAD within BR-AC-11 (PEAK = 9 sets -> DELOAD <= 6 sets).
	for _, id := range []string{"w4-s0", "w4-s1", "w4-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetSets = 2
		_ = s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekOneEnd())
	}

	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekOneEnd().Add(8 * time.Hour)}
	prs := func(context.Context, string) map[string]float64 { return map[string]float64{"ex-1": 12} }
	dbCat := &exerciseCatalogMock{fn: func(_ context.Context, id string) (port.Exercise, error) {
		return port.Exercise{ExerciseID: id, Name: id, PrimaryMuscle: taxonomy.MuscleGroupQuadriceps,
			Equipment: taxonomy.EquipmentDumbbell, Level: taxonomy.LevelBeginner, MeasurementType: "REPS"}, nil
	}}
	outbox := &captureOutbox{}
	agent := &adaptingAgent{rm: rm}
	guard := guardrail.NewEngine(service.NewOverloadValidator(), dbCat, prs)
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, agent, guard, zoneProfiles{loc: time.UTC}, outbox, clock, nil, dbCat, prs)

	res, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r")
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if res.Adaptation == nil || res.Adaptation.Decision.Kind != service.AdaptationTriggerDeload {
		t.Fatalf("adaptation = %+v, want TriggerDeload", res.Adaptation)
	}
	if agent.decision != nil {
		t.Errorf("agent called with %+v, want 0 AI calls", agent.decision)
	}
	if len(outbox.events) != 1 {
		t.Errorf("outbox events = %d, want 1 RoadmapAdjusted", len(outbox.events))
	}
	// Week 2: deloaded (-30% sets: 3 -> 2, -10% weight: 16 -> 14, RPE 7.0).
	w2, _ := rm.FindSession("w2-s0")
	if m := w2.Info().Prescription.MainExercises[0]; m.TargetSets != 2 || m.TargetWeight != 14 || m.TargetRPE != 7.0 {
		t.Errorf("w2-s0 = %+v, want 2 sets 14.0 kg RPE 7.0", m)
	}
	// Week 3 PEAK & Week 4 DELOAD: sets untouched by DeloadNextWeek, but weight clamped 16 -> 14 kg.
	w3, _ := rm.FindSession("w3-s0")
	if m := w3.Info().Prescription.MainExercises[0]; m.TargetSets != 3 || m.TargetWeight != 14 {
		t.Errorf("w3-s0 = %+v, want 3 sets (untouched) and 14.0 kg (clamped)", m)
	}
	w4, _ := rm.FindSession("w4-s0")
	if m := w4.Info().Prescription.MainExercises[0]; m.TargetSets != 2 || m.TargetWeight != 14 {
		t.Errorf("w4-s0 = %+v, want 2 sets and 14.0 kg (clamped)", m)
	}
}

// When week 2 finishes with high fatigue, DeloadNextWeek cuts week 3 PEAK sets
// by 30%, which lowers the BR-AC-11 allowance for week 4 DELOAD. FitDeloadVolume
// must trim week 4 DELOAD before guardrail.Check runs so the cycle succeeds.
func TestReviewWeeks_DeloadOnPeakTrimsDeloadWeekForBRAC11(t *testing.T) {
	rm := reviewFixtureN(t, 4)
	complete(t, rm, 100, 0, "w1-s0", "w1-s1", "w1-s2")
	if err := rm.MarkReviewed(rm.Weeks()[0].ID(), weekOneEnd()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2"} {
		s, _ := rm.FindSession(id)
		if err := s.MarkCompleted(100, 2.5, weekTwoEnd().Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	// Week 3 PEAK = 3 x 4 = 12 sets; Week 4 DELOAD = 3 x 2 = 6 sets (<= 70% of 12 = 8).
	// After DeloadNextWeek cuts each PEAK session 4 -> 2 (total 6 sets), DELOAD allowance drops to floor(6*0.7) = 4.
	for _, id := range []string{"w3-s0", "w3-s1", "w3-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetSets = 4
		_ = s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekTwoEnd())
	}
	for _, id := range []string{"w4-s0", "w4-s1", "w4-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetSets = 2
		_ = s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekTwoEnd())
	}

	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekTwoEnd().Add(8 * time.Hour)}
	outbox := &captureOutbox{}
	agent := &adaptingAgent{rm: rm}
	guard := guardrail.NewEngine(service.NewOverloadValidator(), barbellCatalog(), nil)
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, agent, guard, zoneProfiles{loc: time.UTC}, outbox, clock, nil, barbellCatalog(), nil)

	if _, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r"); err != nil {
		t.Fatalf("Handle failed (BR-AC-11 should be satisfied by FitDeloadVolume): %v", err)
	}
	if agent.decision != nil {
		t.Errorf("agent called with %+v, want 0 AI calls", agent.decision)
	}
	if got := rm.WorkingSets(roadmap.PhasePeak); got != 6 {
		t.Errorf("PEAK sets = %d, want 6 after DeloadNextWeek", got)
	}
	if got := rm.WorkingSets(roadmap.PhaseDeload); got > 4 {
		t.Errorf("DELOAD sets = %d, want <= 4 (70%% of 6 PEAK sets)", got)
	}
	if len(outbox.events) != 1 {
		t.Errorf("outbox events = %d, want 1 RoadmapAdjusted", len(outbox.events))
	}
}

// When week 3 PEAK finishes with high fatigue and only week 4 DELOAD remains
// (within ceiling and volume allowance), DeloadNextWeek skips DELOAD, week 3 is
// stamped reviewed, and RoadmapAdjusted is not emitted.
func TestReviewWeeks_TriggerDeloadWhenOnlyDeloadWeekRemains(t *testing.T) {
	rm := reviewFixtureN(t, 4)
	weekThreeEnd := weekTwoEnd().AddDate(0, 0, 7)
	for _, wi := range []int{0, 1} {
		if err := rm.MarkReviewed(rm.Weeks()[wi].ID(), weekOneEnd()); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"w3-s0", "w3-s1", "w3-s2"} {
		s, _ := rm.FindSession(id)
		if err := s.MarkCompleted(100, 2.5, weekThreeEnd.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"w4-s0", "w4-s1", "w4-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetSets = 2
		_ = s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekThreeEnd)
	}

	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekThreeEnd.Add(8 * time.Hour)}
	outbox := &captureOutbox{}
	agent := &adaptingAgent{rm: rm}
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, agent,
		guardrail.NewEngine(service.NewOverloadValidator(), barbellCatalog(), nil), zoneProfiles{loc: time.UTC}, outbox, clock, nil,
		barbellCatalog(), nil)

	if _, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r"); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if agent.decision != nil {
		t.Errorf("agent called with %+v, want 0 AI calls", agent.decision)
	}
	if !rm.Weeks()[2].Reviewed() {
		t.Error("week 3 must be stamped reviewed")
	}
	if got := rm.WorkingSets(roadmap.PhaseDeload); got != 6 {
		t.Errorf("DELOAD sets = %d, want untouched 6", got)
	}
	if len(outbox.events) != 0 {
		t.Errorf("outbox events = %v, want none when only DELOAD remains untouched", outbox.events)
	}
}

// When catalog.GetByID fails for an exercise, ClampUpcomingLoads falls back to
// 0.5 kg increments (16 kg with ceiling 15.6 -> 15.5 kg) so guardrail BR-AC-02
// still approves without failing the weekly review.
func TestReviewWeeks_CatalogErrorFallsBackToHalfKgClamp(t *testing.T) {
	rm := reviewFixture(t)
	complete(t, rm, 100, -1.5, "w1-s0", "w1-s1", "w1-s2")
	for _, id := range []string{"w2-s0", "w2-s1", "w2-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetWeight = 16
		_ = s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekOneEnd())
	}

	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekOneEnd().Add(8 * time.Hour)}
	prs := func(context.Context, string) map[string]float64 { return map[string]float64{"ex-1": 12} }
	brokenCat := &exerciseCatalogMock{fn: func(context.Context, string) (port.Exercise, error) {
		return port.Exercise{}, errors.New("catalog unavailable")
	}}
	outbox := &captureOutbox{}
	guard := guardrail.NewEngine(service.NewOverloadValidator(), nil, prs)
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, &adaptingAgent{rm: rm}, guard, zoneProfiles{loc: time.UTC}, outbox, clock, nil, brokenCat, prs)

	if _, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r"); err != nil {
		t.Fatalf("Handle failed on catalog error: %v", err)
	}
	s, _ := rm.FindSession("w2-s0")
	if got := s.Info().Prescription.MainExercises[0].TargetWeight; got != 15.5 {
		t.Errorf("weight = %.1f kg, want 15.5 kg (0.5 kg fallback clamp under 15.6 kg ceiling)", got)
	}
	if len(outbox.events) != 1 {
		t.Errorf("outbox events = %d, want 1 RoadmapAdjusted", len(outbox.events))
	}
}

// ExpressFormat still invokes the AI agent, and ClampUpcomingLoads clamps any
// over-ceiling weight returned by the AI before guardrail.Check runs.
func TestReviewWeeks_ExpressFormatCallsAIAndClampsOverCeilingDraft(t *testing.T) {
	rm := reviewFixtureN(t, 3)
	for _, id := range []string{"w3-s0", "w3-s1", "w3-s2"} {
		s, _ := rm.FindSession(id)
		p := s.Info().Prescription
		p.MainExercises[0].TargetWeight = 16 // exceeds PR 12 * 1.3 = 15.6 kg
		_ = s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekTwoEnd())
	}

	repo := newMemRepo()
	_ = repo.Save(context.Background(), rm)
	clock := &fakeClock{t: weekTwoEnd().Add(8 * time.Hour)}
	prs := func(context.Context, string) map[string]float64 { return map[string]float64{"ex-1": 12} }
	dbCat := &exerciseCatalogMock{fn: func(_ context.Context, id string) (port.Exercise, error) {
		return port.Exercise{ExerciseID: id, Name: id, PrimaryMuscle: taxonomy.MuscleGroupQuadriceps,
			Equipment: taxonomy.EquipmentDumbbell, Level: taxonomy.LevelBeginner, MeasurementType: "REPS"}, nil
	}}
	outbox := &captureOutbox{}
	agent := &adaptingAgent{rm: rm, asOf: weekTwoEnd()}
	guard := guardrail.NewEngine(service.NewOverloadValidator(), dbCat, prs)
	adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, agent, guard, zoneProfiles{loc: time.UTC}, outbox, clock, nil, dbCat, prs)

	res, err := NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock).Handle(context.Background(), "rm-r")
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if res.Adaptation == nil || res.Adaptation.Decision.Kind != service.AdaptationProposeExpressFormat {
		t.Fatalf("adaptation = %+v, want ProposeExpressFormat", res.Adaptation)
	}
	if agent.decision == nil || agent.decision.Kind != service.AdaptationProposeExpressFormat {
		t.Fatalf("agent.decision = %+v, want ExpressFormat call to AI", agent.decision)
	}
	s, _ := rm.FindSession("w3-s0")
	if got := s.Info().Prescription.MainExercises[0].TargetWeight; got != 14 {
		t.Errorf("w3-s0 weight = %.1f kg, want 14.0 kg (clamped from AI draft 16 kg)", got)
	}
	if len(outbox.events) != 1 {
		t.Errorf("outbox events = %d, want 1 RoadmapAdjusted", len(outbox.events))
	}
}

// A realistic multi-exercise session mixing dumbbell, barbell, bodyweight, and
// timed holds progresses and deloads each modality according to its own rules.
func TestReviewWeeks_MixedEquipmentSessionProgressionAndDeload(t *testing.T) {
	mixedCatalog := &exerciseCatalogMock{fn: func(_ context.Context, id string) (port.Exercise, error) {
		switch id {
		case "db-lunge":
			return port.Exercise{ExerciseID: id, Equipment: taxonomy.EquipmentDumbbell, PrimaryMuscle: taxonomy.MuscleGroupQuadriceps, MeasurementType: "REPS"}, nil
		case "bb-squat":
			return port.Exercise{ExerciseID: id, Equipment: taxonomy.EquipmentBarbell, PrimaryMuscle: taxonomy.MuscleGroupQuadriceps, MeasurementType: "REPS"}, nil
		case "bw-bridge":
			return port.Exercise{ExerciseID: id, Equipment: taxonomy.EquipmentBodyOnly, PrimaryMuscle: taxonomy.MuscleGroupGlutes, MeasurementType: "REPS"}, nil
		default:
			return port.Exercise{ExerciseID: id, Equipment: taxonomy.EquipmentBodyOnly, PrimaryMuscle: taxonomy.MuscleGroupAbdominals, MeasurementType: "DURATION"}, nil
		}
	}}
	setupMixed := func(t *testing.T, delta float32) (*roadmap.Roadmap, *ReviewWeeksHandler, *adaptingAgent, *captureOutbox) {
		t.Helper()
		rm := reviewFixture(t)
		complete(t, rm, 100, delta, "w1-s0", "w1-s1", "w1-s2")
		for _, id := range []string{"w2-s0", "w2-s1", "w2-s2"} {
			s, _ := rm.FindSession(id)
			p := roadmap.WorkoutPrescription{MainExercises: []roadmap.PrescribedExercise{
				{ExerciseID: "db-lunge", ExerciseName: "DB Lunge", TargetSets: 3, TargetReps: 12, TargetWeight: 14, TargetRPE: 7.5},
				{ExerciseID: "bb-squat", ExerciseName: "BB Squat", TargetSets: 3, TargetReps: 8, TargetWeight: 60, TargetRPE: 7.5},
				{ExerciseID: "bw-bridge", ExerciseName: "Glute Bridge", TargetSets: 3, TargetReps: 12, TargetRPE: 7.5},
				{ExerciseID: "plank", ExerciseName: "Plank", TargetSets: 3, DurationSeconds: 30, TargetRPE: 7.5},
			}}
			if err := s.RewritePrescription(p, s.Info().TargetMuscleGroups, s.Info().Reasoning, weekOneEnd()); err != nil {
				t.Fatal(err)
			}
		}
		repo := newMemRepo()
		_ = repo.Save(context.Background(), rm)
		clock := &fakeClock{t: weekOneEnd().Add(8 * time.Hour)}
		outbox := &captureOutbox{}
		agent := &adaptingAgent{rm: rm}
		adapt := NewApplyAdaptiveCycleHandler(fakeTx{}, repo, agent,
			guardrail.NewEngine(service.NewOverloadValidator(), mixedCatalog, nil), zoneProfiles{loc: time.UTC}, outbox, clock, nil,
			mixedCatalog, nil)
		return rm, NewReviewWeeksHandler(fakeTx{}, repo, adapt, clock), agent, outbox
	}

	t.Run("IncreaseLoad progresses each modality", func(t *testing.T) {
		rm, h, agent, outbox := setupMixed(t, -1.5)
		if _, err := h.Handle(context.Background(), "rm-r"); err != nil {
			t.Fatalf("Handle: %v", err)
		}
		if agent.decision != nil {
			t.Errorf("want 0 AI calls, got %+v", agent.decision)
		}
		if len(outbox.events) != 1 {
			t.Errorf("outbox events = %d, want 1", len(outbox.events))
		}
		s, _ := rm.FindSession("w2-s0")
		m := s.Info().Prescription.MainExercises
		if m[0].TargetWeight != 16 || m[0].TargetReps != 8 {
			t.Errorf("db-lunge = %+v, want 16 kg x 8 (step +2 kg, reset to bottom of 8-12)", m[0])
		}
		if m[1].TargetWeight != 60 || m[1].TargetReps != 10 {
			t.Errorf("bb-squat = %+v, want 60 kg x 10 (+2 reps in 8-12)", m[1])
		}
		if m[2].TargetWeight != 0 || m[2].TargetReps != 14 {
			t.Errorf("bw-bridge = %+v, want bodyweight x 14 (+2 reps)", m[2])
		}
		if m[3].DurationSeconds != 35 || m[3].TargetReps != 0 {
			t.Errorf("plank = %+v, want 35s (+5s)", m[3])
		}
	})

	t.Run("TriggerDeload scales each modality", func(t *testing.T) {
		rm, h, agent, outbox := setupMixed(t, 2.5)
		if _, err := h.Handle(context.Background(), "rm-r"); err != nil {
			t.Fatalf("Handle: %v", err)
		}
		if agent.decision != nil {
			t.Errorf("want 0 AI calls, got %+v", agent.decision)
		}
		if len(outbox.events) != 1 {
			t.Errorf("outbox events = %d, want 1", len(outbox.events))
		}
		s, _ := rm.FindSession("w2-s0")
		m := s.Info().Prescription.MainExercises
		if s.MainSets() != 8 {
			t.Errorf("total sets = %d, want 8 (floor(12 * 0.7))", s.MainSets())
		}
		if m[0].TargetWeight != 12 || m[0].TargetRPE != 7.0 {
			t.Errorf("db-lunge = %+v, want 12 kg (step 2) RPE 7.0", m[0])
		}
		if m[1].TargetWeight != 52.5 || m[1].TargetRPE != 7.0 {
			t.Errorf("bb-squat = %+v, want 52.5 kg (step 2.5) RPE 7.0", m[1])
		}
		if m[2].TargetWeight != 0 || m[2].TargetReps != 12 {
			t.Errorf("bw-bridge = %+v, want 0 kg x 12 untouched", m[2])
		}
		if m[3].DurationSeconds != 30 || m[3].TargetWeight != 0 {
			t.Errorf("plank = %+v, want 30s untouched", m[3])
		}
	})
}
