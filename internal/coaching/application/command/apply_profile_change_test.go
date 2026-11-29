package command

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

type recRegenerator struct {
	calls []RegenerateScheduleCommand
	err   error
}

func (r *recRegenerator) Handle(_ context.Context, cmd RegenerateScheduleCommand) (*RegenerateScheduleResult, error) {
	r.calls = append(r.calls, cmd)
	return nil, r.err
}

func TestApplyProfileChange_WeightOnlyDoesNothing(t *testing.T) {
	regen := &recRegenerator{}
	h := NewApplyProfileChangeHandler(newMemQueue(), regen)
	for _, fields := range [][]string{{"weight"}, {"height", "date_of_birth"}, {"coach_style"}, nil} {
		if err := h.Handle(context.Background(), ApplyProfileChangeCommand{
			UserID: "u-1", Reason: "profile_updated", ChangedFields: fields,
		}); err != nil {
			t.Fatalf("%v: %v", fields, err)
		}
	}
	if len(regen.calls) != 0 {
		t.Fatalf("regenerated %d times for changes the plan does not use", len(regen.calls))
	}
}

func TestApplyProfileChange_PlanFieldRegenerates(t *testing.T) {
	regen := &recRegenerator{}
	h := NewApplyProfileChangeHandler(newMemQueue(), regen)
	at := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	for _, field := range []string{"goals", "experience_level", "workout_times", "equipment", "muscle_groups"} {
		if err := h.Handle(context.Background(), ApplyProfileChangeCommand{
			UserID: "u-1", Reason: "profile_updated", ChangedAt: at, ChangedFields: []string{"weight", field},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(regen.calls) != 5 || regen.calls[0].ChangedAt != at || regen.calls[0].Reason != "profile_updated" {
		t.Fatalf("calls = %+v, want 5 regenerations carrying the change", regen.calls)
	}
}

func TestApplyProfileChange_InjuryAlwaysRegenerates(t *testing.T) {
	regen := &recRegenerator{}
	h := NewApplyProfileChangeHandler(newMemQueue(), regen)
	if err := h.Handle(context.Background(), ApplyProfileChangeCommand{UserID: "u-1", Reason: "injury_reported"}); err != nil {
		t.Fatal(err)
	}
	if len(regen.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(regen.calls))
	}
}

func TestApplyProfileChange_RunningJobGetsPendingFlag(t *testing.T) {
	q := newMemQueue()
	g, _ := q.Enqueue(context.Background(), "u-1", generation.TriggerUser, "", time.Now())
	_, _ = q.ClaimNext(context.Background(), time.Now())
	regen := &recRegenerator{}
	h := NewApplyProfileChangeHandler(q, regen)

	if err := h.Handle(context.Background(), ApplyProfileChangeCommand{
		UserID: "u-1", Reason: "profile_updated", ChangedFields: []string{"equipment"},
	}); err != nil {
		t.Fatal(err)
	}
	if len(regen.calls) != 0 {
		t.Fatal("a running generation absorbs the change: no regeneration now")
	}
	if got, _ := q.Get(context.Background(), g.ID); !got.PendingProfileChange {
		t.Fatal("the running generation must carry the change")
	}
}

func TestApplyProfileChange_NoRoadmapIsNotAnError(t *testing.T) {
	h := NewApplyProfileChangeHandler(newMemQueue(), &recRegenerator{err: roadmap.ErrRoadmapNotFound})
	if err := h.Handle(context.Background(), ApplyProfileChangeCommand{
		UserID: "u-1", Reason: "profile_updated", ChangedFields: []string{"goals"},
	}); err != nil {
		t.Fatalf("err = %v, want nil when there is no roadmap to regenerate", err)
	}
}
