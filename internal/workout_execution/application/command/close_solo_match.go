package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
)

const (
	// soloMatchCancelledReason marks sessions aborted because solo_match ended the match, not the player.
	soloMatchCancelledReason = "solo_match_cancelled"
	// cancelBroadcastSettle gives the CANCELLED broadcast time to reach open streams before the room is deleted.
	cancelBroadcastSettle = 100 * time.Millisecond
)

type CloseSoloMatchCommand struct {
	MatchID string
	Reason  string
}

// CloseSoloMatchHandler shuts the workout side of a match that solo_match cancelled.
type CloseSoloMatchHandler struct {
	liveSync port.SoloMatchLiveSyncPort
	bots     port.SoloBotCanceler
	sessions closedMatchSessions
	settle   time.Duration
}

func NewCloseSoloMatchHandler(
	liveSync port.SoloMatchLiveSyncPort,
	bots port.SoloBotCanceler,
	sessionRepo repository.WorkoutSessionRepository,
	eventRecorder port.EventRecorder,
	txManager port.TxManager,
) *CloseSoloMatchHandler {
	return &CloseSoloMatchHandler{
		liveSync: liveSync,
		bots:     bots,
		sessions: closedMatchSessions{repo: sessionRepo, recorder: eventRecorder, tx: txManager},
		settle:   cancelBroadcastSettle,
	}
}

// Handle marks the match closed before aborting its sessions: a player entering concurrently
// either sees the marker or has already saved a session that this pass aborts.
// Every step is idempotent, so a redelivered event is safe.
func (h *CloseSoloMatchHandler) Handle(ctx context.Context, cmd CloseSoloMatchCommand) error {
	if cmd.MatchID == "" {
		return nil
	}
	if err := h.liveSync.MarkMatchClosed(ctx, cmd.MatchID); err != nil {
		return fmt.Errorf("mark solo match closed: %w", err)
	}
	if err := h.sessions.abortAll(ctx, cmd.MatchID); err != nil {
		return err
	}

	var publishErr error
	if err := h.liveSync.PublishMyProgress(ctx, cmd.MatchID, port.ParticipantProgress{
		UserID: "SYSTEM",
		Status: "CANCELLED",
	}); err != nil {
		publishErr = fmt.Errorf("broadcast solo match cancel: %w", err)
	}
	h.bots.CancelBot(cmd.MatchID)

	select {
	case <-ctx.Done():
		return errors.Join(publishErr, ctx.Err())
	case <-time.After(h.settle):
	}
	var delErr error
	if err := h.liveSync.DelRoom(ctx, cmd.MatchID); err != nil {
		delErr = fmt.Errorf("delete solo match room: %w", err)
	}
	return errors.Join(publishErr, delErr)
}

// closedMatchSessions aborts the workout sessions of a match solo_match has closed.
// The abort records only WorkoutSessionAborted: solo_match already settled the match.
type closedMatchSessions struct {
	repo     repository.WorkoutSessionRepository
	recorder port.EventRecorder
	tx       port.TxManager
}

func (c closedMatchSessions) abortAll(ctx context.Context, matchID string) error {
	if c.repo == nil {
		return nil
	}
	sessions, err := c.repo.FindInProgressBySoloMatchID(ctx, matchID)
	if err != nil {
		return fmt.Errorf("find sessions of closed solo match: %w", err)
	}
	var errs []error
	for _, listed := range sessions {
		errs = append(errs, c.abort(ctx, listed.ID()))
	}
	return errors.Join(errs...)
}

// abort re-reads the session under lock: it may have finished since it was listed.
func (c closedMatchSessions) abort(ctx context.Context, sessionID string) error {
	abortFn := func(txCtx context.Context) error {
		sess, err := c.repo.FindByIDForUpdate(txCtx, sessionID)
		if err != nil {
			return fmt.Errorf("lock workout session %s: %w", sessionID, err)
		}
		if sess == nil || sess.Status() != aggregate.StatusInProgress {
			return nil
		}
		if err := sess.Abort(soloMatchCancelledReason); err != nil {
			return fmt.Errorf("abort workout session %s: %w", sessionID, err)
		}
		if err := c.repo.Save(txCtx, sess); err != nil {
			return fmt.Errorf("save aborted workout session %s: %w", sessionID, err)
		}
		if c.recorder == nil {
			return nil
		}
		return c.recorder.RecordEvents(txCtx, sess.PopEvents())
	}
	if c.tx == nil {
		return abortFn(ctx)
	}
	return c.tx.WithTransaction(ctx, abortFn)
}
