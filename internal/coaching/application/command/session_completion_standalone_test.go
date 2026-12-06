package command

import (
	"context"
	"errors"
	"testing"
	"time"

	domainevent "github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/coaching/domain/service"
)

type standaloneMissingRoadmapRepo struct {
	*memRepo
}

func (r *standaloneMissingRoadmapRepo) FindSessionByID(_ context.Context, _ string) (*roadmap.Roadmap, error) {
	return nil, roadmap.ErrRoadmapNotFound
}

func seedStandaloneSession(t *testing.T, store *memStandaloneStore, targetRPE float32) *roadmap.SessionPlan {
	t.Helper()
	now := time.Date(2026, 8, 3, 8, 0, 0, 0, time.UTC)
	sp, err := roadmap.NewSessionPlan(&roadmap.SessionPlanInfo{
		SessionPlanID: "sp-standalone-1",
		UserID:        "user-1",
		ScheduledDate: time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
		Source:        roadmap.SessionPlanSourceAdHoc,
		Prescription: roadmap.WorkoutPrescription{
			MainExercises: []roadmap.PrescribedExercise{
				{ExerciseID: "ex-1", ExerciseName: "Bench Press", TargetSets: 3, TargetReps: 10, TargetRPE: targetRPE},
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("NewSessionPlan() err = %v", err)
	}
	store.sessions[sp.ID()] = sp
	return sp
}

func TestCompleteSession_StandaloneWithTargetRPE(t *testing.T) {
	store := newMemStandaloneStore()
	seedStandaloneSession(t, store, 7.0)
	outbox := &captureOutbox{}
	clock := &fakeClock{t: time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)}

	h := NewCompleteSessionHandler(
		fakeTx{}, &standaloneMissingRoadmapRepo{memRepo: newMemRepo()}, service.NewSCRCalculator(), outbox, clock,
	).WithStandaloneStore(store)

	res, err := h.Handle(context.Background(), CompleteSessionCommand{
		SessionPlanID:    "sp-standalone-1",
		UserID:           "user-1",
		TotalActualSets:  3,
		AverageActualRPE: 8.0,
	})
	if err != nil {
		t.Fatalf("Handle() err = %v", err)
	}
	if res.RoadmapID != "" {
		t.Errorf("RoadmapID = %q, want empty", res.RoadmapID)
	}
	if res.SCR != 100.0 || res.DeltaRPE != 1.0 {
		t.Errorf("got SCR=%v DeltaRPE=%v, want 100 and 1.0", res.SCR, res.DeltaRPE)
	}
	if got := store.sessions["sp-standalone-1"].Status(); got != roadmap.SessionPlanStatusCompleted {
		t.Errorf("status = %s, want COMPLETED", got)
	}
	if len(outbox.events) != 1 {
		t.Fatalf("outbox events = %d, want 1", len(outbox.events))
	}
	evt, ok := outbox.events[0].(*domainevent.SessionPlanExecuted)
	if !ok {
		t.Fatalf("event type = %T, want *SessionPlanExecuted", outbox.events[0])
	}
	if evt.RoadmapID != "" || !evt.EffortReported {
		t.Errorf("event RoadmapID=%q EffortReported=%v, want empty and true", evt.RoadmapID, evt.EffortReported)
	}
}

func TestCompleteSession_StandaloneWithoutTargetRPEStaysUnrated(t *testing.T) {
	store := newMemStandaloneStore()
	seedStandaloneSession(t, store, 0) // no target RPE prescribed
	outbox := &captureOutbox{}
	clock := &fakeClock{t: time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)}

	h := NewCompleteSessionHandler(
		fakeTx{}, &standaloneMissingRoadmapRepo{memRepo: newMemRepo()}, service.NewSCRCalculator(), outbox, clock,
	).WithStandaloneStore(store)

	res, err := h.Handle(context.Background(), CompleteSessionCommand{
		SessionPlanID:    "sp-standalone-1",
		UserID:           "user-1",
		TotalActualSets:  3,
		AverageActualRPE: 8.0,
	})
	if err != nil {
		t.Fatalf("Handle() err = %v", err)
	}
	if res.DeltaRPE != 0 {
		t.Errorf("DeltaRPE = %v, want 0 (unrated)", res.DeltaRPE)
	}
	if got := store.sessions["sp-standalone-1"].Info().SessionDeltaRPE; got != nil {
		t.Errorf("stored SessionDeltaRPE = %v, want nil", *got)
	}
	evt, ok := outbox.events[0].(*domainevent.SessionPlanExecuted)
	if !ok || evt.EffortReported {
		t.Errorf("event = %T EffortReported=%v, want SessionPlanExecuted with false", outbox.events[0], evt.EffortReported)
	}
}

func TestCompleteSession_StandaloneWrongOwnerRejected(t *testing.T) {
	store := newMemStandaloneStore()
	seedStandaloneSession(t, store, 7.0)
	h := NewCompleteSessionHandler(
		fakeTx{}, &standaloneMissingRoadmapRepo{memRepo: newMemRepo()}, service.NewSCRCalculator(), &captureOutbox{},
		&fakeClock{t: time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)},
	).WithStandaloneStore(store)

	_, err := h.Handle(context.Background(), CompleteSessionCommand{
		SessionPlanID:   "sp-standalone-1",
		UserID:          "other-user",
		TotalActualSets: 3,
	})
	if !errors.Is(err, roadmap.ErrSessionNotFound) {
		t.Fatalf("Handle() err = %v, want ErrSessionNotFound", err)
	}
}

func TestAbortSession_StandaloneSkipsRoadmapAdjustedEvent(t *testing.T) {
	store := newMemStandaloneStore()
	seedStandaloneSession(t, store, 7.0)
	outbox := &captureOutbox{}
	clock := &fakeClock{t: time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)}

	h := NewAbortSessionHandler(
		fakeTx{}, &standaloneMissingRoadmapRepo{memRepo: newMemRepo()}, outbox, clock,
	).WithStandaloneStore(store)

	if err := h.Handle(context.Background(), AbortSessionCommand{
		SessionPlanID: "sp-standalone-1",
		UserID:        "user-1",
		Reason:        "out-of-time",
	}); err != nil {
		t.Fatalf("Handle() err = %v", err)
	}
	if got := store.sessions["sp-standalone-1"].Status(); got != roadmap.SessionPlanStatusAborted {
		t.Errorf("status = %s, want ABORTED", got)
	}
	if len(outbox.events) != 0 {
		t.Errorf("outbox events = %d, want 0 (no RoadmapAdjusted for standalone)", len(outbox.events))
	}
}
