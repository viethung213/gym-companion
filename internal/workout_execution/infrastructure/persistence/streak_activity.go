package persistence

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
)

func CompletedWorkoutActivities(
	ctx context.Context, db *sql.DB, userID string, start, end time.Time,
) ([]port.CompletedActivity, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, ended_at, COALESCE(total_sets, 0), COALESCE(total_volume, 0), average_form_score
		FROM workout_execution.workout_sessions
		WHERE user_id = $1 AND status = 'COMPLETED' AND ended_at >= $2 AND ended_at < $3
		ORDER BY ended_at, id`, userID, start, end)
	if err != nil {
		return nil, fmt.Errorf("read completed workout history: %w", err)
	}
	defer rows.Close()
	var activities []port.CompletedActivity
	for rows.Next() {
		var activity port.CompletedActivity
		var form sql.NullFloat64
		if err := rows.Scan(&activity.SessionID, &activity.CompletedAt, &activity.TotalSets, &activity.TotalVolumeKg, &form); err != nil {
			return nil, fmt.Errorf("read completed workout metrics: %w", err)
		}
		if form.Valid {
			score := float32(form.Float64)
			activity.AverageFormScore = &score
		}
		activities = append(activities, activity)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate completed workouts: %w", err)
	}
	return activities, nil
}
