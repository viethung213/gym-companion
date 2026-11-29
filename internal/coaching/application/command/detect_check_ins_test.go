package command

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	domainevent "github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// ---- fakes ----

// listRepo is a memRepo whose ListByUser filters by status, newest first.
type listRepo struct {
	*memRepo
	order []string
}

func (l *listRepo) ListByUser(_ context.Context, userID string, statuses []roadmap.Status, limit, _ int) ([]*roadmap.Roadmap, error) {
	var out []*roadmap.Roadmap
	for _, id := range l.order {
		r := l.byID[id]
		if r.UserID() != userID {
			continue
		}
		for _, st := range statuses {
			if r.Status() == st {
				out = append(out, r)
			}
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// memCheckIns stores copies like a database, so an in-memory mutation never reaches a row.
type memCheckIns struct{ byID map[string]*checkin.CheckIn }

func newMemCheckIns() *memCheckIns { return &memCheckIns{byID: map[string]*checkin.CheckIn{}} }

func (m *memCheckIns) Create(_ context.Context, c *checkin.CheckIn) error {
	info := c.Info()
	for _, o := range m.byID {
		if o.Info().UserID == info.UserID && o.Info().Status == checkin.StatusPending {
			return checkin.ErrOpenCheckInExists
		}
	}
	m.byID[info.ID] = cloneCheckIn(c)
	return nil
}

// Transition mirrors the conditional UPDATE: only a stored PENDING row moves.
func (m *memCheckIns) Transition(_ context.Context, c *checkin.CheckIn) error {
	info := c.Info()
	stored, ok := m.byID[info.ID]
	if !ok || stored.Info().Status != checkin.StatusPending {
		return checkin.ErrNotPending
	}
	m.byID[info.ID] = cloneCheckIn(c)
	return nil
}

func (m *memCheckIns) FindByID(_ context.Context, id string) (*checkin.CheckIn, error) {
	if c, ok := m.byID[id]; ok {
		return cloneCheckIn(c), nil
	}
	return nil, checkin.ErrNotFound
}

func (m *memCheckIns) FindPendingByUser(_ context.Context, userID string) (*checkin.CheckIn, error) {
	for _, c := range m.byID {
		if i := c.Info(); i.UserID == userID && i.Status == checkin.StatusPending {
			return cloneCheckIn(c), nil
		}
	}
	return nil, nil
}

func (m *memCheckIns) LatestByKind(_ context.Context, userID string, kind checkin.Kind) (*checkin.CheckIn, error) {
	var latest *checkin.CheckIn
	for _, c := range m.byID {
		i := c.Info()
		if i.UserID == userID && i.Kind == kind && (latest == nil || i.CreatedAt.After(latest.Info().CreatedAt)) {
			latest = c
		}
	}
	if latest == nil {
		return nil, nil
	}
	return cloneCheckIn(latest), nil
}

// ---- fixtures ----

const ciUser = "u-ci"

func ciNow() time.Time { return time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC) }

func ciDay(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

type ciSession struct {
	id     string
	date   time.Time
	status string // "pending", "skipped", "completed"
	kind   roadmap.SessionKind
	source roadmap.SessionPlanSource // "" = COACH_SCHEDULED
	doneAt time.Time                 // completion time; zero = the scheduled date
}

func ciRoadmap(t *testing.T, id string, status roadmap.Status, start time.Time, sessions ...ciSession) *roadmap.Roadmap {
	t.Helper()
	days := make([]*roadmap.DayPlan, 0, len(sessions))
	for i, cs := range sessions {
		did := id + "-d" + string(rune('a'+i))
		sp, err := roadmap.NewSessionPlan(&roadmap.SessionPlanInfo{
			SessionPlanID: cs.id, DayPlanID: did, WeekPlanID: id + "-w", RoadmapID: id, UserID: ciUser,
			ScheduledDate: cs.date, SlotTime: "17:30-19:00", EstimatedDurationMinutes: 60, Kind: cs.kind,
			Source: cs.source,
			Prescription: roadmap.WorkoutPrescription{MainExercises: []roadmap.PrescribedExercise{{
				ExerciseID: "ex", ExerciseName: "Squat", TargetSets: 3, TargetReps: 8, TargetRPE: 6,
			}}},
		}, cs.date)
		if err != nil {
			t.Fatal(err)
		}
		doneAt := cs.doneAt
		if doneAt.IsZero() {
			doneAt = cs.date
		}
		switch cs.status {
		case "skipped":
			err = sp.MarkSkipped()
		case "completed":
			err = sp.MarkCompleted(100, 0, doneAt)
		}
		if err != nil {
			t.Fatal(err)
		}
		day, err := roadmap.RehydrateDayPlan(&roadmap.DayPlanInfo{
			DayPlanID: did, WeekPlanID: id + "-w", RoadmapID: id, UserID: ciUser, ScheduledDate: cs.date,
		}, []*roadmap.SessionPlan{sp})
		if err != nil {
			t.Fatal(err)
		}
		days = append(days, day)
	}
	week, err := roadmap.RehydrateWeekPlan(&roadmap.WeekPlanInfo{
		WeekPlanID: id + "-w", RoadmapID: id, UserID: ciUser, WeekNumber: 1, Phase: roadmap.PhaseAccumulation,
		TargetRPE: 6.5, StartDate: start, EndDate: start.AddDate(0, 0, 28),
	}, days)
	if err != nil {
		t.Fatal(err)
	}
	rm, err := roadmap.RehydrateRoadmap(&roadmap.Info{
		RoadmapID: id, UserID: ciUser, Status: status, StartDate: start, EndDate: start.AddDate(0, 0, 28), CreatedAt: start,
	}, []*roadmap.WeekPlan{week})
	if err != nil {
		t.Fatal(err)
	}
	return rm
}

// threeMisses are skipped sessions on Nov 9, 11 and 13.
func threeMisses() []ciSession {
	return []ciSession{
		{"m1", ciDay(9), "skipped", "", "", time.Time{}}, {"m2", ciDay(11), "skipped", "", "", time.Time{}}, {"m3", ciDay(13), "skipped", "", "", time.Time{}},
	}
}

func upcoming() ciSession { return ciSession{"up", ciDay(19), "pending", "", "", time.Time{}} }

type ciEnv struct {
	h        *DetectCheckInsHandler
	repo     *listRepo
	checkIns *memCheckIns
	outbox   *captureOutbox
	clock    *fakeClock
}

func newCIEnv(rms ...*roadmap.Roadmap) *ciEnv {
	repo := &listRepo{memRepo: newMemRepo()}
	for _, r := range rms {
		_ = repo.Save(context.Background(), r)
		repo.order = append(repo.order, r.ID())
	}
	e := &ciEnv{repo: repo, checkIns: newMemCheckIns(), outbox: &captureOutbox{}, clock: &fakeClock{t: ciNow()}}
	e.h = NewDetectCheckInsHandler(fakeTx{}, repo, e.checkIns, e.outbox, e.clock, &incrIDs{})
	return e
}

func (e *ciEnv) seed(t *testing.T, id string, created time.Time, status checkin.Status) {
	t.Helper()
	c, err := checkin.NewMissedStreak(id, ciUser, []time.Time{ciDay(1)}, created)
	if err != nil {
		t.Fatal(err)
	}
	info := c.Info()
	info.Status = status
	e.checkIns.byID[id] = checkin.Rehydrate(&info)
}

func (e *ciEnv) run(t *testing.T) *DetectCheckInsResult {
	t.Helper()
	res, err := e.h.Handle(context.Background(), ciUser)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// ---- tests ----

func TestDetectCheckIns_ProposesOnThreeMisses(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(), upcoming())...))

	res := e.run(t)
	if res.Proposed == nil {
		t.Fatal("want a proposal")
	}
	info := res.Proposed.Info()
	if info.Status != checkin.StatusPending || info.Kind != checkin.KindMissedStreak {
		t.Errorf("got %s %s", info.Status, info.Kind)
	}
	want := []time.Time{ciDay(9), ciDay(11), ciDay(13)}
	if len(info.Evidence) != 3 {
		t.Fatalf("evidence %v", info.Evidence)
	}
	for i := range want {
		if !info.Evidence[i].Equal(want[i]) {
			t.Errorf("evidence[%d] = %v, want %v", i, info.Evidence[i], want[i])
		}
	}
	if saved, _ := e.checkIns.FindPendingByUser(context.Background(), ciUser); saved == nil {
		t.Error("check-in not saved")
	}
	if len(e.outbox.events) != 1 {
		t.Fatalf("events = %d, want 1", len(e.outbox.events))
	}
	ev, ok := e.outbox.events[0].(*domainevent.CheckInProposed)
	if !ok {
		t.Fatalf("event type %T", e.outbox.events[0])
	}
	if ev.CheckInID != info.ID || ev.UserID != ciUser || ev.Kind != string(checkin.KindMissedStreak) || !ev.ProposedAt.Equal(ciNow()) {
		t.Errorf("event %+v", ev)
	}
}

func TestDetectCheckIns_StreakSpansPreviousBlock(t *testing.T) {
	prev := ciRoadmap(t, "prev", roadmap.StatusCompleted, ciDay(1),
		ciSession{"p1", ciDay(3), "skipped", "", "", time.Time{}}, ciSession{"p2", ciDay(5), "skipped", "", "", time.Time{}})
	act := ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(9),
		ciSession{"a1", ciDay(10), "skipped", "", "", time.Time{}}, upcoming())
	e := newCIEnv(prev, act)

	res := e.run(t)
	if res.Proposed == nil {
		t.Fatal("want a proposal spanning both blocks")
	}
	if got := res.Proposed.Info().Evidence; len(got) != 3 || !got[0].Equal(ciDay(3)) {
		t.Errorf("evidence %v", got)
	}
}

