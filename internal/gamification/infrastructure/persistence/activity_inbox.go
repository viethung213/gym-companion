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

type queuedWorkoutRecord struct {
	UserID           string    `json:"userId"`
	SessionID        string    `json:"sessionId"`
	ActivityDate     string    `json:"activityDate"`
	TotalSets        int32     `json:"totalSets"`
	TotalVolumeKg    float64   `json:"totalVolumeKg"`
	VolumeRatio      *float64  `json:"volumeRatio,omitempty"`
	AverageFormScore *float32  `json:"averageFormScore,omitempty"`
	HasNewPR         bool      `json:"hasNewPr"`
	CurrentStreak    int32     `json:"currentStreak"`
	CompletedAt      time.Time `json:"completedAt"`
}

type queuedNutritionRecord struct {
	UserID       string    `json:"userId"`
	ActivityDate string    `json:"activityDate"`
	RecordedAt   time.Time `json:"recordedAt"`
}

// ActivityInbox stores and leases queued streak activities in PostgreSQL.
type ActivityInbox struct{ db *gorm.DB }

var _ service.ActivityInbox = (*ActivityInbox)(nil)

// NewActivityInbox constructs a PostgreSQL-backed ActivityInbox.
func NewActivityInbox(db *gorm.DB) *ActivityInbox { return &ActivityInbox{db: db} }

func (r *ActivityInbox) Put(ctx context.Context, activity service.PendingActivity) error {
	var (
		source     string
		occurredAt time.Time
		payload    any
	)
	switch {
	case activity.Workout != nil:
		source = "WORKOUT"
		occurredAt = activity.Workout.CompletedAt
		payload = toQueuedWorkoutRecord(activity.Workout)
	case activity.Nutrition != nil:
		source = "NUTRITION"
		occurredAt = activity.Nutrition.RecordedAt
		payload = toQueuedNutritionRecord(activity.Nutrition)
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
		"event_id":    activity.ID,
		"source":      source,
		"occurred_at": occurredAt,
		"payload":     string(raw),
		"retry_at":    time.Now().UTC(),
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
		activity, decodeErr := decodeQueuedActivity(row.EventID, row.Source, row.Payload)
		if decodeErr != nil {
			r.quarantineCorruptRow(ctx, row.EventID, decodeErr)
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

func (r *ActivityInbox) quarantineCorruptRow(ctx context.Context, eventID string, cause error) {
	slog.ErrorContext(ctx, "quarantine corrupt queued streak activity", "event_id", eventID, "error", cause)
	if err := GetDB(ctx, r.db).Table(activityInboxTable).
		Where("event_id = ? AND processed_at IS NULL", eventID).
		Updates(map[string]any{
			"attempts":   activityInboxMaxAttempts,
			"last_error": cause.Error(),
		}).Error; err != nil {
		slog.ErrorContext(ctx, "mark corrupt queued activity failed", "event_id", eventID, "error", err)
	}
}

func toQueuedWorkoutRecord(cmd *command.ProcessWorkoutXpCommand) queuedWorkoutRecord {
	return queuedWorkoutRecord{
		UserID:           cmd.UserID,
		SessionID:        cmd.SessionID,
		ActivityDate:     cmd.ActivityDate,
		TotalSets:        cmd.TotalSets,
		TotalVolumeKg:    cmd.TotalVolumeKg,
		VolumeRatio:      cmd.VolumeRatio,
		AverageFormScore: cmd.AverageFormScore,
		HasNewPR:         cmd.HasNewPR,
		CurrentStreak:    cmd.CurrentStreak,
		CompletedAt:      cmd.CompletedAt,
	}
}

func toQueuedNutritionRecord(cmd *command.ProcessNutritionActivityCommand) queuedNutritionRecord {
	return queuedNutritionRecord{
		UserID:       cmd.UserID,
		ActivityDate: cmd.ActivityDate,
		RecordedAt:   cmd.RecordedAt,
	}
}

func decodeQueuedActivity(eventID, source string, raw []byte) (service.PendingActivity, error) {
	activity := service.PendingActivity{ID: eventID}
	switch source {
	case "WORKOUT":
		var rec queuedWorkoutRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return service.PendingActivity{}, fmt.Errorf("decode workout payload: %w", err)
		}
		activity.Workout = &command.ProcessWorkoutXpCommand{
			UserID:           rec.UserID,
			SessionID:        rec.SessionID,
			ActivityDate:     rec.ActivityDate,
			TotalSets:        rec.TotalSets,
			TotalVolumeKg:    rec.TotalVolumeKg,
			VolumeRatio:      rec.VolumeRatio,
			AverageFormScore: rec.AverageFormScore,
			HasNewPR:         rec.HasNewPR,
			CurrentStreak:    rec.CurrentStreak,
			CompletedAt:      rec.CompletedAt,
		}
	case "NUTRITION":
		var rec queuedNutritionRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return service.PendingActivity{}, fmt.Errorf("decode nutrition payload: %w", err)
		}
		activity.Nutrition = &command.ProcessNutritionActivityCommand{
			UserID:       rec.UserID,
			ActivityDate: rec.ActivityDate,
			RecordedAt:   rec.RecordedAt,
		}
	default:
		return service.PendingActivity{}, fmt.Errorf("unknown activity source %q", source)
	}
	return activity, nil
}
