//go:build e2e

package e2e

import (
	"context"
	"slices"
	"testing"

	exercisemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestBatchGetExercises_E2E(t *testing.T) {
	suite := SetupE2ESuite(t)
	defer suite.StopServer()

	adminCtx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-user-id", "admin-1", "x-user-role", "Admin"))
	userCtx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-user-id", "user-1", "x-user-role", "User"))

	create := func(name string) string {
		t.Helper()
		resp, err := suite.Client.CreateExercise(adminCtx, &exercisemsg.CreateExerciseRequest{
			Name:          name,
			PrimaryMuscle: exercisemsg.MuscleGroup_MUSCLE_GROUP_CHEST,
			Equipment:     exercisemsg.Equipment_EQUIPMENT_BARBELL,
			Category:      exercisemsg.ExerciseCategory_EXERCISE_CATEGORY_STRENGTH,
			Level:         exercisemsg.ExerciseLevel_EXERCISE_LEVEL_BEGINNER,
		})
		if err != nil {
			t.Fatalf("CreateExercise %s failed: %v", name, err)
		}
		return resp.GetExercise().GetId()
	}
	activeID := create("Bench Press")
	draftID := create("Incline Press")
	if _, err := suite.Client.ApproveExercise(adminCtx, &exercisemsg.ApproveExerciseRequest{Id: activeID}); err != nil {
		t.Fatalf("ApproveExercise failed: %v", err)
	}

	ids := []string{draftID, "missing-exercise", activeID, draftID}
	cases := []struct {
		name string
		ctx  context.Context
		want []string
	}{
		{"user sees active exercises only", userCtx, []string{activeID}},
		{"admin sees drafts in request order", adminCtx, []string{draftID, activeID}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := suite.Client.BatchGetExercises(tc.ctx, &exercisemsg.BatchGetExercisesRequest{Ids: ids})
			if err != nil {
				t.Fatalf("BatchGetExercises failed: %v", err)
			}
			got := make([]string, 0, len(resp.GetExercises()))
			for _, exercise := range resp.GetExercises() {
				got = append(got, exercise.GetId())
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got ids %v, want %v", got, tc.want)
			}
		})
	}

	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = activeID
	}
	_, err := suite.Client.BatchGetExercises(userCtx, &exercisemsg.BatchGetExercisesRequest{Ids: tooMany})
	if got := status.Code(err); got != codes.InvalidArgument {
		t.Errorf("got code %v (%v) for 101 ids, want InvalidArgument", got, err)
	}
}