func TestDetectCheckIns_NoEasableSessions_NoProposal(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(),
		ciSession{"rec", ciDay(19), "pending", roadmap.SessionKindRecovery, "", time.Time{}})...))

	if res := e.run(t); res.Proposed != nil {
		t.Error("no easable session, want no proposal")
	}
	if len(e.outbox.events) != 0 {
		t.Error("unexpected event")
	}
}

func TestDetectCheckIns_OpenProposal_NoNew(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(), upcoming())...))
	e.seed(t, "old", ciDay(16), checkin.StatusPending)

	res := e.run(t)
	if res.Proposed != nil || res.Withdrawn != 0 || len(e.checkIns.byID) != 1 || len(e.outbox.events) != 0 {
		t.Errorf("res %+v, saved %d, events %d", res, len(e.checkIns.byID), len(e.outbox.events))
	}
}

func TestDetectCheckIns_UnansweredProposalNeverLapses(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(), upcoming())...))
	e.seed(t, "old", ciDay(1), checkin.StatusPending) // 17 days old, no session since

	res := e.run(t)
	if res.Withdrawn != 0 || res.Proposed != nil {
		t.Errorf("res %+v, want nothing done", res)
	}
	if got := e.checkIns.byID["old"].Info().Status; got != checkin.StatusPending {
		t.Errorf("status %s, want PENDING", got)
	}
}

