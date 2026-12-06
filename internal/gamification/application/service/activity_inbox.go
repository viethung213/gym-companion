package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/command"
)

// PendingActivity represents a queued workout or nutrition event awaiting streak ingestion.
type PendingActivity struct {
	ID        string
	Workout   *command.ProcessWorkoutXpCommand
	Nutrition *command.ProcessNutritionActivityCommand
}

// PendingWorkout constructs a PendingActivity for a completed workout session.
func PendingWorkout(workout *command.ProcessWorkoutXpCommand) PendingActivity {
	return PendingActivity{ID: "workout:" + workout.SessionID, Workout: workout}
}

// PendingNutrition constructs a PendingActivity for a logged meal.
func PendingNutrition(id string, nutrition *command.ProcessNutritionActivityCommand) PendingActivity {
	return PendingActivity{ID: "nutrition:" + id, Nutrition: nutrition}
}

// MissingStreakActivityError signals that an earlier day has unapplied source activities.
type MissingStreakActivityError struct {
	Activities []PendingActivity
}

func (*MissingStreakActivityError) Error() string { return ErrStreakDayPending.Error() }

func (*MissingStreakActivityError) Unwrap() error { return ErrStreakDayPending }

// RecoverStreakActivities enqueues any missing prior-day activities reported by failure.
func RecoverStreakActivities(ctx context.Context, inbox ActivityInbox, failure error) error {
	var missing *MissingStreakActivityError
	if !errors.As(failure, &missing) {
		return nil
	}
	var failures []error
	for _, activity := range missing.Activities {
		if err := inbox.Put(ctx, activity); err != nil {
			failures = append(failures, fmt.Errorf("recover streak activity %s: %w", activity.ID, err))
		}
	}
	return errors.Join(failures...)
}

// ActivityInbox persists, leases, retries, and prunes queued streak activities.
type ActivityInbox interface {
	Put(ctx context.Context, activity PendingActivity) error
	Pending(ctx context.Context, at time.Time, limit int) ([]PendingActivity, error)
	LockPending(ctx context.Context, id string) (bool, error)
	Complete(ctx context.Context, id string) error
	RetryAfter(ctx context.Context, id string, at time.Time) error
	RecordFailure(ctx context.Context, id string, retryAt time.Time, errMsg string) error
	PruneProcessed(ctx context.Context, before time.Time) error
}

type inboxJob struct {
	inbox ActivityInbox
	id    string
}

// IngestPending processes a queued activity atomically with its inbox lease and completion.
func (c *ActivityIngestionCoordinator) IngestPending(
	ctx context.Context, inbox ActivityInbox, activity PendingActivity,
) error {
	job := &inboxJob{inbox: inbox, id: activity.ID}
	switch {
	case activity.Workout != nil:
		return c.ingestWorkout(ctx, activity.Workout, job)
	case activity.Nutrition != nil:
		return c.ingestNutrition(ctx, *activity.Nutrition, job)
	default:
		return errors.New("invalid queued streak activity")
	}
}
