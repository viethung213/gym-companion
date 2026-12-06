package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/service"
	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
	"gorm.io/gorm"
)

const streakResolutionsTable = "gamification.streak_day_resolutions"

type StreakResolutions struct{ db *gorm.DB }

var _ service.StreakResolutions = (*StreakResolutions)(nil)

func NewStreakResolutions(db *gorm.DB) *StreakResolutions { return &StreakResolutions{db: db} }

func (r *StreakResolutions) FindUncorrected(ctx context.Context, userID, day string) (*service.StreakResolution, error) {
	var row struct {
		PreviousStreak   int32
		FreezeAcquiredAt *time.Time
		FreezePrice      int64
	}
	err := GetDB(ctx, r.db).Table(streakResolutionsTable).
		Where("user_id = ? AND day = ? AND reconciled_at IS NULL", userID, day).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read streak day resolution: %w", err)
	}
	resolution := &service.StreakResolution{Previous: row.PreviousStreak}
	if row.FreezeAcquiredAt != nil {
		resolution.Freeze = &service.FreezeCredit{AcquiredAt: *row.FreezeAcquiredAt, Price: row.FreezePrice}
	}
	return resolution, nil
}

func (r *StreakResolutions) SaveResolution(ctx context.Context, userID, day string, decision service.StreakResolution) error {
	values := map[string]any{"user_id": userID, "day": day, "previous_streak": decision.Previous}
	if decision.Freeze != nil {
		values["freeze_acquired_at"] = decision.Freeze.AcquiredAt
		values["freeze_price"] = decision.Freeze.Price
	}
	if err := GetDB(ctx, r.db).Table(streakResolutionsTable).Create(values).Error; err != nil {
		return fmt.Errorf("save streak day resolution: %w", err)
	}
	return nil
}

func (r *StreakResolutions) Timeline(ctx context.Context, userID, day string) ([]aggregate.StreakDay, error) {
	var rows []struct {
		Day      time.Time
		Activity string
	}
	err := GetDB(ctx, r.db).Raw(`
		SELECT day,
		       CASE
		           WHEN BOOL_OR(activity IS NOT NULL AND activity <> 'FREEZE')
		               THEN MAX(activity) FILTER (WHERE activity <> 'FREEZE')
		           ELSE COALESCE(MAX(activity), '')
		       END AS activity
		FROM (
			SELECT activity_date AS day, activity_type AS activity
			FROM gamification.streak_history WHERE user_id = ? AND activity_date >= ?
			UNION ALL
			SELECT day, NULL::varchar AS activity
			FROM gamification.streak_day_resolutions WHERE user_id = ? AND day >= ?
		) AS timeline
		GROUP BY day ORDER BY day`, userID, day, userID, day).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("read streak timeline: %w", err)
	}
	days := make([]aggregate.StreakDay, 0, len(rows))
	for _, row := range rows {
		days = append(days, aggregate.StreakDay{Date: row.Day.Format(time.DateOnly), Activity: row.Activity})
	}
	return days, nil
}

func (r *StreakResolutions) UpdateCheckpoints(ctx context.Context, userID string, counts []aggregate.StreakDayCount) error {
	type checkpoint struct {
		Day    string `json:"day"`
		Before int32  `json:"before_count"`
	}
	values := make([]checkpoint, 0, len(counts))
	for _, count := range counts {
		values = append(values, checkpoint{Day: count.Date, Before: count.Before})
	}
	data, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("encode streak checkpoints: %w", err)
	}
	err = GetDB(ctx, r.db).Exec(`
		UPDATE gamification.streak_day_resolutions AS r
		SET previous_streak = rebased.before_count
		FROM jsonb_to_recordset(CAST(? AS jsonb)) AS rebased(day date, before_count int)
		WHERE r.user_id = ? AND r.day = rebased.day AND r.previous_streak <> rebased.before_count`,
		string(data), userID).Error
	if err != nil {
		return fmt.Errorf("update streak checkpoints: %w", err)
	}
	return nil
}

func (r *StreakResolutions) MarkCorrected(ctx context.Context, userID, day string, at time.Time) error {
	err := GetDB(ctx, r.db).Table(streakResolutionsTable).
		Where("user_id = ? AND day = ?", userID, day).Update("reconciled_at", at).Error
	if err != nil {
		return fmt.Errorf("mark streak day reconciled: %w", err)
	}
	return nil
}

func (r *StreakResolutions) AssignFreeze(ctx context.Context, userID, day string, credit service.FreezeCredit) error {
	result := GetDB(ctx, r.db).Table(streakResolutionsTable).
		Where("user_id = ? AND day = ? AND freeze_acquired_at IS NULL AND reconciled_at IS NULL", userID, day).
		Updates(map[string]any{"freeze_acquired_at": credit.AcquiredAt, "freeze_price": credit.Price})
	if result.Error != nil {
		return fmt.Errorf("move freeze to missed streak day: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("no unprotected streak resolution for %s", day)
	}
	return nil
}
