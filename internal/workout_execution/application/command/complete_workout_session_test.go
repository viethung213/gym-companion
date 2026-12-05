package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/service"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

type mockVolumeProvider struct {
	volumes []float32
}

func (m *mockVolumeProvider) GetRecentSessionVolumes(ctx context.Context, userID string, limit int) ([]float32, error) {
	return m.volumes, nil
}

func TestCompleteWorkoutSessionHandler(t *testing.T) {
	t.Run("invalid input", func(t *testing.T) {
		h := command.NewCompleteWorkoutSessionHandler(&mockSessionRepo{}, nil, nil, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{})
		if !errors.Is(err, apperror.ErrInvalidInput) {
			t.Errorf("got %v, want %v", err, apperror.ErrInvalidInput)
		}
	})

	t.Run("find session error", func(t *testing.T) {
		h := command.NewCompleteWorkoutSessionHandler(&mockSessionRepo{findErr: errors.New("db error")}, nil, nil, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1"})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("session not found", func(t *testing.T) {
		h := command.NewCompleteWorkoutSessionHandler(&mockSessionRepo{}, nil, nil, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1"})
		if !errors.Is(err, derror.ErrWorkoutSessionNotFound) {
			t.Errorf("got %v, want %v", err, derror.ErrWorkoutSessionNotFound)
		}
	})

	t.Run("overload requires confirmation error", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		_ = session.LogSet(aggregate.WorkoutSetLog{
			SetNumber:  1,
			ExerciseID: "ex1",
			TargetReps: 10,
			ActualReps: 10,
			Weight:     1000.0, // High volume to trigger overload
		})

		guard := service.NewTrainingLoadGuard(&mockVolumeProvider{volumes: []float32{100.0}})
		h := command.NewCompleteWorkoutSessionHandler(
			&mockSessionRepo{session: session},
			guard,
			&mockExerciseClient{},
			nil,
			&mockTxManager{},
		)

		_, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1", ConfirmOverload: false})
		if !errors.Is(err, derror.ErrOverloadConfirmationRequired) {
			t.Errorf("got %v, want ErrOverloadConfirmationRequired", err)
		}
	})

	t.Run("tx manager save session error", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		h := command.NewCompleteWorkoutSessionHandler(
			&mockSessionRepo{session: session, saveErr: errors.New("save error")},
			nil, nil, nil,
			&mockTxManager{},
		)
		_, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1"})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("outbox write error", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		h := command.NewCompleteWorkoutSessionHandler(
			&mockSessionRepo{session: session},
			nil, nil,
			&mockOutboxWriter{err: errors.New("outbox err")},
			&mockTxManager{},
		)
		_, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1"})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("success with exercise client", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		_ = session.LogSet(aggregate.WorkoutSetLog{
			SetNumber:  1,
			ExerciseID: "ex1",
			TargetReps: 10,
			ActualReps: 10,
			Weight:     50.0,
		})

		guard := service.NewTrainingLoadGuard(&mockVolumeProvider{volumes: []float32{500.0}})
		h := command.NewCompleteWorkoutSessionHandler(
			&mockSessionRepo{session: session},
			guard,
			&mockExerciseClient{},
			&mockOutboxWriter{},
			&mockTxManager{},
		)

		res, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1"})
		if err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}
		if res.SessionID != "s1" || res.TotalSets != 1 {
			t.Errorf("got invalid summary result: %+v", res)
		}
	})

	t.Run("success with optional weight update emits BodyMetricUpdated event", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		outbox := &mockOutboxWriter{}
		h := command.NewCompleteWorkoutSessionHandler(
			&mockSessionRepo{session: session},
			nil, nil,
			outbox,
			&mockTxManager{},
		)

		weight := float32(75.5)
		res, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{
			SessionID:      "s1",
			WeightUpdateKg: &weight,
		})
		if err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}
		if res.SessionID != "s1" {
			t.Errorf("got invalid result: %+v", res)
		}
		if len(outbox.events) != 3 {
			t.Errorf("got %d events in outbox, want 3 (WorkoutSessionStarted + WorkoutSessionCompleted + BodyMetricUpdated)", len(outbox.events))
		}
	})

	t.Run("anomalous timeout persists session state and returns error during completion", func(t *testing.T) {
		now := time.Now().UTC()
		started := now.Add(-250 * time.Minute)
		session := aggregate.ReconstituteWorkoutSession(
			"s1", "u1", "p1",
			aggregate.StatusInProgress,
			nil, nil, nil, &started, nil,
			started, started, false,
		)
		repo := &mockSessionRepo{session: session}
		outbox := &mockOutboxWriter{}
		h := command.NewCompleteWorkoutSessionHandler(repo, nil, nil, outbox, &mockTxManager{})

		_, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1"})
		if !errors.Is(err, derror.ErrAnomalousSessionTimeout) {
			t.Fatalf("got err = %v, want %v", err, derror.ErrAnomalousSessionTimeout)
		}
		if repo.session.Status() != aggregate.StatusAnomalous {
			t.Errorf("got session status = %v, want StatusAnomalous", repo.session.Status())
		}
	})
}

