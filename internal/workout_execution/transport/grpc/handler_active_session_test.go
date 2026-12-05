package grpc_test

import (
	"context"
	"testing"

	message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
	"github.com/viethung213/gym-companion/internal/workout_execution/transport/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type activeSessionStub struct {
	repository.WorkoutSessionRepository
	active *aggregate.WorkoutSession
}

func (s *activeSessionStub) FindActiveSessionByUserID(_ context.Context, userID string) (*aggregate.WorkoutSession, error) {
	if s.active != nil && s.active.UserID() == userID {
		return s.active, nil
	}
	return nil, nil
}

func newHandlerWithActiveQuery(repo repository.WorkoutSessionRepository) *grpc.GRPCHandler {
	return grpc.NewGRPCHandler(
		nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		query.NewGetActiveWorkoutSessionQueryHandler(repo),
		nil,
		nil,
	)
}

func TestGetActiveWorkoutSessionHandler(t *testing.T) {
	session, err := aggregate.NewWorkoutSession("session-1", "user-1", "plan-1")
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	stub := &activeSessionStub{active: session}
	h := newHandlerWithActiveQuery(stub)

	t.Run("returns the caller's active session", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), middleware.UserIDKey, "user-1")
		res, err := h.GetActiveWorkoutSession(ctx, &message.GetActiveWorkoutSessionRequest{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.GetSession() == nil {
			t.Fatal("expected session, got nil")
		}
		if res.GetSession().GetSessionId() != "session-1" || res.GetSession().GetPlanId() != "plan-1" {
			t.Fatalf("got session=%q plan=%q", res.GetSession().GetSessionId(), res.GetSession().GetPlanId())
		}
		if res.GetSession().GetUpdatedAt() == nil {
			t.Fatal("updated_at not set")
		}
	})

	t.Run("returns unset session when the caller has none", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), middleware.UserIDKey, "user-2")
		res, err := h.GetActiveWorkoutSession(ctx, &message.GetActiveWorkoutSessionRequest{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.GetSession() != nil {
			t.Fatalf("expected unset session, got %+v", res.GetSession())
		}
	})

	t.Run("unauthenticated request is rejected", func(t *testing.T) {
		_, err := h.GetActiveWorkoutSession(context.Background(), &message.GetActiveWorkoutSessionRequest{})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if st, ok := status.FromError(err); !ok || st.Code() != codes.Unauthenticated {
			t.Fatalf("want Unauthenticated, got %v", err)
		}
	})
}
