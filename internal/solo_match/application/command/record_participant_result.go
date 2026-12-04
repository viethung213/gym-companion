package command

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/repository"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/service"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

type RecordParticipantResultCommand struct {
	MatchID     string
	UserID      string
	ScoreValue  float64
	CompletedAt time.Time
}

type RecordParticipantResultHandler struct {
	matchRepo     repository.SoloMatchRepository
	eventRecorder port.EventRecorder
	botRepo       repository.BotRepository
	txManager     port.TransactionManager
	resolver      *service.MatchResolver
}

func NewRecordParticipantResultHandler(
	matchRepo repository.SoloMatchRepository,
	eventRecorder port.EventRecorder,
	txManager port.TransactionManager,
	resolver *service.MatchResolver,
	botRepo repository.BotRepository,
) *RecordParticipantResultHandler {
	if resolver == nil {
		resolver = service.NewMatchResolver()
	}
	return &RecordParticipantResultHandler{
		matchRepo:     matchRepo,
		eventRecorder: eventRecorder,
		botRepo:       botRepo,
		txManager:     txManager,
		resolver:      resolver,
	}
}

func (h *RecordParticipantResultHandler) Handle(ctx context.Context, cmd RecordParticipantResultCommand) error {
	completedAt := cmd.CompletedAt
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}

	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		match, err := h.matchRepo.FindByIDForUpdate(txCtx, cmd.MatchID)
		if err != nil {
			return fmt.Errorf("find match %s: %w", cmd.MatchID, err)
		}
		if match == nil {
			return fmt.Errorf("match %s not found", cmd.MatchID)
		}
		if ignoreLateWorkoutEvent(txCtx, match, "result", cmd.UserID) {
			return nil
		}

		if err := match.RecordParticipantResult(cmd.UserID, cmd.ScoreValue, completedAt, h.resolver); err != nil {
			return fmt.Errorf("record participant result: %w", err)
		}

		if err := h.matchRepo.Save(txCtx, match); err != nil {
			return fmt.Errorf("save match: %w", err)
		}

		if match.Status() != valueobject.MatchStatusCompleted {
			return nil
		}
		return h.recordCompletion(txCtx, match, completedAt)
	})
}

func (h *RecordParticipantResultHandler) recordCompletion(ctx context.Context, match *aggregate.SoloMatch, completedAt time.Time) error {
	botUserID, err := botParticipantID(ctx, h.botRepo, match)
	if err != nil {
		return err
	}
	completed := completedEvent(match, botUserID, endedAtOf(match, completedAt))
	if err := h.eventRecorder.RecordEvents(ctx, []any{completed}); err != nil {
		return fmt.Errorf("record outbox event: %w", err)
	}
	return nil
}
