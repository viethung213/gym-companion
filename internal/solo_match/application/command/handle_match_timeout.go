package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/repository"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

type HandleMatchTimeoutCommand struct {
	Now                 time.Time
	Limit               int
	InProgressThreshold time.Duration
}

type HandleMatchTimeoutHandler struct {
	matchRepo     repository.SoloMatchRepository
	eventRecorder port.EventRecorder
	txManager     port.TransactionManager
	botRepo       repository.BotRepository
}

func NewHandleMatchTimeoutHandler(
	matchRepo repository.SoloMatchRepository,
	eventRecorder port.EventRecorder,
	txManager port.TransactionManager,
	botRepo ...repository.BotRepository,
) *HandleMatchTimeoutHandler {
	var br repository.BotRepository
	if len(botRepo) > 0 {
		br = botRepo[0]
	}
	return &HandleMatchTimeoutHandler{
		matchRepo:     matchRepo,
		eventRecorder: eventRecorder,
		txManager:     txManager,
		botRepo:       br,
	}
}

func (h *HandleMatchTimeoutHandler) Handle(ctx context.Context, cmd HandleMatchTimeoutCommand) error {
	now := cmd.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	limit := cmd.Limit
	if limit <= 0 {
		limit = 50
	}

	inProgressThreshold := cmd.InProgressThreshold
	if inProgressThreshold <= 0 {
		inProgressThreshold = 35 * time.Minute
	}

	// Hai lượt quét độc lập: lượt này lỗi không được chặn lượt kia.
	return errors.Join(
		h.sweep(ctx, "unready", now, func() ([]*aggregate.SoloMatch, error) {
			return h.matchRepo.FindUnreadyExpiredMatches(ctx, now, limit)
		}, h.cancelNoShow),
		h.sweep(ctx, "in-progress", now, func() ([]*aggregate.SoloMatch, error) {
			return h.matchRepo.FindExpiredInProgressMatches(ctx, now.Add(-inProgressThreshold), limit)
		}, h.timeoutInProgress),
	)
}

// sweep settles each listed match in its own transaction; one failing match is logged and does not stop the rest.
func (h *HandleMatchTimeoutHandler) sweep(
	ctx context.Context,
	kind string,
	now time.Time,
	list func() ([]*aggregate.SoloMatch, error),
	settle func(ctx context.Context, matchID string, now time.Time) error,
) error {
	matches, err := list()
	if err != nil {
		return fmt.Errorf("find %s expired matches: %w", kind, err)
	}
	for _, listed := range matches {
		if err := settle(ctx, listed.ID(), now); err != nil {
			slog.ErrorContext(ctx, "Failed to settle expired match",
				slog.String("kind", kind), slog.String("match_id", listed.ID()), slog.Any("error", err))
		}
	}
	return nil
}

// cancelNoShow re-reads the match under lock: the listed copy may be stale if it was activated or left meanwhile.
func (h *HandleMatchTimeoutHandler) cancelNoShow(ctx context.Context, matchID string, now time.Time) error {
	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		match, err := h.matchRepo.FindByIDForUpdate(txCtx, matchID)
		if err != nil {
			return fmt.Errorf("find match: %w", err)
		}
		if match == nil {
			return nil
		}
		if err := match.CancelOnNoShow(now); err != nil {
			if errors.Is(err, derror.ErrMatchNotPendingReady) || errors.Is(err, derror.ErrMatchNotTimedOutYet) {
				return nil
			}
			return fmt.Errorf("cancel no-show match: %w", err)
		}
		if err := h.matchRepo.Save(txCtx, match); err != nil {
			return fmt.Errorf("save match: %w", err)
		}
		cancelled := &event.SoloMatchCancelled{
			MatchID:     match.ID(),
			Reason:      event.ReasonReadyTimeout,
			CancelledAt: now.UTC(),
		}
		return h.eventRecorder.RecordEvents(txCtx, []any{cancelled})
	})
}

// timeoutInProgress re-reads the match under lock: the listed copy may be stale if a result was recorded meanwhile.
func (h *HandleMatchTimeoutHandler) timeoutInProgress(ctx context.Context, matchID string, now time.Time) error {
	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		match, err := h.matchRepo.FindByIDForUpdate(txCtx, matchID)
		if err != nil {
			return fmt.Errorf("find match: %w", err)
		}
		if match == nil {
			return nil
		}
		if err := match.TimeoutInProgress(now); err != nil {
			if errors.Is(err, derror.ErrMatchNotActive) {
				return nil
			}
			return fmt.Errorf("timeout in-progress match: %w", err)
		}
		if err := h.matchRepo.Save(txCtx, match); err != nil {
			return fmt.Errorf("save match: %w", err)
		}
		if match.Status() != valueobject.MatchStatusForfeited {
			cancelled := &event.SoloMatchCancelled{
				MatchID:     match.ID(),
				Reason:      event.ReasonInProgressTimeout,
				CancelledAt: now.UTC(),
			}
			return h.eventRecorder.RecordEvents(txCtx, []any{cancelled})
		}
		return h.recordTimeoutForfeit(txCtx, match, now)
	})
}

// recordTimeoutForfeit records the forfeit and completion of a match where only one player finished in time.
func (h *HandleMatchTimeoutHandler) recordTimeoutForfeit(ctx context.Context, match *aggregate.SoloMatch, now time.Time) error {
	botUserID, err := botParticipantID(ctx, h.botRepo, match)
	if err != nil {
		return err
	}
	winnerID := winnerIDOf(match)
	forfeitedByID := match.Participants()[0].UserID()
	if forfeitedByID == winnerID {
		forfeitedByID = match.Participants()[1].UserID()
	}
	endedAt := endedAtOf(match, now)
	return h.eventRecorder.RecordEvents(ctx, []any{
		&event.SoloMatchForfeited{
			MatchID:       match.ID(),
			ForfeitedByID: forfeitedByID,
			WinnerID:      winnerID,
			BotUserID:     botUserID,
			Reason:        event.ReasonInProgressTimeout,
			ForfeitedAt:   endedAt,
		},
		completedEvent(match, botUserID, endedAt),
	})
}
