package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/shared/aiusage"
	"gorm.io/gorm"
)

type Repository struct {
	db    *gorm.DB
	table string
}

var (
	_ aiusage.Reader   = (*Repository)(nil)
	_ aiusage.Recorder = (*Repository)(nil)
)

func NewRepository(db *gorm.DB, schema string) *Repository {
	statement := &gorm.Statement{DB: db}
	return &Repository{db: db, table: statement.Quote(schema + ".model_usage")}
}

func (r *Repository) RecordModelUsage(ctx context.Context, call aiusage.Call) error {
	var input, output *int64
	if call.Tokens != nil {
		input = &call.Tokens.Input
		output = &call.Tokens.Output
	}
	err := r.db.WithContext(ctx).Exec(`
		INSERT INTO `+r.table+` (started_at, model, feature, input_tokens, output_tokens)
		VALUES (?, ?, ?, ?, ?)`,
		call.StartedAt, call.Model, call.Feature, input, output,
	).Error
	if err != nil {
		return fmt.Errorf("insert model usage into %s: %w", r.table, err)
	}
	return nil
}

func (r *Repository) ListModelUsage(
	ctx context.Context, now time.Time, rangeDays int,
) ([]aiusage.Row, error) {
	var rows []aiusage.Row
	err := r.db.WithContext(ctx).Raw(`
		WITH local_day AS (
			SELECT 'Asia/Ho_Chi_Minh'::text AS zone,
				(CAST(? AS timestamptz) AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS today
		)
		SELECT to_char(started_at AT TIME ZONE zone, 'YYYY-MM-DD') AS day, model, feature,
			COUNT(*) AS calls, COUNT(input_tokens) AS calls_with_usage,
			COALESCE(SUM(input_tokens), 0) AS input_tokens,
			COALESCE(SUM(output_tokens), 0) AS output_tokens
		FROM `+r.table+` CROSS JOIN local_day
		WHERE started_at >= ((today - CAST(? AS integer) + 1)::timestamp AT TIME ZONE zone)
		  AND started_at < ((today + 1)::timestamp AT TIME ZONE zone)
		GROUP BY day, model, feature
		ORDER BY day DESC, model, feature`, now, rangeDays).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("aggregate model usage from %s: %w", r.table, err)
	}
	return rows, nil
}
