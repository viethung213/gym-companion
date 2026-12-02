package port

import (
	"context"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
)

type WorkoutStartRepository interface {
	Save(ctx context.Context, session *aggregate.WorkoutSession) error
	FindActiveSessionByUserID(ctx context.Context, userID string) (*aggregate.WorkoutSession, error)
	FindPlanStartHistory(ctx context.Context, userID, planID string) ([]*aggregate.WorkoutSession, error)
	LockUserStart(ctx context.Context, userID string) error
}
