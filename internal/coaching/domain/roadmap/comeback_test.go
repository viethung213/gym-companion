package roadmap

import (
	"slices"
	"testing"
	"time"
)

func comebackNow() time.Time { return day(24) }

// addEasable puts a PENDING training session with the given main lines on date.
func addEasable(t *testing.T, rm *Roadmap, w int, id string, date time.Time, lines []PrescribedExercise) {
	t.Helper()
	addSession(t, rm, w, id, date, "17:30-19:00", SessionPlanStatusPending)
	s, _ := rm.FindSession(id)
	s.info.Prescription.MainExercises = lines
}

func setLines(sets ...int32) []PrescribedExercise {
	out := make([]PrescribedExercise, len(sets))
	for i, n := range sets {
		out[i] = PrescribedExercise{ExerciseID: "ex" + string(rune('a'+i)), TargetSets: n, TargetReps: 8, TargetRPE: 6}
	}
	return out
}

func mainsOf(rm *Roadmap, id string) []PrescribedExercise {
	s, _ := rm.FindSession(id)
	return s.Info().Prescription.MainExercises
}

func TestEaseUpcoming_CutsSetsTo70Percent(t *testing.T) {
	rm := scheduleFixture(t)
	addEasable(t, rm, 0, "s1", day(26), setLines(4, 3, 3))

	ids, err := rm.EaseUpcoming(nil, comebackNow())
	if err != nil || len(ids) != 1 {
		t.Fatalf("ids %v err %v, want one eased session", ids, err)
	}
	got := setsOf(t, rm, "s1")
	total := int32(0)
	for _, n := range got {
		total += n
		if n < 1 {
			t.Errorf("line below one set: %v", got)
		}
	}
	if total != 7 || got[0] >= 4 {
		t.Errorf("sets %v, want total <= 7 with the 4-set line cut first", got)
	}
}

func TestEaseUpcoming_WeightDownToLoadStep(t *testing.T) {
	rm := scheduleFixture(t)
	addEasable(t, rm, 0, "s1", day(26), []PrescribedExercise{
		{ExerciseID: "bb", TargetSets: 3, TargetReps: 8, TargetWeight: 60, TargetRPE: 6},
		{ExerciseID: "db", TargetSets: 3, TargetReps: 8, TargetWeight: 14, TargetRPE: 6},
	})

	if _, err := rm.EaseUpcoming(map[string]float32{"bb": 2.5, "db": 2}, comebackNow()); err != nil {
		t.Fatal(err)
	}
	m := mainsOf(rm, "s1")
	if m[0].TargetWeight != 52.5 || m[1].TargetWeight != 12 {
		t.Errorf("weights %v / %v, want 52.5 / 12", m[0].TargetWeight, m[1].TargetWeight)
	}
}

func TestEaseUpcoming_WeightKeptWithoutStepOrBelowOneStep(t *testing.T) {
	rm := scheduleFixture(t)
	addEasable(t, rm, 0, "s1", day(26), []PrescribedExercise{
		{ExerciseID: "band", TargetSets: 3, TargetReps: 8, TargetWeight: 30, TargetRPE: 6},
		{ExerciseID: "light", TargetSets: 3, TargetReps: 8, TargetWeight: 2.5, TargetRPE: 6},
	})

	if _, err := rm.EaseUpcoming(map[string]float32{"light": 2.5}, comebackNow()); err != nil {
		t.Fatal(err)
	}
	m := mainsOf(rm, "s1")
	if m[0].TargetWeight != 30 || m[1].TargetWeight != 2.5 {
		t.Errorf("weights %v / %v, want 30 / 2.5", m[0].TargetWeight, m[1].TargetWeight)
	}
}

