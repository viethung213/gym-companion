package roadmap

import (
	"testing"
	"time"
)

// deloadFixture is scheduleFixture with week 3 PEAK and week 4 DELOAD. The PEAK
// week holds one session with peakSets main sets; each DELOAD session holds one
// main line per entry of its sets slice.
func deloadFixture(t *testing.T, peakSets int32, deload [][]int32, status []SessionPlanStatus) *Roadmap {
	t.Helper()
	rm := scheduleFixture(t)
	rm.weeks[2].info.Phase = PhasePeak
	rm.weeks[3].info.Phase = PhaseDeload
	add := func(w int, id string, date time.Time, st SessionPlanStatus, sets []int32) {
		addSession(t, rm, w, id, date, "17:30-19:00", st)
		s, _ := rm.FindSession(id)
		for i, n := range sets {
			s.info.Prescription.MainExercises = append(s.info.Prescription.MainExercises,
				PrescribedExercise{ExerciseID: id + "-ex" + string(rune('a'+i)), TargetSets: n, TargetReps: 8, TargetRPE: 5.5})
		}
	}
	add(2, "peak", day(30).AddDate(0, 0, 9), SessionPlanStatusPending, []int32{peakSets})
	for i, sets := range deload {
		add(3, "dl"+string(rune('1'+i)), time.Date(2026, 12, 14+2*i, 0, 0, 0, 0, time.UTC), status[i], sets)
	}
	return rm
}

func setsOf(t *testing.T, rm *Roadmap, id string) []int32 {
	t.Helper()
	s, _ := rm.FindSession(id)
	mains := s.Info().Prescription.MainExercises
	out := make([]int32, 0, len(mains))
	for _, ex := range mains {
		out = append(out, ex.TargetSets)
	}
	return out
}

func equalSets(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// beforeTheBlock is a "now" before every session of the fixture.
func beforeTheBlock() time.Time { return time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC) }

// PEAK 10 sets allows 7 in DELOAD; 4+4 = 8 loses one set from the largest line.
func TestFitDeloadVolume_CutsToTheAllowance(t *testing.T) {
	rm := deloadFixture(t, 10, [][]int32{{4}, {4}}, []SessionPlanStatus{SessionPlanStatusPending, SessionPlanStatusPending})

	changed, err := rm.FitDeloadVolume(beforeTheBlock())
	if err != nil || !changed {
		t.Fatalf("changed %v err %v, want a cut", changed, err)
	}
	if got := rm.WorkingSets(PhaseDeload); got != 7 {
		t.Errorf("DELOAD sets = %d, want 7", got)
	}
}

// Small lines used to stay above the allowance after proportional scaling:
// 1,1,1,3 + 1,3 = 10 scaled by 0.7 and floored at 1 is 1,1,1,2 + 1,2 = 8 > 7.
// The cut keeps going on the larger lines until it fits.
func TestFitDeloadVolume_ReachesTheAllowanceWithSmallLines(t *testing.T) {
	rm := deloadFixture(t, 10, [][]int32{{1, 1, 1, 3}, {1, 3}}, []SessionPlanStatus{SessionPlanStatusPending, SessionPlanStatusPending})

	if _, err := rm.FitDeloadVolume(beforeTheBlock()); err != nil {
		t.Fatal(err)
	}
	if got := rm.WorkingSets(PhaseDeload); got != 7 {
		t.Errorf("DELOAD sets = %d, want 7", got)
	}
}

// A finished session is never rewritten; the cut lands on the upcoming one,
// whose length follows its new prescription.
func TestFitDeloadVolume_LeavesFinishedSessions(t *testing.T) {
	rm := deloadFixture(t, 10, [][]int32{{4}, {4}}, []SessionPlanStatus{SessionPlanStatusCompleted, SessionPlanStatusPending})

	if _, err := rm.FitDeloadVolume(beforeTheBlock()); err != nil {
		t.Fatal(err)
	}
	if got := setsOf(t, rm, "dl1"); !equalSets(got, []int32{4}) {
		t.Errorf("completed session sets = %v, want untouched [4]", got)
	}
	if got := setsOf(t, rm, "dl2"); !equalSets(got, []int32{3}) {
		t.Errorf("upcoming session sets = %v, want [3]", got)
	}
	s, _ := rm.FindSession("dl2")
	if want := s.Info().Prescription.EstimatedMinutes(); s.Info().EstimatedDurationMinutes != want {
		t.Errorf("length %d, want %d from the cut prescription", s.Info().EstimatedDurationMinutes, want)
	}
}

// When finished sessions alone exceed the allowance, the upcoming ones go down
// to one set per line and no further.
func TestFitDeloadVolume_FloorsAtOneSetPerLine(t *testing.T) {
	rm := deloadFixture(t, 10, [][]int32{{8}, {3, 3}}, []SessionPlanStatus{SessionPlanStatusCompleted, SessionPlanStatusPending})

	if _, err := rm.FitDeloadVolume(beforeTheBlock()); err != nil {
		t.Fatal(err)
	}
	if got := setsOf(t, rm, "dl2"); !equalSets(got, []int32{1, 1}) {
		t.Errorf("upcoming session sets = %v, want [1 1]", got)
	}
}

// Within the allowance nothing changes.
func TestFitDeloadVolume_NoCutWithinTheAllowance(t *testing.T) {
	rm := deloadFixture(t, 10, [][]int32{{3}, {4}}, []SessionPlanStatus{SessionPlanStatusPending, SessionPlanStatusPending})

	changed, err := rm.FitDeloadVolume(beforeTheBlock())
	if err != nil || changed {
		t.Errorf("changed %v err %v, want nothing", changed, err)
	}
}

