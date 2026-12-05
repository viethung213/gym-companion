package persistence

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"gorm.io/gorm"
)

type ModelUsageRepository struct {
	db *gorm.DB
}

var (
	_ port.ModelUsageRecorder = (*ModelUsageRepository)(nil)
	_ port.ModelUsageReader   = (*ModelUsageRepository)(nil)
)

func NewModelUsageRepository(db *gorm.DB) *ModelUsageRepository {
	return &ModelUsageRepository{db: db}
}

func (r *ModelUsageRepository) RecordModelUsage(
	ctx context.Context, record port.ModelUsage,
) error {
	var input, output *int64
	if record.Tokens != nil {
		input = &record.Tokens.Input
		output = &record.Tokens.Output
	}
	err := r.db.WithContext(ctx).Exec(`
		INSERT INTO coaching.model_usage (started_at, model, feature, input_tokens, output_tokens)
		VALUES (?, ?, ?, ?, ?)`,
		record.StartedAt, record.Model, record.Feature, input, output,
	).Error
	if err != nil {
		return fmt.Errorf("insert coaching model usage: %w", err)
	}
	return nil
}

func (r *ModelUsageRepository) ListModelUsage(
	ctx context.Context, now time.Time, rangeDays int,
) ([]port.ModelUsageRow, error) {
	var rows []port.ModelUsageRow
	err := r.db.WithContext(ctx).Raw(`
		WITH local_day AS (
			SELECT 'Asia/Ho_Chi_Minh'::text AS zone,
				(CAST(? AS timestamptz) AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS today
		)
		SELECT to_char(started_at AT TIME ZONE zone, 'YYYY-MM-DD') AS day, model, feature,
			COUNT(*) AS calls, COUNT(input_tokens) AS calls_with_usage,
			COALESCE(SUM(input_tokens), 0) AS input_tokens,
			COALESCE(SUM(output_tokens), 0) AS output_tokens
		FROM coaching.model_usage CROSS JOIN local_day
		WHERE started_at >= ((today - CAST(? AS integer) + 1)::timestamp AT TIME ZONE zone)
		  AND started_at < ((today + 1)::timestamp AT TIME ZONE zone)
		GROUP BY day, model, feature
		ORDER BY day DESC, model, feature`, now, rangeDays).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("aggregate coaching model usage: %w", err)
	}
	return rows, nil
}