func TestEaseUpcoming_BodyweightKeepsRepsAndHolds(t *testing.T) {
	rm := scheduleFixture(t)
	addEasable(t, rm, 0, "s1", day(26), []PrescribedExercise{
		{ExerciseID: "pu", TargetSets: 4, TargetReps: 12, TargetRPE: 6},
		{ExerciseID: "plank", TargetSets: 4, DurationSeconds: 45, TargetRPE: 6},
	})

	if _, err := rm.EaseUpcoming(map[string]float32{"pu": 2, "plank": 2}, comebackNow()); err != nil {
		t.Fatal(err)
	}
	m := mainsOf(rm, "s1")
	if m[0].TargetReps != 12 || m[0].TargetWeight != 0 || m[1].DurationSeconds != 45 || m[1].TargetReps != 0 {
		t.Errorf("lines %+v, want reps and holds unchanged", m)
	}
	if m[0].TargetSets+m[1].TargetSets != 5 {
		t.Errorf("sets %d, want 8 cut to 5", m[0].TargetSets+m[1].TargetSets)
	}
}

func TestEaseUpcoming_RPEToPhaseFloor(t *testing.T) {
	rm := scheduleFixture(t)
	rm.weeks[0].info.Phase = PhaseOverload
	addEasable(t, rm, 0, "s1", day(26), []PrescribedExercise{
		{ExerciseID: "exa", TargetSets: 3, TargetReps: 8, TargetRPE: 8},
		{ExerciseID: "exb", TargetSets: 3, TargetReps: 8, TargetRPE: 7.5},
	})
	s, _ := rm.FindSession("s1")
	s.info.Prescription.WarmUps = []PrescribedExercise{{ExerciseID: "w", TargetSets: 2, TargetRPE: 3}}
	s.info.Prescription.CoolDowns = []PrescribedExercise{{ExerciseID: "c", TargetSets: 1, TargetRPE: 2}}

	if _, err := rm.EaseUpcoming(nil, comebackNow()); err != nil {
		t.Fatal(err)
	}
	p := s.Info().Prescription
	for _, ex := range p.MainExercises {
		if ex.TargetRPE != 7 {
			t.Errorf("main RPE %v, want 7", ex.TargetRPE)
		}
	}
	if p.WarmUps[0].TargetRPE != 3 || p.CoolDowns[0].TargetRPE != 2 || p.WarmUps[0].TargetSets != 2 {
		t.Errorf("warm-up %+v / cool-down %+v changed", p.WarmUps[0], p.CoolDowns[0])
	}
}

func TestEaseUpcoming_DoesNotRaiseInjuryCappedRPE(t *testing.T) {
	rm := scheduleFixture(t)
	rm.weeks[0].info.Phase = PhaseOverload // band.Min = 7
	addEasable(t, rm, 0, "s1", day(26), []PrescribedExercise{
		{ExerciseID: "normal", TargetSets: 3, TargetReps: 8, TargetWeight: 40, TargetRPE: 8},
		{ExerciseID: "injured", TargetSets: 3, TargetReps: 8, TargetWeight: 40, TargetRPE: 5},
	})

	if _, err := rm.EaseUpcoming(map[string]float32{"normal": 2.5, "injured": 2.5}, comebackNow()); err != nil {
		t.Fatal(err)
	}
	m := mainsOf(rm, "s1")
	if m[0].TargetRPE != 7 {
		t.Errorf("normal RPE = %v, want 7 (phase floor)", m[0].TargetRPE)
	}
	if m[1].TargetRPE != 5 {
		t.Errorf("injured RPE = %v, want 5 (must not be raised to phase floor 7)", m[1].TargetRPE)
	}
}

