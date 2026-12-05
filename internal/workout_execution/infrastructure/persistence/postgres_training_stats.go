package persistence

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"gorm.io/gorm"
)

var _ query.TrainingStatsReader = (*PostgresWorkoutSessionRepository)(nil)

// ReadTrainingStats reads both aggregates from the same PostgreSQL snapshot.
func (r *PostgresWorkoutSessionRepository) ReadTrainingStats(
	ctx context.Context, window query.TrainingStatsWindow,
) (query.TrainingStats, error) {
	var stats query.TrainingStats
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Raw(`
			SELECT sets.exercise_id, COUNT(DISTINCT sets.session_id) AS workout_count
			FROM workout_execution.workout_sessions AS sessions
			JOIN workout_execution.workout_set_logs AS sets ON sets.session_id = sessions.id
			WHERE sessions.started_at >= ? AND sessions.started_at < ?
			GROUP BY sets.exercise_id
			ORDER BY workout_count DESC, sets.exercise_id COLLATE "C"
			LIMIT 10`, window.Start, window.End).Scan(&stats.TopExercises).Error
		if err != nil {
			return fmt.Errorf("count workouts by exercise: %w", err)
		}

		err = tx.Raw(`
			WITH session_counts AS (
				SELECT (started_at AT TIME ZONE ?)::date AS day,
					COUNT(*) FILTER (WHERE status = ?) AS completed,
					COUNT(*) FILTER (WHERE status = ?) AS aborted,
					COUNT(*) FILTER (WHERE status = ?) AS anomalous,
					COUNT(*) FILTER (WHERE status = ?) AS in_progress
				FROM workout_execution.workout_sessions
				WHERE started_at >= ? AND started_at < ?
				GROUP BY day
			)
			SELECT to_char(calendar.day, 'YYYY-MM-DD') AS date,
				COALESCE(session_counts.completed, 0) AS completed,
				COALESCE(session_counts.aborted, 0) AS aborted,
				COALESCE(session_counts.anomalous, 0) AS anomalous,
				COALESCE(session_counts.in_progress, 0) AS in_progress
			FROM generate_series(CAST(? AS date)::timestamp,
				CAST(? AS date)::timestamp - interval '1 day', interval '1 day') AS calendar(day)
			LEFT JOIN session_counts ON session_counts.day = calendar.day::date
			ORDER BY calendar.day`,
			window.Start.Location().String(),
			aggregate.StatusCompleted.String(), aggregate.StatusAborted.String(),
			aggregate.StatusAnomalous.String(), aggregate.StatusInProgress.String(),
			window.Start, window.End, window.Start.Format(time.DateOnly), window.End.Format(time.DateOnly),
		).Scan(&stats.Days).Error
		if err != nil {
			return fmt.Errorf("count workout sessions by day: %w", err)
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return query.TrainingStats{}, fmt.Errorf("read training statistics snapshot: %w", err)
	}
	return stats, nil
}
