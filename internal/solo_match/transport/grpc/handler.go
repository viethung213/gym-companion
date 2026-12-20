package grpc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	solomatchv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/message"
	solomatchv1service "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/service"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/application/dto"
	"github.com/viethung213/gym-companion/internal/solo_match/application/query"
	"github.com/viethung213/gym-companion/internal/solo_match/application/service"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/repository"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Handler struct {
	solomatchv1service.UnimplementedSoloMatchServiceServer
	joinQueueHandler      *command.JoinMatchmakingQueueHandler
	cancelQueueHandler    *command.CancelMatchmakingHandler
	leaveMatchHandler     *command.LeaveMatchHandler
	getMatchHandler       *query.GetSoloMatchByIDHandler
	getHistoryHandler     *query.GetUserMatchHistoryHandler
	snapshotRepo          repository.UserSnapshotRepository
	getActiveMatchHandler *query.GetActiveMatchHandler
	invites               *service.InviteService
}

var _ solomatchv1service.SoloMatchServiceServer = (*Handler)(nil)

func NewHandler(
	joinQueueHandler *command.JoinMatchmakingQueueHandler,
	cancelQueueHandler *command.CancelMatchmakingHandler,
	leaveMatchHandler *command.LeaveMatchHandler,
	getMatchHandler *query.GetSoloMatchByIDHandler,
	getHistoryHandler *query.GetUserMatchHistoryHandler,
	snapshotRepo repository.UserSnapshotRepository,
	getActiveMatchHandler *query.GetActiveMatchHandler,
	invites *service.InviteService,
) *Handler {
	return &Handler{
		joinQueueHandler:      joinQueueHandler,
		cancelQueueHandler:    cancelQueueHandler,
		leaveMatchHandler:     leaveMatchHandler,
		getMatchHandler:       getMatchHandler,
		getHistoryHandler:     getHistoryHandler,
		snapshotRepo:          snapshotRepo,
		getActiveMatchHandler: getActiveMatchHandler,
		invites:               invites,
	}
}

func (h *Handler) JoinQueue(
	req *solomatchv1message.JoinQueueRequest,
	stream grpc.ServerStreamingServer[solomatchv1message.JoinQueueResponse],
) error {
	return h.handleJoinQueue(stream.Context(), req, stream.Send)
}

func (h *Handler) handleJoinQueue(
	ctx context.Context,
	_ *solomatchv1message.JoinQueueRequest,
	send func(*solomatchv1message.JoinQueueResponse) error,
) error {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return status.Error(codes.Unauthenticated, "user authentication required")
	}
	userID := actor.UserID

	result, err := h.joinQueueHandler.Handle(ctx, command.JoinMatchmakingQueueCommand{
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, derror.ErrInviteOpen) {
			return status.Error(codes.AlreadyExists, err.Error())
		}
		if errors.Is(err, derror.ErrActiveMatchAlreadyExists) || errors.Is(err, derror.ErrUserAlreadyInQueue) {
			return status.Error(codes.FailedPrecondition, err.Error())
		}
		return status.Errorf(codes.Internal, "join matchmaking queue: %v", err)
	}

	defer h.releaseTicket(ctx, result.TicketID, userID)

	// Gửi sự kiện ban đầu
	err = send(&solomatchv1message.JoinQueueResponse{
		Type:           solomatchv1message.MatchStreamEventType_MATCH_STREAM_EVENT_TYPE_QUEUED,
		Message:        "Searching for an opponent...",
		ElapsedSeconds: 0,
	})
	if err != nil {
		return err
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	var elapsedSeconds int32

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()

		case event, ok := <-result.EventChan:
			if !ok {
				_ = send(&solomatchv1message.JoinQueueResponse{
					Type:           solomatchv1message.MatchStreamEventType_MATCH_STREAM_EVENT_TYPE_CANCELLED,
					Message:        "Matchmaking connection interrupted, please retry",
					ElapsedSeconds: elapsedSeconds,
				})
				return status.Error(codes.Unavailable, "matchmaking connection interrupted, please retry")
			}
			if event != nil && event.Err != nil {
				_ = send(&solomatchv1message.JoinQueueResponse{
					Type:           solomatchv1message.MatchStreamEventType_MATCH_STREAM_EVENT_TYPE_CANCELLED,
					Message:        event.Err.Error(),
					ElapsedSeconds: elapsedSeconds,
				})
				return status.Errorf(codes.Internal, "%v", event.Err)
			}
			if event != nil && event.Match != nil {
				// Lấy snapshot thông tin đối thủ để hiển thị
				userIDs := make([]string, 0, len(event.Match.Participants()))
				for _, p := range event.Match.Participants() {
					userIDs = append(userIDs, p.UserID())
				}
				snapshots, sErr := h.snapshotRepo.FindByUserIDs(ctx, userIDs)
				if sErr != nil {
					slog.WarnContext(ctx, "Failed to find snapshots for users", slog.Any("user_ids", userIDs), slog.Any("error", sErr))
				}
				if snapshots == nil {
					snapshots = make(map[string]*entity.UserSnapshot)
				}

				matchDTO := dto.ToSoloMatchDTO(event.Match, snapshots)
				matchView := ToSoloMatchView(&matchDTO)

				return send(&solomatchv1message.JoinQueueResponse{
					Type:           solomatchv1message.MatchStreamEventType_MATCH_STREAM_EVENT_TYPE_MATCHED,
					Message:        "Opponent found!",
					ElapsedSeconds: elapsedSeconds,
					Match:          matchView,
				})
			}

		case <-ticker.C:
			elapsedSeconds++
			err = send(&solomatchv1message.JoinQueueResponse{
				Type:           solomatchv1message.MatchStreamEventType_MATCH_STREAM_EVENT_TYPE_QUEUED,
				Message:        "Searching for an opponent...",
				ElapsedSeconds: elapsedSeconds,
			})
			if err != nil {
				return err
			}
		}
	}
}

