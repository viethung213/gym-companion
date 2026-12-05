package port

import (
	"context"
	"time"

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

// UserTimeZoneReader resolves the time zone a user's calendar days and weeks follow.
type UserTimeZoneReader interface {
	// UserTimeZone returns the zone stored in the user's profile, or UTC when
	// the profile has none, matching the profile module's default.
	UserTimeZone(ctx context.Context, userID string) (*time.Location, error)
}

// ExerciseCatalogClient provides integration with Exercise Catalog context.
type ExerciseCatalogClient interface {
	// LookupExercises returns the catalog details of the given exercises,
	// whatever their publication status. Ids the catalog does not have are absent.
	LookupExercises(ctx context.Context, exerciseIDs []string) (vo.CatalogExercises, error)
}