func TestEaseUpcoming_ScopeIsNext7DaysTrainingNonDeload(t *testing.T) {
	rm := scheduleFixture(t)
	rm.weeks[2].info.Phase = PhaseDeload
	// A session starts 10:30 UTC on its date: day(30) is 6d10.5h away, 2 Dec is 8d10.5h.
	addEasable(t, rm, 0, "in", day(30), setLines(4))
	addEasable(t, rm, 1, "far", time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), setLines(4))
	addEasable(t, rm, 0, "past", day(23), setLines(4))
	addEasable(t, rm, 2, "deload", time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), setLines(4))
	addEasable(t, rm, 0, "rec", day(27), setLines(4))
	rec, _ := rm.FindSession("rec")
	rec.info.Kind = SessionKindRecovery

	ids, err := rm.EaseUpcoming(nil, comebackNow())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []string{"in"}) {
		t.Errorf("eased %v, want only [in]", ids)
	}
	for _, id := range []string{"far", "past", "deload", "rec"} {
		if got := setsOf(t, rm, id); !equalSets(got, []int32{4}) {
			t.Errorf("%s sets %v, want untouched", id, got)
		}
		if s, _ := rm.FindSession(id); s.Eased() {
			t.Errorf("%s marked eased", id)
		}
	}
}

func TestEaseUpcoming_JustInsideTheWindow(t *testing.T) {
	edge := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	rm := scheduleFixture(t)
	addEasable(t, rm, 1, "edge", edge, setLines(4))
	s, _ := rm.FindSession("edge")
	now := s.StartsAt(rm.Location()).Add(-ComebackWindow + time.Hour)

	if ids, err := rm.EaseUpcoming(nil, now); err != nil || len(ids) != 1 {
		t.Fatalf("ids %v err %v, want the 6d23h session eased", ids, err)
	}

	rm2 := scheduleFixture(t)
	addEasable(t, rm2, 1, "edge", edge, setLines(4))
	if ids, _ := rm2.EaseUpcoming(nil, now.Add(-2*time.Hour)); len(ids) != 0 {
		t.Errorf("a session past 7 days eased: %v", ids)
	}
}

func TestEaseUpcoming_OnceOnly(t *testing.T) {
	rm := scheduleFixture(t)
	addEasable(t, rm, 0, "s1", day(26), setLines(5, 5))
	if _, err := rm.EaseUpcoming(nil, comebackNow()); err != nil {
		t.Fatal(err)
	}
	after := setsOf(t, rm, "s1")

	ids, err := rm.EaseUpcoming(nil, comebackNow())
	if err != nil || len(ids) != 0 {
		t.Errorf("second call ids %v err %v, want none", ids, err)
	}
	if got := setsOf(t, rm, "s1"); !equalSets(got, after) {
		t.Errorf("sets %v after second call, want %v", got, after)
	}
}

func TestEaseUpcoming_SetsEasedAt(t *testing.T) {
	rm := scheduleFixture(t)
	addEasable(t, rm, 0, "s1", day(26), setLines(3))
	now := comebackNow()
	if _, err := rm.EaseUpcoming(nil, now); err != nil {
		t.Fatal(err)
	}
	s, _ := rm.FindSession("s1")
	if info := s.Info(); !s.Eased() || info.EasedAt == nil || !info.EasedAt.Equal(now) {
		t.Errorf("EasedAt %v, want %v", info.EasedAt, now)
	}
}

func TestEasableUpcoming_MatchesEaseScope(t *testing.T) {
	rm := scheduleFixture(t)
	addEasable(t, rm, 0, "a", day(25), setLines(3))
	addEasable(t, rm, 0, "b", day(26), setLines(3))
	addEasable(t, rm, 1, "far", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), setLines(3))

	easable := sessionIDs(rm.EasableUpcoming(comebackNow()))
	if got := sessionIDs(rm.EasableUpcoming(comebackNow())); !slices.Equal(got, easable) {
		t.Fatal("EasableUpcoming must not change anything")
	}
	ids, _ := rm.EaseUpcoming(nil, comebackNow())
	if !slices.Equal(easable, ids) || len(ids) != 2 {
		t.Errorf("easable %v, eased %v, want the same two", easable, ids)
	}
	if len(rm.EasableUpcoming(comebackNow())) != 0 {
		t.Error("eased sessions must no longer be easable")
	}
}
