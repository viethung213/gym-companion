package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	"github.com/viethung213/gym-companion/internal/gamification/domain/vo"
)

// RewardWorkoutShareCommand carries a workout session that was just shared to the community.
type RewardWorkoutShareCommand struct {
	UserID    string
	SessionID string
	SharedAt  time.Time
}

// RewardWorkoutShareHandler pays the small FitCoins reward for sharing a workout.
// A session can be shared once, and the wallet caps EARN_SHARE at one reward per day.
type RewardWorkoutShareHandler struct {
	rewarder port.WalletRewarder
}

// NewRewardWorkoutShareHandler builds the handler on top of the wallet rewarder.
func NewRewardWorkoutShareHandler(rewarder port.WalletRewarder) *RewardWorkoutShareHandler {
	return &RewardWorkoutShareHandler{rewarder: rewarder}
}

// Handle awards the share reward; repeated deliveries and extra shares on the same day are skipped.
func (h *RewardWorkoutShareHandler) Handle(ctx context.Context, cmd *RewardWorkoutShareCommand) error {
	if cmd == nil || cmd.UserID == "" || cmd.SessionID == "" {
		return errors.New("reward workout share: user id and session id are required")
	}
	sharedAt := cmd.SharedAt.UTC()
	if sharedAt.IsZero() {
		sharedAt = time.Now().UTC()
	}
	sessionID := cmd.SessionID
	if _, err := h.rewarder.AwardCoins(ctx, port.AwardCoinsInput{
		UserID:         cmd.UserID,
		Amount:         vo.ShareCoinReward,
		Reason:         vo.ReasonEarnShare,
		ReferenceID:    &sessionID,
		IdempotencyKey: "SHARE:" + sessionID,
		ActivityDate:   sharedAt.Format("2006-01-02"),
		OccurredAt:     sharedAt,
	}); err != nil {
		return fmt.Errorf("reward workout share: %w", err)
	}
	return nil
}