func TestCompleteWorkoutSessionHandler_TimedSetsCarryNoVolume(t *testing.T) {
	newSession := func(t *testing.T) *aggregate.WorkoutSession {
		session, err := aggregate.NewWorkoutSession("s1", "u1", "p1")
		if err != nil {
			t.Fatal(err)
		}
		for _, set := range []aggregate.WorkoutSetLog{
			{ExerciseID: "squat", SetNumber: 1, TargetReps: 10, ActualReps: 10, Weight: 50},
			{ExerciseID: "plank", SetNumber: 1, TargetReps: 60, ActualReps: 60, Weight: 10},
		} {
			if err := session.LogSet(set); err != nil {
				t.Fatal(err)
			}
		}
		return session
	}

	catalogWithPlank := func() *mockExerciseClient {
		return &mockExerciseClient{exercises: vo.CatalogExercises{
			"squat": {PrimaryMuscle: "QUADRICEPS"},
			"plank": {PrimaryMuscle: "ABDOMINALS", Timed: true},
		}}
	}

	t.Run("seconds of a weighted hold are not kilograms lifted", func(t *testing.T) {
		repo := &mockSessionRepo{session: newSession(t)}
		catalog := catalogWithPlank()
		catalog.onLookup = func() {
			if repo.lockCalls != 0 {
				t.Error("asked the catalog while the session row was locked")
			}
		}
		h := command.NewCompleteWorkoutSessionHandler(repo, nil, catalog, &mockOutboxWriter{}, &mockTxManager{})
		res, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1", UserID: "u1"})
		if err != nil {
			t.Fatal(err)
		}
		if res.TotalVolume != 500 {
			t.Fatalf("total volume = %v, want 500", res.TotalVolume)
		}
		if len(catalog.calls) != 1 || len(catalog.calls[0]) != 2 {
			t.Fatalf("catalog calls = %v, want one call for both exercises", catalog.calls)
		}
	})

	t.Run("an exercise logged after the first lookup is looked up under the lock", func(t *testing.T) {
		session := newSession(t)
		repo := &mockSessionRepo{session: session}
		catalog := catalogWithPlank()
		catalog.exercises["hold"] = vo.CatalogExercise{Timed: true}
		catalog.onLookup = func() {
			if len(catalog.calls) == 1 {
				// A set synced between the unlocked read and the lock.
				if err := session.LogSet(aggregate.WorkoutSetLog{ExerciseID: "hold", SetNumber: 1, TargetReps: 30, ActualReps: 30, Weight: 20}); err != nil {
					t.Fatal(err)
				}
			}
		}
		h := command.NewCompleteWorkoutSessionHandler(repo, nil, catalog, &mockOutboxWriter{}, &mockTxManager{})
		res, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1", UserID: "u1"})
		if err != nil {
			t.Fatal(err)
		}
		if res.TotalVolume != 500 {
			t.Fatalf("total volume = %v, want 500 with both holds left out", res.TotalVolume)
		}
		if len(catalog.calls) != 2 || len(catalog.calls[1]) != 1 || catalog.calls[1][0] != "hold" {
			t.Fatalf("catalog calls = %v, want the second call for the new exercise only", catalog.calls)
		}
	})

	t.Run("an unreachable catalog does not block completion", func(t *testing.T) {
		catalog := &mockExerciseClient{err: errors.New("catalog down")}
		h := command.NewCompleteWorkoutSessionHandler(&mockSessionRepo{session: newSession(t)}, nil, catalog, &mockOutboxWriter{}, &mockTxManager{})
		res, err := h.Handle(context.Background(), command.CompleteWorkoutSessionCommand{SessionID: "s1", UserID: "u1"})
		if err != nil {
			t.Fatal(err)
		}
		if res.TotalVolume != 1100 {
			t.Fatalf("total volume = %v, want every set counted (1100)", res.TotalVolume)
		}
		// Asking a failing catalog again under the lock would only hold the lock longer.
		if len(catalog.calls) != 1 {
			t.Fatalf("catalog calls = %v, want no retry under the lock", catalog.calls)
		}
	})
}
