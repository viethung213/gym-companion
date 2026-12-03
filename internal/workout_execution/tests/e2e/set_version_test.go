//go:build e2e || integration

package e2e

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	workoutexecutionv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestWorkoutExecution_ConcurrentVersionedSet_E2E(t *testing.T) {
	suite := SetupE2ESuite(t)
	defer suite.StopServer()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	userID, planID := uuid.NewString(), uuid.NewString()
	suite.AddPlan(userID, planID)
	ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("x-user-id", userID))
	started, err := suite.Client.StartWorkoutSession(ctx, &workoutexecutionv1message.StartWorkoutSessionRequest{PlanId: planID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		suite.DB.Exec("DELETE FROM workout_execution.workout_sessions WHERE id = ?", started.GetSessionId())
	})
	type writeResult struct {
		response *workoutexecutionv1message.LogWorkoutSetVersionedResponse
		err      error
	}
	results := make([]writeResult, 2)
	var workers sync.WaitGroup
	for index := range results {
		workers.Go(func() {
			results[index].response, results[index].err = suite.Client.LogWorkoutSetVersioned(ctx,
				&workoutexecutionv1message.LogWorkoutSetVersionedRequest{Set: &workoutexecutionv1message.LogWorkoutSetRequest{
					SessionId: started.GetSessionId(), ExerciseId: "squat", SetNumber: 1,
					ActualReps: int32(8 + index),
				}})
		})
	}
	workers.Wait()
	var successful, conflicted int
	for _, result := range results {
		switch status.Code(result.err) {
		case codes.OK:
			successful++
			if result.response.GetVersion() != 1 {
				t.Errorf("got version %d, want 1", result.response.GetVersion())
			}
		case codes.Aborted:
			conflicted++
		default:
			t.Errorf("got write error %v, want success or version conflict", result.err)
		}
	}
	if successful != 1 || conflicted != 1 {
		t.Fatalf("got %d successes and %d conflicts, want one of each", successful, conflicted)
	}
	detail, err := suite.Client.GetWorkoutSessionDetail(ctx, &workoutexecutionv1message.GetWorkoutSessionDetailRequest{SessionId: started.GetSessionId()})
	if err != nil || len(detail.GetSets()) != 1 || detail.GetSets()[0].GetVersion() != 1 {
		t.Fatalf("got detail %+v, error %v; want one set at version 1", detail, err)
	}
	_, err = suite.Client.LogWorkoutSetVersioned(ctx, &workoutexecutionv1message.LogWorkoutSetVersionedRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("got missing set error %v, want InvalidArgument", err)
	}
}

func TestWorkoutExecution_VersionedRepReplacement_E2E(t *testing.T) {
	suite := SetupE2ESuite(t)
	defer suite.StopServer()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	userID, planID := uuid.NewString(), uuid.NewString()
	suite.AddPlan(userID, planID)
	ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("x-user-id", userID))
	started, err := suite.Client.StartWorkoutSession(ctx, &workoutexecutionv1message.StartWorkoutSessionRequest{PlanId: planID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		suite.DB.Exec("DELETE FROM workout_execution.workout_sessions WHERE id = ?", started.GetSessionId())
	})
	request := &workoutexecutionv1message.LogWorkoutSetVersionedRequest{Set: &workoutexecutionv1message.LogWorkoutSetRequest{
		SessionId: started.GetSessionId(), ExerciseId: "press", SetNumber: 1,
		ActualReps: 1,
		Reps:       []*workoutexecutionv1message.RepLog{{RepNumber: 1, RomPercentage: 90}},
	}}
	first, err := suite.Client.LogWorkoutSetVersioned(ctx, request)
	if err != nil || first.GetVersion() != 1 {
		t.Fatalf("got result %+v, error %v; want version 1", first, err)
	}
	request.ExpectedVersion = 1
	request.Set.Reps[0].RomPercentage = 70
	request.Set.Reps[0].ErrorCodes = []string{"ERR_BACK"}
	updated, err := suite.Client.LogWorkoutSetVersioned(ctx, request)
	if err != nil || updated.GetVersion() != 2 {
		t.Fatalf("got result %+v, error %v; want version 2", updated, err)
	}
	detail, err := suite.Client.GetWorkoutSessionDetail(ctx, &workoutexecutionv1message.GetWorkoutSessionDetailRequest{SessionId: started.GetSessionId()})
	if err != nil || len(detail.GetSets()) != 1 || len(detail.GetSets()[0].GetReps()) != 1 {
		t.Fatalf("got detail %+v, error %v; want one set with one rep", detail, err)
	}
	if got := detail.GetSets()[0].GetReps()[0]; got.GetRomPercentage() != 70 || len(got.GetErrorCodes()) != 1 {
		t.Fatalf("got rep %+v, want updated ROM and errors", got)
	}
	_, err = suite.Client.LogWorkoutSetVersioned(ctx, request)
	if status.Code(err) != codes.Aborted {
		t.Fatalf("got stale update error %v, want Aborted", err)
	}
	request.Set.Reps = nil
	legacy, err := suite.Client.LogWorkoutSet(ctx, request.Set)
	if err != nil || legacy.GetVersion() != 3 {
		t.Fatalf("got legacy result %+v, error %v; want version 3", legacy, err)
	}
	detail, err = suite.Client.GetWorkoutSessionDetail(ctx, &workoutexecutionv1message.GetWorkoutSessionDetailRequest{SessionId: started.GetSessionId()})
	if err != nil || len(detail.GetSets()) != 1 || len(detail.GetSets()[0].GetReps()) != 0 {
		t.Fatalf("got detail %+v, error %v; want obsolete reps removed", detail, err)
	}
}
