package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/service"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	activityInboxTable       = "gamification.streak_activity_inbox"
	activityInboxMaxAttempts = 10
)

type ActivityInbox struct{ db *gorm.DB }

var (
	_ service.ActivityInbox           = (*ActivityInbox)(nil)
	_ service.ActivityInboxMaintainer = (*ActivityInbox)(nil)
)

func NewActivityInbox(db *gorm.DB) *ActivityInbox { return &ActivityInbox{db: db} }

func (r *ActivityInbox) Put(ctx context.Context, activity service.PendingActivity) error {
	var source string
	var occurredAt time.Time
	var payload any
	switch {
	case activity.Workout != nil:
		source, occurredAt, payload = "WORKOUT", activity.Workout.CompletedAt, activity.Workout
	case activity.Nutrition != nil:
		source, occurredAt, payload = "NUTRITION", activity.Nutrition.RecordedAt, activity.Nutrition
	default:
		return errors.New("cannot queue empty activity")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode streak activity: %w", err)
	}
	err = GetDB(ctx, r.db).Table(activityInboxTable).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "event_id"}}, DoNothing: true,
	}).Create(map[string]any{
		"event_id": activity.ID, "source": source, "occurred_at": occurredAt,
		"payload": string(raw), "retry_at": time.Now().UTC(),
	}).Error
	if err != nil {
		return fmt.Errorf("queue streak activity: %w", err)
	}
	return nil
}

func (r *ActivityInbox) Pending(ctx context.Context, at time.Time, limit int) ([]service.PendingActivity, error) {
	var rows []struct {
		EventID string
		Source  string
		Payload []byte
	}
	err := GetDB(ctx, r.db).Table(activityInboxTable).
		Where("processed_at IS NULL AND retry_at <= ? AND attempts < ?", at, activityInboxMaxAttempts).
		Order("occurred_at, event_id").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("read queued streak activities: %w", err)
	}
	pending := make([]service.PendingActivity, 0, len(rows))
	for _, row := range rows {
		activity := service.PendingActivity{ID: row.EventID}
		switch row.Source {
		case "WORKOUT":
			activity.Workout = new(command.ProcessWorkoutXpCommand)
			err = json.Unmarshal(row.Payload, activity.Workout)
		case "NUTRITION":
			activity.Nutrition = new(command.ProcessNutritionActivityCommand)
			err = json.Unmarshal(row.Payload, activity.Nutrition)
		default:
			err = fmt.Errorf("unknown activity source %q", row.Source)
		}
		if err != nil {
			slog.ErrorContext(ctx, "quarantine corrupt queued streak activity", "event_id", row.EventID, "error", err)
			if qErr := GetDB(ctx, r.db).Table(activityInboxTable).
				Where("event_id = ? AND processed_at IS NULL", row.EventID).
				Updates(map[string]any{"attempts": activityInboxMaxAttempts, "last_error": err.Error()}).Error; qErr != nil {
				slog.ErrorContext(ctx, "mark corrupt queued activity failed", "event_id", row.EventID, "error", qErr)
			}
			continue
		}
		pending = append(pending, activity)
	}
	return pending, nil
}

func (r *ActivityInbox) LockPending(ctx context.Context, id string) (bool, error) {
	var row struct{ EventID string }
	err := GetDB(ctx, r.db).Table(activityInboxTable).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("event_id = ? AND processed_at IS NULL", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock queued streak activity: %w", err)
	}
	return true, nil
}

func (r *ActivityInbox) Complete(ctx context.Context, id string) error {
	if err := GetDB(ctx, r.db).Table(activityInboxTable).
		Where("event_id = ?", id).Update("processed_at", time.Now().UTC()).Error; err != nil {
		return fmt.Errorf("complete queued streak activity: %w", err)
	}
	return nil
}

func (r *ActivityInbox) RetryAfter(ctx context.Context, id string, at time.Time) error {
	if err := GetDB(ctx, r.db).Table(activityInboxTable).
		Where("event_id = ? AND processed_at IS NULL", id).Update("retry_at", at).Error; err != nil {
		return fmt.Errorf("reschedule queued streak activity: %w", err)
	}
	return nil
}

func (r *ActivityInbox) RecordFailure(ctx context.Context, id string, retryAt time.Time, errMsg string) error {
	if err := GetDB(ctx, r.db).Table(activityInboxTable).
		Where("event_id = ? AND processed_at IS NULL", id).
		Updates(map[string]any{
			"retry_at":   retryAt,
			"attempts":   gorm.Expr("attempts + 1"),
			"last_error": errMsg,
		}).Error; err != nil {
		return fmt.Errorf("record queued streak activity failure: %w", err)
	}
	return nil
}

func (r *ActivityInbox) PruneProcessed(ctx context.Context, before time.Time) error {
	if err := GetDB(ctx, r.db).Table(activityInboxTable).
		Where("processed_at IS NOT NULL AND processed_at < ?", before).
		Delete(nil).Error; err != nil {
		return fmt.Errorf("prune processed streak activities: %w", err)
	}
	return nil
}
