package query

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/domain/repository"
)

// GetStreakQuery defines parameters for retrieving current streak status.
type GetStreakQuery struct {
	UserID           string
	CurrentLocalDate string // YYYY-MM-DD
}

// GetStreakResult contains the user's streak status.
type GetStreakResult struct {
	CurrentStreak    int32
	LongestStreak    int32
	LastActivityDate string
	IsActiveToday    bool
	UpdatedAt        time.Time
	CanRepair        bool
	MissedDays       int32
	RepairableStreak int32
	RepairCost       int64
}

// GetStreakHandler handles GetStreakQuery.
type GetStreakHandler struct {
	userStreakRepo repository.UserStreakRepository
}

// NewGetStreakHandler constructs GetStreakHandler.
func NewGetStreakHandler(userStreakRepo repository.UserStreakRepository) *GetStreakHandler {
	return &GetStreakHandler{userStreakRepo: userStreakRepo}
}

// Handle retrieves streak status without altering any database records (BR-ST-01, ADR-0001).
// Computes virtual streak display: if inactivity delta >= 2 days, displays CurrentStreak = 0.
// If daysDiff <= 0 (e.g. activity completed today or local timezone is ahead of server UTC),
// IsActiveToday is strictly marked as true.
func (h *GetStreakHandler) Handle(ctx context.Context, q GetStreakQuery) (*GetStreakResult, error) {
	streak, err := h.userStreakRepo.FindByID(ctx, q.UserID)
	if err != nil {
		return nil, fmt.Errorf("find user streak: %w", err)
	}

	if streak == nil {
		return &GetStreakResult{
			CurrentStreak:    0,
			LongestStreak:    0,
			LastActivityDate: "",
			IsActiveToday:    false,
			UpdatedAt:        time.Now().UTC(),
		}, nil
	}

	status := streak.DisplayStatus(q.CurrentLocalDate)

	return &GetStreakResult{
		CurrentStreak:    status.CurrentStreak,
		LongestStreak:    streak.LongestStreak(),
		LastActivityDate: streak.LastActivityDate(),
		IsActiveToday:    status.IsActiveToday,
		UpdatedAt:        streak.UpdatedAt(),
		CanRepair:        status.Eligibility.CanRepair,
		MissedDays:       status.Eligibility.MissedDays,
		RepairableStreak: status.Eligibility.RepairableStreak,
		RepairCost:       status.Eligibility.RepairCost,
	}, nil
}
