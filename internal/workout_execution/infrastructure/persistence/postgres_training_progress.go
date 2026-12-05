package persistence

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"gorm.io/gorm"
)

var _ query.TrainingProgressReader = (*PostgresWorkoutSessionRepository)(nil)

// ReadTrainingProgress reads a user's completed sessions in the window, and
// their lifetime totals, from one PostgreSQL snapshot. Weeks start on Monday
// in the window's time zone.
func (r *PostgresWorkoutSessionRepository) ReadTrainingProgress(
	ctx context.Context, window query.TrainingProgressWindow,
) (query.TrainingProgressRecords, error) {
	zone := window.Start.Location().String()
	completed := aggregate.StatusCompleted.String()
	var records query.TrainingProgressRecords
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Raw(`
			SELECT to_char(date_trunc('week', started_at AT TIME ZONE ?), 'YYYY-MM-DD') AS week_start,
				COUNT(*) AS sessions,
				COALESCE(SUM(FLOOR(EXTRACT(EPOCH FROM ended_at - started_at) / 60)), 0)::bigint AS minutes
			FROM workout_execution.workout_sessions
			WHERE user_id = ? AND status = ? AND started_at >= ? AND started_at < ?
			GROUP BY week_start`,
			zone, window.UserID, completed, window.Start, window.End,
		).Scan(&records.Weeks).Error
		if err != nil {
			return fmt.Errorf("count sessions by week: %w", err)
		}

		err = tx.Raw(`
			SELECT to_char(date_trunc('week', sessions.started_at AT TIME ZONE ?), 'YYYY-MM-DD') AS week_start,
				sets.exercise_id, sets.weight, sets.actual_reps AS reps, COUNT(*) AS sets
			FROM workout_execution.workout_sessions AS sessions
			JOIN workout_execution.workout_set_logs AS sets ON sets.session_id = sessions.id
			WHERE sessions.user_id = ? AND sessions.status = ?
				AND sessions.started_at >= ? AND sessions.started_at < ?
			GROUP BY week_start, sets.exercise_id, sets.weight, sets.actual_reps`,
			zone, window.UserID, completed, window.Start, window.End,
		).Scan(&records.SetGroups).Error
		if err != nil {
			return fmt.Errorf("count sets by week and exercise: %w", err)
		}

		err = tx.Raw(`
			SELECT sets.exercise_id, COUNT(DISTINCT sets.session_id) AS sessions
			FROM workout_execution.workout_sessions AS sessions
			JOIN workout_execution.workout_set_logs AS sets ON sets.session_id = sessions.id
			WHERE sessions.user_id = ? AND sessions.status = ?
				AND sessions.started_at >= ? AND sessions.started_at < ?
			GROUP BY sets.exercise_id`,
			window.UserID, completed, window.Start, window.End,
		).Scan(&records.ExerciseSessions).Error
		if err != nil {
			return fmt.Errorf("count sessions by exercise: %w", err)
		}

		var lifetime struct {
			Sessions int64
			VolumeKg float64
		}
		err = tx.Raw(`
			SELECT COUNT(*) AS sessions, COALESCE(SUM(total_volume), 0) AS volume_kg
			FROM workout_execution.workout_sessions
			WHERE user_id = ? AND status = ?`,
			window.UserID, completed,
		).Scan(&lifetime).Error
		if err != nil {
			return fmt.Errorf("sum lifetime sessions: %w", err)
		}
		records.LifetimeSessions, records.LifetimeVolumeKg = lifetime.Sessions, lifetime.VolumeKg
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return query.TrainingProgressRecords{}, fmt.Errorf("read training progress snapshot: %w", err)
	}
	return records, nil
}
