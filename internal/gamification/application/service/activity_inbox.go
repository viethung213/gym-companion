package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/command"
)

type PendingActivity struct {
	ID        string
	Workout   *command.ProcessWorkoutXpCommand
	Nutrition *command.ProcessNutritionActivityCommand
}

func PendingWorkout(workout *command.ProcessWorkoutXpCommand) PendingActivity {
	return PendingActivity{ID: "workout:" + workout.SessionID, Workout: workout}
}

func PendingNutrition(id string, nutrition *command.ProcessNutritionActivityCommand) PendingActivity {
	return PendingActivity{ID: "nutrition:" + id, Nutrition: nutrition}
}

type MissingStreakActivityError struct {
	Activities []PendingActivity
}

func (*MissingStreakActivityError) Error() string { return ErrStreakDayPending.Error() }

func (*MissingStreakActivityError) Unwrap() error { return ErrStreakDayPending }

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

type ActivityInbox interface {
	Put(context.Context, PendingActivity) error
	Pending(context.Context, time.Time, int) ([]PendingActivity, error)
	LockPending(context.Context, string) (bool, error)
	Complete(context.Context, string) error
	RetryAfter(context.Context, string, time.Time) error
}

type ActivityInboxMaintainer interface {
	RecordFailure(context.Context, string, time.Time, string) error
	PruneProcessed(context.Context, time.Time) error
}

type inboxJob struct {
	inbox ActivityInbox
	id    string
}

type inboxJobKey struct{}

func (c *ActivityIngestionCoordinator) IngestPending(
	ctx context.Context, inbox ActivityInbox, activity PendingActivity,
) error {
	ctx = context.WithValue(ctx, inboxJobKey{}, inboxJob{inbox: inbox, id: activity.ID})
	switch {
	case activity.Workout != nil:
		return c.IngestWorkoutSession(ctx, activity.Workout)
	case activity.Nutrition != nil:
		return c.IngestNutritionActivity(ctx, *activity.Nutrition)
	default:
		return errors.New("invalid queued streak activity")
	}
}
