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

	// 1. Hủy các trận PENDING_READY quá hạn ready_deadline (60s check-in window)
	unreadyMatches, uErr := h.matchRepo.FindUnreadyExpiredMatches(ctx, now, limit)
	if uErr != nil {
		return fmt.Errorf("find unready expired matches: %w", uErr)
	}
	for _, listed := range unreadyMatches {
		if err := h.cancelNoShow(ctx, listed.ID(), now); err != nil {
			slog.ErrorContext(ctx, "Failed to cancel expired match", slog.String("match_id", listed.ID()), slog.Any("error", err))
		}
	}

	// 2. Xử lý các trận IN_PROGRESS quá thời gian tối đa (mặc định 35 phút)
	inProgressThreshold := cmd.InProgressThreshold
	if inProgressThreshold <= 0 {
		inProgressThreshold = 35 * time.Minute
	}
	expiredMatches, eErr := h.matchRepo.FindExpiredInProgressMatches(ctx, now.Add(-inProgressThreshold), limit)
	if eErr != nil {
		slog.ErrorContext(ctx, "Find expired in-progress matches error", slog.Any("error", eErr))
		return nil
	}
	for _, listed := range expiredMatches {
		if err := h.timeoutInProgress(ctx, listed.ID(), now); err != nil {
			slog.ErrorContext(ctx, "Failed to timeout expired in-progress match", slog.String("match_id", listed.ID()), slog.Any("error", err))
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
	endedAt := now.UTC()
	winnerID := ""
	if match.WinnerID() != nil {
		winnerID = *match.WinnerID()
	}
	p1, p2 := match.Participants()[0], match.Participants()[1]
	forfeitedByID := p1.UserID()
	if forfeitedByID == winnerID {
		forfeitedByID = p2.UserID()
	}

	var botUserID string
	if h.botRepo != nil && winnerID != "" {
		isBot, err := h.botRepo.IsBot(ctx, forfeitedByID)
		if err != nil {
			return fmt.Errorf("check forfeited player is bot: %w", err)
		}
		if isBot {
			botUserID = forfeitedByID
		}
	}

	return h.eventRecorder.RecordEvents(ctx, []any{
		&event.SoloMatchForfeited{
			MatchID:       match.ID(),
			ForfeitedByID: forfeitedByID,
			WinnerID:      winnerID,
			BotUserID:     botUserID,
			Reason:        event.ReasonInProgressTimeout,
			ForfeitedAt:   endedAt,
		},
		&event.SoloMatchCompleted{
			MatchID:       match.ID(),
			ExerciseID:    match.ExerciseID(),
			ChallengeType: match.ChallengeType().String(),
			WinnerID:      winnerID,
			Player1ID:     p1.UserID(),
			Player1Score:  p1.Score().Value(),
			Player2ID:     p2.UserID(),
			Player2Score:  p2.Score().Value(),
			BotUserID:     botUserID,
			CompletedAt:   endedAt,
		},
	})
}