func TestDetectCheckIns_WithdrawsWhenAthleteTrainedAgain(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2),
		ciSession{"m1", ciDay(9), "skipped", "", "", time.Time{}},
		ciSession{"done", ciDay(15), "completed", "", "", time.Time{}}, upcoming()))
	e.seed(t, "old", ciDay(14), checkin.StatusPending)

	res := e.run(t)
	if res.Withdrawn != 1 || res.Proposed != nil {
		t.Errorf("res %+v, want withdrawn 1 and no proposal", res)
	}
	if got := e.checkIns.byID["old"].Info().Status; got != checkin.StatusWithdrawn {
		t.Errorf("status %s, want WITHDRAWN", got)
	}
}

func TestDetectCheckIns_WithdrawnThenNewStreakProposes(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(),
		ciSession{"done", ciDay(8), "completed", "", "", time.Time{}}, upcoming())...))
	e.seed(t, "old", ciDay(5), checkin.StatusPending)

	res := e.run(t)
	if res.Withdrawn != 1 || res.Proposed == nil {
		t.Errorf("res %+v, want withdrawn 1 and a proposal", res)
	}
}

func TestDetectCheckIns_RearmNeedsCompletionSinceLastB1(t *testing.T) {
	declined := func(t *testing.T, sessions ...ciSession) *ciEnv {
		e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(sessions, upcoming())...))
		e.seed(t, "old", ciDay(5), checkin.StatusDeclined)
		return e
	}

	if res := declined(t, threeMisses()...).run(t); res.Proposed != nil {
		t.Error("no completion since the declined B1, want none")
	}

	withDone := append([]ciSession{{"done", ciDay(6), "completed", "", "", time.Time{}}}, threeMisses()...)
	if res := declined(t, withDone...).run(t); res.Proposed == nil {
		t.Error("completion after the last B1, then 3 misses, want a proposal")
	}
}

