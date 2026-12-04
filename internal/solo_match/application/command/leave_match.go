package command

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/repository"
)

type LeaveMatchCommand struct {
	MatchID string
	UserID  string
	Now     time.Time
}

// LeaveMatchHandler lets a participant back out after matchmaking but before the duel starts.
type LeaveMatchHandler struct {
	matchRepo     repository.SoloMatchRepository
	eventRecorder port.EventRecorder
	txManager     port.TransactionManager
}

func NewLeaveMatchHandler(
	matchRepo repository.SoloMatchRepository,
	eventRecorder port.EventRecorder,
	txManager port.TransactionManager,
) *LeaveMatchHandler {
	return &LeaveMatchHandler{matchRepo: matchRepo, eventRecorder: eventRecorder, txManager: txManager}
}

func (h *LeaveMatchHandler) Handle(ctx context.Context, cmd LeaveMatchCommand) error {
	now := cmd.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		match, err := h.matchRepo.FindByIDForUpdate(txCtx, cmd.MatchID)
		if err != nil {
			return fmt.Errorf("find match %s: %w", cmd.MatchID, err)
		}
		if match == nil {
			return derror.ErrSoloMatchNotFound
		}

		if err := match.LeaveBeforeStart(cmd.UserID, now); err != nil {
			return err
		}
		if err := h.matchRepo.Save(txCtx, match); err != nil {
			return fmt.Errorf("save match: %w", err)
		}
		cancelled := &event.SoloMatchCancelled{
			MatchID:     match.ID(),
			Reason:      event.ReasonParticipantLeft,
			CancelledAt: now.UTC(),
		}
		if err := h.eventRecorder.RecordEvents(txCtx, []any{cancelled}); err != nil {
			return fmt.Errorf("record outbox events: %w", err)
		}
		return nil
	})
}