// releaseTicket takes the ticket out of the queue once its stream ends, even if the client is gone.
func (h *Handler) releaseTicket(ctx context.Context, ticketID, userID string) {
	ctx = context.WithoutCancel(ctx)
	err := h.cancelQueueHandler.Handle(ctx, command.CancelMatchmakingCommand{TicketID: ticketID, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "Failed to release matchmaking ticket", slog.String("ticket_id", ticketID), slog.Any("error", err))
	}
}

func (h *Handler) CancelQueue(
	ctx context.Context,
	req *solomatchv1message.CancelQueueRequest,
) (*solomatchv1message.CancelQueueResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user authentication required")
	}
	userID := actor.UserID

	err = h.cancelQueueHandler.Handle(ctx, command.CancelMatchmakingCommand{
		TicketID: req.TicketId,
		UserID:   userID,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "cancel matchmaking queue: %v", err)
	}

	return &solomatchv1message.CancelQueueResponse{Success: true}, nil
}

// LeaveMatch cancels a matched duel the caller no longer wants, as long as it has not started.
func (h *Handler) LeaveMatch(
	ctx context.Context,
	req *solomatchv1message.LeaveMatchRequest,
) (*solomatchv1message.LeaveMatchResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user authentication required")
	}
	if req.GetMatchId() == "" {
		return nil, status.Error(codes.InvalidArgument, derror.ErrEmptyMatchID.Error())
	}

	cmd := command.LeaveMatchCommand{MatchID: req.GetMatchId(), UserID: actor.UserID}
	if err := h.leaveMatchHandler.Handle(ctx, cmd); err != nil {
		return nil, leaveMatchRPCError(ctx, req.GetMatchId(), err)
	}
	return &solomatchv1message.LeaveMatchResponse{}, nil
}

// leaveMatchRPCError hides whether a match exists from non-participants and logs only real failures.
func leaveMatchRPCError(ctx context.Context, matchID string, err error) error {
	switch {
	case errors.Is(err, derror.ErrSoloMatchNotFound), errors.Is(err, derror.ErrParticipantNotFound):
		return status.Error(codes.NotFound, derror.ErrSoloMatchNotFound.Error())
	case errors.Is(err, derror.ErrMatchNotPendingReady):
		return status.Error(codes.FailedPrecondition, "match has already started or ended")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "leave match request cancelled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "leave match request timed out")
	default:
		slog.ErrorContext(ctx, "Leave match failed", slog.String("match_id", matchID), slog.Any("error", err))
		return status.Error(codes.Internal, "leave match failed")
	}
}

func (h *Handler) GetActiveMatch(
	ctx context.Context,
	_ *solomatchv1message.GetActiveMatchRequest,
) (*solomatchv1message.GetActiveMatchResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user authentication required")
	}
	userID := actor.UserID

	if h.getActiveMatchHandler == nil {
		return nil, status.Error(codes.Unimplemented, "get active match handler not configured")
	}

	matchDTO, err := h.getActiveMatchHandler.Handle(ctx, query.GetActiveMatchQuery{
		UserID: userID,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get active match: %v", err)
	}
	if matchDTO == nil {
		return &solomatchv1message.GetActiveMatchResponse{
			Match: nil,
		}, nil
	}

	return &solomatchv1message.GetActiveMatchResponse{
		Match: ToSoloMatchView(matchDTO),
	}, nil
}

func (h *Handler) GetMatch(
	ctx context.Context,
	req *solomatchv1message.GetMatchRequest,
) (*solomatchv1message.GetMatchResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user authentication required")
	}
	if req.GetMatchId() == "" {
		return nil, status.Error(codes.InvalidArgument, derror.ErrEmptyMatchID.Error())
	}

	matchDTO, err := h.getMatchHandler.Handle(ctx, query.GetSoloMatchByIDQuery{
		MatchID: req.GetMatchId(),
		UserID:  actor.UserID,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get match by id: %v", err)
	}
	if matchDTO == nil {
		return nil, status.Error(codes.NotFound, "match not found")
	}

	return &solomatchv1message.GetMatchResponse{
		Match: ToSoloMatchView(matchDTO),
	}, nil
}

func (h *Handler) GetMatchHistory(
	ctx context.Context,
	req *solomatchv1message.GetMatchHistoryRequest,
) (*solomatchv1message.GetMatchHistoryResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user authentication required")
	}
	userID := actor.UserID

	historyDTOs, err := h.getHistoryHandler.Handle(ctx, query.GetUserMatchHistoryQuery{
		UserID:   userID,
		PageSize: int(req.PageSize),
		Offset:   0,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get match history: %v", err)
	}

	views := make([]*solomatchv1message.SoloMatchView, 0, len(historyDTOs))
	for i := range historyDTOs {
		views = append(views, ToSoloMatchView(&historyDTOs[i]))
	}

	return &solomatchv1message.GetMatchHistoryResponse{
		Matches: views,
	}, nil
}