func TestDetectCheckIns_RearmUsesCompletionTimeAnySource(t *testing.T) {
	b1At := ciDay(5).Add(8 * time.Hour)
	declined := func(t *testing.T, done ciSession) *ciEnv {
		e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2),
			append(append([]ciSession{done}, threeMisses()...), upcoming())...))
		e.seed(t, "old", b1At, checkin.StatusDeclined)
		return e
	}

	sameDayLater := ciSession{"done", ciDay(5), "completed", "", "", b1At.Add(10 * time.Hour)}
	if res := declined(t, sameDayLater).run(t); res.Proposed == nil {
		t.Error("completed hours after the last B1 on the same date, want a proposal")
	}

	sameDayEarlier := ciSession{"done", ciDay(5), "completed", "", "", b1At.Add(-time.Hour)}
	if res := declined(t, sameDayEarlier).run(t); res.Proposed != nil {
		t.Error("completed before the last B1, want none")
	}

	adhoc := ciSession{"done", ciDay(6), "completed", "", roadmap.SessionPlanSourceAdHoc, time.Time{}}
	if res := declined(t, adhoc).run(t); res.Proposed == nil {
		t.Error("an ad-hoc completion after the last B1 re-arms, want a proposal")
	}
}

func TestDetectCheckIns_SecondRunSameStreakDoesNothing(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(), upcoming())...))

	if e.run(t).Proposed == nil {
		t.Fatal("first run should propose")
	}
	if res := e.run(t); res.Proposed != nil || res.Withdrawn != 0 {
		t.Errorf("second run %+v", res)
	}
	if len(e.outbox.events) != 1 || len(e.checkIns.byID) != 1 {
		t.Errorf("events %d, check-ins %d", len(e.outbox.events), len(e.checkIns.byID))
	}
}

func TestDetectCheckIns_NoActiveRoadmap_NoOp(t *testing.T) {
	e := newCIEnv()
	if res := e.run(t); res.Proposed != nil || res.Withdrawn != 0 || len(e.outbox.events) != 0 {
		t.Errorf("res %+v", res)
	}
}

func TestCheckInProposed_JSONShape(t *testing.T) {
	b, err := json.Marshal(&domainevent.CheckInProposed{CheckInID: "c", UserID: "u", Kind: "B1_MISSED_STREAK", ProposedAt: ciNow()})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"checkInId", "userId", "kind", "proposedAt"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %s in %s", k, b)
		}
	}
	if (&domainevent.CheckInProposed{}).EventName() != "contracts.core.coaching.v1.event.CheckInProposed" {
		t.Error("event name")
	}
}

// losingCheckIns fails every write as if a concurrent run had already won.
type losingCheckIns struct{ *memCheckIns }

func (losingCheckIns) Create(context.Context, *checkin.CheckIn) error {
	return fmt.Errorf("%w: x", checkin.ErrOpenCheckInExists)
}

func (losingCheckIns) Transition(context.Context, *checkin.CheckIn) error {
	return checkin.ErrNotPending
}

func TestDetectCheckIns_WithdrawLosesToResponse_NoError(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(),
		ciSession{"done", ciDay(8), "completed", "", "", time.Time{}}, upcoming())...))
	e.seed(t, "old", ciDay(5), checkin.StatusPending)
	e.h = NewDetectCheckInsHandler(fakeTx{}, e.repo, losingCheckIns{e.checkIns}, e.outbox, e.clock, &incrIDs{})

	res, err := e.h.Handle(context.Background(), ciUser)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if res.Withdrawn != 0 || res.Proposed != nil || len(e.outbox.events) != 0 {
		t.Errorf("res %+v, events %d, want nothing done", res, len(e.outbox.events))
	}
}

func TestDetectCheckIns_ConcurrentWinnerIsNotAnError(t *testing.T) {
	e := newCIEnv(ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(), upcoming())...))
	e.h = NewDetectCheckInsHandler(fakeTx{}, e.repo, losingCheckIns{e.checkIns}, e.outbox, e.clock, &incrIDs{})

	res, err := e.h.Handle(context.Background(), ciUser)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if res.Proposed != nil || len(e.outbox.events) != 0 {
		t.Errorf("res %+v, events %d, want nothing proposed", res, len(e.outbox.events))
	}
}
