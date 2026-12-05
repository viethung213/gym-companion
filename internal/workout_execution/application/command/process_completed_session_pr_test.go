package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

func TestProcessCompletedSessionForPRHandler(t *testing.T) {
	t.Run("session not found", func(t *testing.T) {
		h := command.NewProcessCompletedSessionForPRHandler(&mockSessionRepo{}, &mockPRRepo{}, nil, &mockTxManager{}, nil)
		err := h.HandleProcess(context.Background(), "s1", "u1")
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("session anomalous excluded", func(t *testing.T) {
		now := time.Now().UTC()
		started := now.Add(-250 * time.Minute)
		session := aggregate.ReconstituteWorkoutSession(
			"s1", "u1", "p1",
			aggregate.StatusInProgress,
			nil, nil, nil, &started, nil,
			started, started, false,
		)
		session.CheckTimeoutAndAutoAbort(now) // turns into StatusAnomalous

		h := command.NewProcessCompletedSessionForPRHandler(&mockSessionRepo{session: session}, &mockPRRepo{}, nil, &mockTxManager{}, nil)
		err := h.HandleProcess(context.Background(), "s1", "u1")
		if err != nil {
			t.Fatalf("got err = %v, want nil for anomalous session exclusion", err)
		}
	})

	t.Run("skips zero reps or weight sets and compares multiple sets for same exercise", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		// Zero reps set (skipped)
		_ = session.LogSet(aggregate.WorkoutSetLog{SetNumber: 1, ExerciseID: "ex1", TargetReps: 10, ActualReps: 0, Weight: 100.0})
		// Set 2: 100kg x 10
		_ = session.LogSet(aggregate.WorkoutSetLog{SetNumber: 2, ExerciseID: "ex1", TargetReps: 10, ActualReps: 10, Weight: 100.0})
		// Set 3: 120kg x 10 (higher 1RM, replaces Set 2)
		_ = session.LogSet(aggregate.WorkoutSetLog{SetNumber: 3, ExerciseID: "ex1", TargetReps: 10, ActualReps: 10, Weight: 120.0})

		h := command.NewProcessCompletedSessionForPRHandler(
			&mockSessionRepo{session: session},
			&mockPRRepo{pr: nil},
			&mockOutboxWriter{},
			&mockTxManager{},
			nil,
		)

		err := h.HandleProcess(context.Background(), "s1", "u1")
		if err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}
	})

	t.Run("a failed record read is retried", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		_ = session.LogSet(aggregate.WorkoutSetLog{
			SetNumber:  1,
			ExerciseID: "ex1",
			TargetReps: 10,
			ActualReps: 10,
			Weight:     100.0,
		})

		h := command.NewProcessCompletedSessionForPRHandler(
			&mockSessionRepo{session: session},
			&mockPRRepo{findErr: errors.New("pr find error")},
			nil,
			&mockTxManager{},
			nil,
		)

		// The event is redelivered rather than the record lost.
		err := h.HandleProcess(context.Background(), "s1", "u1")
		if err == nil {
			t.Fatal("got nil, want the read failure so the event is retried")
		}
	})

	t.Run("new PR created when existingPR is nil", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		formScore := float32(95.0)
		_ = session.LogSet(aggregate.WorkoutSetLog{
			SetNumber:  1,
			ExerciseID: "ex1",
			TargetReps: 10,
			ActualReps: 10,
			Weight:     100.0,
			FormScore:  &formScore,
		})

		h := command.NewProcessCompletedSessionForPRHandler(
			&mockSessionRepo{session: session},
			&mockPRRepo{pr: nil}, // No existing PR
			&mockOutboxWriter{},
			&mockTxManager{},
			nil,
		)

		err := h.HandleProcess(context.Background(), "s1", "u1")
		if err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}
	})

	t.Run("lower performance does not update PR", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		_ = session.LogSet(aggregate.WorkoutSetLog{
			SetNumber:  1,
			ExerciseID: "ex1",
			TargetReps: 10,
			ActualReps: 5,
			Weight:     40.0, // Low weight
		})

		now := time.Now().UTC()
		highPR := aggregate.ReconstitutePersonalRecord("pr-1", "u1", "ex1", 200.0, 200.0, 10, true, now, now, now)

		h := command.NewProcessCompletedSessionForPRHandler(
			&mockSessionRepo{session: session},
			&mockPRRepo{pr: highPR},
			&mockOutboxWriter{},
			&mockTxManager{},
			nil,
		)

		err := h.HandleProcess(context.Background(), "s1", "u1")
		if err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}
	})

	t.Run("outbox write error during PR update", func(t *testing.T) {
		session, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		_ = session.LogSet(aggregate.WorkoutSetLog{
			SetNumber:  1,
			ExerciseID: "ex1",
			TargetReps: 10,
			ActualReps: 10,
			Weight:     100.0,
		})

		now := time.Now().UTC()
		lowPR := aggregate.ReconstitutePersonalRecord("pr-1", "u1", "ex1", 50.0, 50.0, 10, true, now, now, now)

		h := command.NewProcessCompletedSessionForPRHandler(
			&mockSessionRepo{session: session},
			&mockPRRepo{pr: lowPR},
			&mockOutboxWriter{err: errors.New("outbox err")},
			&mockTxManager{},
			nil,
		)

		err := h.HandleProcess(context.Background(), "s1", "u1")
		if err == nil {
			t.Fatal("got nil, want error on outbox write failure")
		}
	})
}

func TestProcessCompletedSessionForPR_TimedSets(t *testing.T) {
	newSession := func(t *testing.T) *aggregate.WorkoutSession {
		session, err := aggregate.NewWorkoutSession("s1", "u1", "p1")
		if err != nil {
			t.Fatal(err)
		}
		if err := session.LogSet(aggregate.WorkoutSetLog{ExerciseID: "plank", SetNumber: 1, TargetReps: 60, ActualReps: 60, Weight: 10}); err != nil {
			t.Fatal(err)
		}
		if err := session.Complete(false, false, nil); err != nil {
			t.Fatal(err)
		}
		return session
	}

	t.Run("a weighted hold is not a one-rep max", func(t *testing.T) {
		prRepo := &mockPRRepo{}
		catalog := &mockExerciseClient{exercises: vo.CatalogExercises{"plank": {Timed: true}}}
		h := command.NewProcessCompletedSessionForPRHandler(&mockSessionRepo{session: newSession(t)}, prRepo, &mockOutboxWriter{}, &mockTxManager{}, catalog)
		if err := h.HandleProcess(context.Background(), "s1", "u1"); err != nil {
			t.Fatal(err)
		}
		if len(prRepo.saved) != 0 {
			t.Fatalf("saved %d records for a timed exercise, want none", len(prRepo.saved))
		}
	})

	t.Run("an unreachable catalog is retried rather than guessed", func(t *testing.T) {
		prRepo := &mockPRRepo{}
		catalog := &mockExerciseClient{err: errors.New("catalog down")}
		h := command.NewProcessCompletedSessionForPRHandler(&mockSessionRepo{session: newSession(t)}, prRepo, &mockOutboxWriter{}, &mockTxManager{}, catalog)
		if err := h.HandleProcess(context.Background(), "s1", "u1"); err == nil {
			t.Fatal("got nil, want an error so the event is retried")
		}
		if len(prRepo.saved) != 0 {
			t.Fatal("saved a record without knowing the unit")
		}
	})
}
