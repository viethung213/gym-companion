package command

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/repository"
)

type RecordParticipantAbortCommand struct {
	MatchID string
	UserID  string
	Reason  string
}

type RecordParticipantAbortHandler struct {
	matchRepo     repository.SoloMatchRepository
	eventRecorder port.EventRecorder
	botRepo       repository.BotRepository
	txManager     port.TransactionManager
}

func NewRecordParticipantAbortHandler(
	matchRepo repository.SoloMatchRepository,
	eventRecorder port.EventRecorder,
	txManager port.TransactionManager,
	botRepo repository.BotRepository,
) *RecordParticipantAbortHandler {
	return &RecordParticipantAbortHandler{
		matchRepo:     matchRepo,
		eventRecorder: eventRecorder,
		botRepo:       botRepo,
		txManager:     txManager,
	}
}

func (h *RecordParticipantAbortHandler) Handle(ctx context.Context, cmd RecordParticipantAbortCommand) error {
	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		match, err := h.matchRepo.FindByIDForUpdate(txCtx, cmd.MatchID)
		if err != nil {
			return fmt.Errorf("find match %s: %w", cmd.MatchID, err)
		}
		if match == nil {
			return fmt.Errorf("match %s not found", cmd.MatchID)
		}
		if ignoreLateWorkoutEvent(txCtx, match, "abort", cmd.UserID) {
			return nil
		}

		if err := match.ForfeitParticipant(cmd.UserID, cmd.Reason); err != nil {
			return fmt.Errorf("forfeit participant: %w", err)
		}

		if err := h.matchRepo.Save(txCtx, match); err != nil {
			return fmt.Errorf("save match: %w", err)
		}

		return h.recordForfeit(txCtx, match, cmd)
	})
}

func (h *RecordParticipantAbortHandler) recordForfeit(ctx context.Context, match *aggregate.SoloMatch, cmd RecordParticipantAbortCommand) error {
	botUserID, err := botParticipantID(ctx, h.botRepo, match)
	if err != nil {
		return err
	}
	endedAt := endedAtOf(match, time.Now())
	forfeited := &event.SoloMatchForfeited{
		MatchID:       match.ID(),
		ForfeitedByID: cmd.UserID,
		WinnerID:      winnerIDOf(match),
		BotUserID:     botUserID,
		Reason:        cmd.Reason,
		ForfeitedAt:   endedAt,
	}
	if err := h.eventRecorder.RecordEvents(ctx, []any{forfeited, completedEvent(match, botUserID, endedAt)}); err != nil {
		return fmt.Errorf("record outbox events: %w", err)
	}
	return nil
}
