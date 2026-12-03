//go:build e2e || integration

package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	workoutmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestWorkoutStart_OwnershipReplayAndOutage_E2E(t *testing.T) {
	suite := SetupE2ESuite(t)
	defer suite.StopServer()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	owner, other := uuid.NewString(), uuid.NewString()
	planID := uuid.NewString()
	suite.AddPlan(owner, planID)
	ownerCtx := metadata.NewOutgoingContext(ctx, metadata.Pairs("x-user-id", owner))
	otherCtx := metadata.NewOutgoingContext(ctx, metadata.Pairs("x-user-id", other))
	for _, requested := range []string{planID, uuid.NewString()} {
		_, err := suite.Client.StartWorkoutSession(otherCtx, &workoutmsg.StartWorkoutSessionRequest{PlanId: requested})
		if status.Code(err) != codes.NotFound {
			t.Fatalf("got %v for foreign/missing plan, want NotFound", err)
		}
	}
	started, err := suite.Client.StartWorkoutSession(ownerCtx, &workoutmsg.StartWorkoutSessionRequest{PlanId: planID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := suite.Client.CompleteWorkoutSession(ownerCtx, &workoutmsg.CompleteWorkoutSessionRequest{SessionId: started.GetSessionId()}); err != nil {
		t.Fatal(err)
	}
	_, err = suite.Client.StartWorkoutSession(ownerCtx, &workoutmsg.StartWorkoutSessionRequest{PlanId: planID})
	if status.Code(err) != codes.AlreadyExists {
		t.Fatalf("got %v restarting a finished plan, want AlreadyExists", err)
	}
	var count int64
	if err := suite.DB.Table("workout_execution.workout_sessions").Where("user_id = ? AND plan_id = ?", owner, planID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("got %d executions for finished plan, want 1", count)
	}
	secondPlan := uuid.NewString()
	suite.AddPlan(owner, secondPlan)
	second, err := suite.Client.StartWorkoutSession(ownerCtx, &workoutmsg.StartWorkoutSessionRequest{PlanId: secondPlan})
	if err != nil {
		t.Fatal(err)
	}
	otherPlan := uuid.NewString()
	suite.AddPlan(other, otherPlan)
	suite.StopPlanService()
	resumed, err := suite.Client.StartWorkoutSession(ownerCtx, &workoutmsg.StartWorkoutSessionRequest{PlanId: secondPlan})
	if err != nil || resumed.GetSessionId() != second.GetSessionId() {
		t.Fatalf("got %+v, %v; want existing execution resumed during outage", resumed, err)
	}
	_, err = suite.Client.StartWorkoutSession(otherCtx, &workoutmsg.StartWorkoutSessionRequest{PlanId: otherPlan})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("got %v starting during outage, want Unavailable", err)
	}
	if err := suite.DB.Table("workout_execution.workout_sessions").Where("user_id = ?", other).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("got %d executions for rejected user, want 0", count)
	}
}
