package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/repository"
)

type JoinMatchmakingQueueCommand struct {
	UserID string
}

type JoinMatchmakingQueueResult struct {
	TicketID  string
	EventChan <-chan *port.MatchFoundEvent
}

type JoinMatchmakingQueueHandler struct {
	queuePort port.MatchmakerQueuePort
	matchRepo repository.SoloMatchRepository
	players   port.PlayerTransaction
	invites   OpenInviteReader
}

type OpenInviteReader interface {
	OpenByInviter(ctx context.Context, userID string) (*entity.Invite, error)
}

func NewJoinMatchmakingQueueHandler(
	queuePort port.MatchmakerQueuePort,
	matchRepo repository.SoloMatchRepository,
	players port.PlayerTransaction,
	invites OpenInviteReader,
) *JoinMatchmakingQueueHandler {
	return &JoinMatchmakingQueueHandler{
		queuePort: queuePort,
		matchRepo: matchRepo,
		players:   players,
		invites:   invites,
	}
}

func (h *JoinMatchmakingQueueHandler) Handle(ctx context.Context, cmd JoinMatchmakingQueueCommand) (*JoinMatchmakingQueueResult, error) {
	var result *JoinMatchmakingQueueResult
	err := h.players.WithPlayers(ctx, []string{cmd.UserID}, func(txCtx context.Context) error {
		var err error
		result, err = h.enqueue(ctx, txCtx, cmd.UserID)
		return err
	})
	if err != nil {
		if result != nil {
			// The queue is outside the transaction, so a failed join can leave its ticket behind.
			cancelErr := h.queuePort.Cancel(context.WithoutCancel(ctx), result.TicketID, cmd.UserID)
			err = errors.Join(err, cancelErr)
		}
		return nil, err
	}
	return result, nil
}

// enqueue returns a result alongside the error when the ticket may already be in the queue.

func (h *JoinMatchmakingQueueHandler) enqueue(
	streamCtx, ctx context.Context, userID string,
) (*JoinMatchmakingQueueResult, error) {
	if h.matchRepo != nil {
		activeMatch, err := h.matchRepo.FindActiveByUserID(ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("check active match: %w", err)
		}
		if activeMatch != nil {
			return nil, derror.ErrActiveMatchAlreadyExists
		}
	}

	open, err := h.invites.OpenByInviter(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("check open invite: %w", err)
	}
	if open != nil {
		return nil, derror.ErrInviteOpen
	}

	if h.queuePort != nil {
		inQueue, queueErr := h.queuePort.IsUserInQueue(ctx, userID)
		if queueErr != nil {
			return nil, fmt.Errorf("check user in queue: %w", queueErr)
		}
		if inQueue {
			return nil, derror.ErrUserAlreadyInQueue
		}
	}

	ticketID := "ticket_" + uuid.New().String()
	ticket, err := aggregate.NewMatchmakingTicket(ticketID, userID, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("create matchmaking ticket: %w", err)
	}

	eventChan, err := h.queuePort.ListenMatch(streamCtx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("listen match queue: %w", err)
	}

	result := &JoinMatchmakingQueueResult{
		TicketID:  ticketID,
		EventChan: eventChan,
	}
	if err := h.queuePort.Enqueue(ctx, ticket); err != nil {
		if errors.Is(err, derror.ErrUserAlreadyInQueue) {
			return nil, derror.ErrUserAlreadyInQueue
		}
		return result, fmt.Errorf("enqueue matchmaking ticket: %w", err)
	}
	return result, nil
}
