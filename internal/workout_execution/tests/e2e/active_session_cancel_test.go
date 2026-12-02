//go:build e2e || integration

package e2e

import (
	"context"
	"testing"

	"github.com/google/uuid"
	workoutexecutionv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestActiveSessionCancel_E2E(t *testing.T) {
	suite := SetupE2ESuite(t)
	defer suite.StopServer()

	userA := uuid.NewString()
	userB := uuid.NewString()
	ctxA := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-user-id", userA))
	ctxB := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-user-id", userB))

	res, err := suite.Client.GetActiveWorkoutSession(ctxA, &workoutexecutionv1message.GetActiveWorkoutSessionRequest{})
	if err != nil || res.GetSession() != nil {
		t.Fatalf("user A before any session: err=%v session=%v, want none", err, res.GetSession())
	}

	planA := uuid.NewString()
	suite.AddPlan(userA, planA)
	startA, err := suite.Client.StartWorkoutSession(ctxA, &workoutexecutionv1message.StartWorkoutSessionRequest{PlanId: planA})
	if err != nil {
		t.Fatalf("start session A: %v", err)
	}
	sessionA := startA.GetSessionId()

	res, err = suite.Client.GetActiveWorkoutSession(ctxA, &workoutexecutionv1message.GetActiveWorkoutSessionRequest{})
	if err != nil || res.GetSession().GetSessionId() != sessionA || res.GetSession().GetPlanId() != planA {
		t.Fatalf("user A active session: err=%v session=%v, want session=%s plan=%s", err, res.GetSession(), sessionA, planA)
	}

	// Review Focus #1: another user must not see A's session.
	res, err = suite.Client.GetActiveWorkoutSession(ctxB, &workoutexecutionv1message.GetActiveWorkoutSessionRequest{})
	if err != nil || res.GetSession() != nil {
		t.Fatalf("user B sees A's session: err=%v session=%v", err, res.GetSession())
	}

	if _, err := suite.Client.AbortWorkoutSession(ctxA, &workoutexecutionv1message.AbortWorkoutSessionRequest{
		SessionId: sessionA,
		Reason:    "user_cancelled",
	}); err != nil {
		t.Fatalf("abort session A: %v", err)
	}

	res, err = suite.Client.GetActiveWorkoutSession(ctxA, &workoutexecutionv1message.GetActiveWorkoutSessionRequest{})
	if err != nil || res.GetSession() != nil {
		t.Fatalf("after abort: err=%v session=%v, want none", err, res.GetSession())
	}

	// Review Focus #4: abort frees the lock, so a different plan can start.
	planB := uuid.NewString()
	suite.AddPlan(userA, planB)
	startB, err := suite.Client.StartWorkoutSession(ctxA, &workoutexecutionv1message.StartWorkoutSessionRequest{PlanId: planB})
	if err != nil || startB.GetSessionId() == "" {
		t.Fatalf("start session B after abort: err=%v", err)
	}

	// Review Focus #3: aborting an already aborted session is rejected, not silently accepted.
	_, err = suite.Client.AbortWorkoutSession(ctxA, &workoutexecutionv1message.AbortWorkoutSessionRequest{
		SessionId: sessionA,
		Reason:    "user_cancelled",
	})
	if err == nil {
		t.Fatal("aborting an already aborted session returned nil error")
	}
	if st, ok := status.FromError(err); !ok || st.Code() == codes.OK {
		t.Fatalf("want a status error, got %v", err)
	}
}
