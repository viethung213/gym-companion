package query_test

import (
	"context"
	"errors"
	"testing"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
)

type fakeActiveSessionRepo struct {
	repository.WorkoutSessionRepository
	active *aggregate.WorkoutSession
	err    error
	userID string
}

func (f *fakeActiveSessionRepo) FindActiveSessionByUserID(_ context.Context, userID string) (*aggregate.WorkoutSession, error) {
	f.userID = userID
	return f.active, f.err
}

func TestGetActiveWorkoutSession(t *testing.T) {
	session, err := aggregate.NewWorkoutSession("session-1", "user-1", "plan-1")
	if err != nil {
		t.Fatalf("new session: %v", err)
	}

	tests := []struct {
		name       string
		repo       *fakeActiveSessionRepo
		userID     string
		wantNil    bool
		wantErr    bool
		wantSessID string
		wantPlanID string
	}{
		{
			name:       "active session for user",
			repo:       &fakeActiveSessionRepo{active: session},
			userID:     "user-1",
			wantSessID: "session-1",
			wantPlanID: "plan-1",
		},
		{
			name:    "no active session returns nil without error",
			repo:    &fakeActiveSessionRepo{},
			userID:  "user-1",
			wantNil: true,
		},
		{
			name:    "repo error is wrapped",
			repo:    &fakeActiveSessionRepo{err: errors.New("db down")},
			userID:  "user-1",
			wantErr: true,
		},
		{
			name:    "empty user id is rejected before the repo",
			repo:    &fakeActiveSessionRepo{active: session},
			userID:  "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := query.NewGetActiveWorkoutSessionQueryHandler(tt.repo)
			result, err := handler.Handle(context.Background(), tt.userID)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantNil {
				if result != nil {
					t.Fatalf("expected nil result, got %+v", result)
				}
				return
			}
			if result.SessionID != tt.wantSessID || result.PlanID != tt.wantPlanID {
				t.Fatalf("got session=%q plan=%q, want session=%q plan=%q",
					result.SessionID, result.PlanID, tt.wantSessID, tt.wantPlanID)
			}
			if result.StartedAt == nil || !result.StartedAt.Equal(*session.StartedAt()) {
				t.Fatalf("startedAt not copied from aggregate: got %v", result.StartedAt)
			}
		})
	}
}
