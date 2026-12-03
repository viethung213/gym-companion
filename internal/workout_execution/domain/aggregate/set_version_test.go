package aggregate_test

import (
	"errors"
	"testing"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
)

func TestWorkoutSession_SetVersions(t *testing.T) {
	session, err := aggregate.NewWorkoutSession("session", "athlete", "plan")
	if err != nil {
		t.Fatal(err)
	}
	set := aggregate.WorkoutSetLog{ID: "set", ExerciseID: "squat", SetNumber: 1, ActualReps: 8}
	if err := session.LogSetAtVersion(set, 0); err != nil {
		t.Fatal(err)
	}
	if got := session.SetVersion("squat", 1); got != 1 {
		t.Fatalf("got version %d, want 1", got)
	}
	updatedAt := session.UpdatedAt()
	set.ActualReps = 10
	if err := session.LogSetAtVersion(set, 0); !errors.Is(err, derror.ErrSetVersionConflict) {
		t.Fatalf("got error %v, want version conflict", err)
	}
	if got := session.Sets()[0].ActualReps; got != 8 || !session.UpdatedAt().Equal(updatedAt) {
		t.Fatalf("rejected write changed aggregate: got reps %d", got)
	}
	if err := session.LogSetAtVersion(set, 1); err != nil {
		t.Fatal(err)
	}
	if got := session.Sets()[0]; got.Version != 2 || got.ActualReps != 10 {
		t.Fatalf("got set %+v, want version 2 and 10 reps", got)
	}
	if err := session.LogSetAtVersion(set, 1); !errors.Is(err, derror.ErrSetVersionConflict) {
		t.Fatalf("got stale update error %v, want conflict", err)
	}
	if err := session.LogSet(set); err != nil {
		t.Fatal(err)
	}
	if got := session.SetVersion("squat", 1); got != 3 {
		t.Fatalf("got legacy update version %d, want 3", got)
	}
}

func TestWorkoutSession_RejectsMissingOrInvalidSetVersion(t *testing.T) {
	tests := []struct {
		name     string
		expected int64
		want     error
	}{
		{name: "negative version", expected: -1, want: derror.ErrInvalidInput},
		{name: "missing observed set", expected: 1, want: derror.ErrSetVersionConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session, err := aggregate.NewWorkoutSession("session", "athlete", "plan")
			if err != nil {
				t.Fatal(err)
			}
			err = session.LogSetAtVersion(aggregate.WorkoutSetLog{ExerciseID: "squat", SetNumber: 1}, tt.expected)
			if !errors.Is(err, tt.want) || len(session.Sets()) != 0 {
				t.Fatalf("got error %v and %d sets, want %v and no sets", err, len(session.Sets()), tt.want)
			}
		})
	}
}

func TestWorkoutSession_SetVersionsAreIndependent(t *testing.T) {
	session, err := aggregate.NewWorkoutSession("session", "athlete", "plan")
	if err != nil {
		t.Fatal(err)
	}
	for _, exerciseID := range []string{"squat", "press"} {
		set := aggregate.WorkoutSetLog{ExerciseID: exerciseID, SetNumber: 1, Version: 100}
		if err := session.LogSetAtVersion(set, 0); err != nil {
			t.Fatal(err)
		}
		if got := session.SetVersion(exerciseID, 1); got != 1 {
			t.Fatalf("got version %d, want server-assigned version 1", got)
		}
	}
}
