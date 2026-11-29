package command

import (
	"testing"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

func TestRewriteInPlace_ClearsEased(t *testing.T) {
	rm := activeWithUpcoming(t)
	if eased, err := rm.EaseUpcoming(nil, ciNow()); err != nil || len(eased) != 1 {
		t.Fatalf("eased %v err %v", eased, err)
	}
	s, _ := rm.FindSession("up")
	if !s.Eased() {
		t.Fatal("fixture should be eased")
	}

	draft := s.Info()
	draft.Prescription.MainExercises[0].TargetSets = 4
	applied, err := rewriteInPlace([]*roadmap.SessionPlan{s}, []*roadmap.SessionPlanInfo{&draft}, ciNow())
	if err != nil || applied != 1 {
		t.Fatalf("applied %d err %v", applied, err)
	}
	if s.Eased() || s.Info().EasedAt != nil {
		t.Error("an AI rewrite replaces the eased numbers, EasedAt must be cleared")
	}

	before := map[string][]roadmap.PrescribedExercise{"up": s.Info().Prescription.MainExercises}
	rules := map[string]roadmap.LineProgression{"ex": {LoadStep: 2.5}}
	changed, err := rm.ProgressUpcoming(before, rules, ciNow())
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || changed[0] != "up" {
		t.Errorf("changed %v, want the rewritten session progressed again", changed)
	}
}
