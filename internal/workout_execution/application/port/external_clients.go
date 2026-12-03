package port

import (
	"context"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

type PlanStartStatus uint8

const (
	PlanCannotStart PlanStartStatus = iota
	PlanPending
	PlanAborted
)

// DailyWorkoutPlanClient provides integration with the Workout Plan context (UC-03.1).
type DailyWorkoutPlanClient interface {
	GetPlanStartStatus(ctx context.Context, userID, planID string) (PlanStartStatus, error)
}

// ExerciseCatalogClient provides integration with Exercise Catalog context.
type ExerciseCatalogClient interface {
	GetExerciseMuscleGroup(ctx context.Context, exerciseID string) (string, error)
	// TimedExercises reports which of the given exercises the catalog measures in seconds.
	TimedExercises(ctx context.Context, exerciseIDs []string) (vo.TimedExercises, error)
}
