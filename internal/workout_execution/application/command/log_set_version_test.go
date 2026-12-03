package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
)

func TestLogWorkoutSetHandler_ConditionalWrite(t *testing.T) {
	session, err := aggregate.NewWorkoutSession("session", "athlete", "plan")
	if err != nil {
		t.Fatal(err)
	}
	repo := &mockSessionRepo{session: session}
	handler := command.NewLogWorkoutSetHandler(repo, newMockOutboxWriter(t), newMockTxManager(t))
	version := int64(0)
	cmd := command.LogWorkoutSetCommand{
		SessionID: "session", UserID: "athlete", ExerciseID: "squat", SetNumber: 1,
		ActualReps: 8, ExpectedVersion: &version,
	}
	result, err := handler.Handle(context.Background(), cmd)
	if err != nil || result == nil || result.Version != 1 {
		t.Fatalf("got result %+v, error %v; want version 1", result, err)
	}
	cmd.ActualReps = 12
	if _, err := handler.Handle(context.Background(), cmd); !errors.Is(err, derror.ErrSetVersionConflict) {
		t.Fatalf("got stale error %v, want conflict", err)
	}
	cmd.ExpectedVersion = nil
	result, err = handler.Handle(context.Background(), cmd)
	if err != nil || result == nil || result.Version != 2 {
		t.Fatalf("got legacy result %+v, error %v; want version 2", result, err)
	}
}