func TestRoadmap_DeloadNextWeek_OnlyNextWeekAndSkipsEased(t *testing.T) {
	rm := scheduleFixture(t)
	rm.weeks[1].info.Phase = PhaseOverload // band.Min = 7
	rm.weeks[2].info.Phase = PhasePeak     // band.Min = 8
	rm.weeks[3].info.Phase = PhaseDeload

	addEasable(t, rm, 1, "w2-normal", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), []PrescribedExercise{
		{ExerciseID: "bb", TargetSets: 4, TargetReps: 8, TargetWeight: 60, TargetRPE: 7.5},
		{ExerciseID: "inj", TargetSets: 3, TargetReps: 8, TargetWeight: 40, TargetRPE: 5.5},
	})
	addEasable(t, rm, 1, "w2-eased", time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), []PrescribedExercise{
		{ExerciseID: "bb", TargetSets: 3, TargetReps: 8, TargetWeight: 50, TargetRPE: 7},
	})
	w2Eased, _ := rm.FindSession("w2-eased")
	easedAt := beforeTheBlock()
	w2Eased.info.EasedAt = &easedAt

	addEasable(t, rm, 2, "w3-peak", time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), []PrescribedExercise{
		{ExerciseID: "bb", TargetSets: 4, TargetReps: 6, TargetWeight: 65, TargetRPE: 8.5},
	})

	eased, err := rm.DeloadNextWeek(0.7, 0.9, map[string]float32{"bb": 2.5, "inj": 2.5}, beforeTheBlock())
	if err != nil {
		t.Fatalf("DeloadNextWeek: %v", err)
	}
	if len(eased) != 1 || eased[0] != "w2-normal" {
		t.Fatalf("eased = %v, want only [w2-normal]", eased)
	}

	m := mainsOf(rm, "w2-normal")
	if m[0].TargetSets+m[1].TargetSets != 4 {
		t.Errorf("w2-normal total sets = %d, want 4 (70%% of 7)", m[0].TargetSets+m[1].TargetSets)
	}
	if m[0].TargetWeight != 52.5 || m[0].TargetRPE != 7 {
		t.Errorf("w2-normal bb = %.1f kg RPE %.1f, want 52.5 kg RPE 7.0", m[0].TargetWeight, m[0].TargetRPE)
	}
	if m[1].TargetRPE != 5.5 {
		t.Errorf("w2-normal injured RPE = %.1f, want 5.5 (must not be raised to 7.0)", m[1].TargetRPE)
	}
	if got := setsOf(t, rm, "w2-eased"); !equalSets(got, []int32{3}) {
		t.Errorf("already-eased w2-eased sets = %v, want untouched [3]", got)
	}
	if got := setsOf(t, rm, "w3-peak"); !equalSets(got, []int32{4}) {
		t.Errorf("w3-peak sets = %v, want untouched [4] (only next week deloaded)", got)
	}
}

func TestRoadmap_DeloadNextWeek_SkipsFinishedAndDeloadOnlyWeeks(t *testing.T) {
	rm := scheduleFixture(t)
	rm.weeks[1].info.Phase = PhaseOverload
	rm.weeks[2].info.Phase = PhasePeak
	rm.weeks[3].info.Phase = PhaseDeload

	// Week 2 already completed, week 3 PEAK pending, week 4 DELOAD pending.
	addSession(t, rm, 1, "w2-done", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "17:30-19:00", SessionPlanStatusCompleted)
	addEasable(t, rm, 2, "w3-peak", time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), []PrescribedExercise{
		{ExerciseID: "bb", TargetSets: 4, TargetReps: 6, TargetWeight: 60, TargetRPE: 8.5},
	})
	addEasable(t, rm, 3, "w4-dl", time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), []PrescribedExercise{
		{ExerciseID: "bb", TargetSets: 2, TargetReps: 6, TargetWeight: 45, TargetRPE: 5.5},
	})

	eased, err := rm.DeloadNextWeek(0.7, 0.9, map[string]float32{"bb": 2.5}, beforeTheBlock())
	if err != nil {
		t.Fatalf("DeloadNextWeek: %v", err)
	}
	if len(eased) != 1 || eased[0] != "w3-peak" {
		t.Fatalf("eased = %v, want [w3-peak] (skipped finished week 2, left week 4 DELOAD)", eased)
	}
	if got := setsOf(t, rm, "w4-dl"); !equalSets(got, []int32{2}) {
		t.Errorf("w4-dl sets = %v, want untouched [2]", got)
	}

	// When only the DELOAD week remains pending, DeloadNextWeek returns nothing.
	rmOnlyDeload := scheduleFixture(t)
	rmOnlyDeload.weeks[3].info.Phase = PhaseDeload
	addEasable(t, rmOnlyDeload, 3, "w4-only", time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), []PrescribedExercise{
		{ExerciseID: "bb", TargetSets: 2, TargetReps: 6, TargetWeight: 45, TargetRPE: 5.5},
	})
	eased2, err := rmOnlyDeload.DeloadNextWeek(0.7, 0.9, map[string]float32{"bb": 2.5}, beforeTheBlock())
	if err != nil || len(eased2) != 0 {
		t.Errorf("only DELOAD week left: eased=%v err=%v, want empty", eased2, err)
	}
}
