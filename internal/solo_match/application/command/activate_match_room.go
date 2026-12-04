package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/repository"
)

type ActivateMatchRoomCommand struct {
	MatchID   string
	StartedAt time.Time
}

// ActivateMatchRoomHandler starts a match once both players are in the arena room.
// It locks the row so a player leaving or a check-in timeout committed meanwhile is never overwritten.
type ActivateMatchRoomHandler struct {
	matchRepo repository.SoloMatchRepository
	txManager port.TransactionManager
}

func NewActivateMatchRoomHandler(
	matchRepo repository.SoloMatchRepository,
	txManager port.TransactionManager,
) *ActivateMatchRoomHandler {
	return &ActivateMatchRoomHandler{matchRepo: matchRepo, txManager: txManager}
}

func (h *ActivateMatchRoomHandler) Handle(ctx context.Context, cmd ActivateMatchRoomCommand) error {
	startedAt := cmd.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}

	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		match, err := h.matchRepo.FindByIDForUpdate(txCtx, cmd.MatchID)
		if err != nil {
			return fmt.Errorf("find match %s: %w", cmd.MatchID, err)
		}
		if match == nil {
			slog.WarnContext(ctx, "Match not found for room ready, skipping", slog.String("match_id", cmd.MatchID))
			return nil
		}

		if err := match.ActivateRoom(startedAt); err != nil {
			if errors.Is(err, derror.ErrMatchNotEligibleForActivation) {
				slog.InfoContext(ctx, "Match is not eligible for activation, skipping late room ready",
					slog.String("match_id", match.ID()), slog.Any("status", match.Status()))
				return nil
			}
			return fmt.Errorf("activate room: %w", err)
		}
		if err := h.matchRepo.Save(txCtx, match); err != nil {
			return fmt.Errorf("save activated match: %w", err)
		}
		slog.InfoContext(ctx, "Match activated", slog.String("match_id", match.ID()), slog.Any("started_at", match.StartedAt()))
		return nil
	})
}
