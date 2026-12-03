package port

import (
	"context"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
)

// PlanHistoryReader reads every earlier session a user had for one plan.
type PlanHistoryReader interface {
	FindPlanStartHistory(ctx context.Context, userID, planID string) ([]*aggregate.WorkoutSession, error)
}

type WorkoutStartRepository interface {
	PlanHistoryReader
	Save(ctx context.Context, session *aggregate.WorkoutSession) error
	FindActiveSessionByUserID(ctx context.Context, userID string) (*aggregate.WorkoutSession, error)
	LockUserStart(ctx context.Context, userID string) error
}
