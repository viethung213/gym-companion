package port

import "context"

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
}
