package grpc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	pb "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/solo_match/application/dto"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (h *Handler) CreateInvite(ctx context.Context, req *pb.CreateInviteRequest) (*pb.CreateInviteResponse, error) {
	userID, err := inviteActor(ctx)
	if err != nil {
		return nil, err
	}
	invite, err := h.invites.Create(ctx, userID, req.GetInviteeUserId(), req.GetForce())
	if err != nil {
		return nil, inviteRPCError(ctx, err)
	}
	notificationStatus := pb.InviteNotificationStatus_INVITE_NOTIFICATION_STATUS_NOT_REQUESTED
	queued, err := h.invites.Notify(ctx, invite, req.GetInviteeUserId())
	if err != nil {
		slog.WarnContext(ctx, "Could not queue solo invite notification", "error", err)
		notificationStatus = pb.InviteNotificationStatus_INVITE_NOTIFICATION_STATUS_RETRYABLE_ERROR
	} else if queued {
		notificationStatus = pb.InviteNotificationStatus_INVITE_NOTIFICATION_STATUS_QUEUED
	}
	return &pb.CreateInviteResponse{
		Code: invite.Code, ExpiresAt: timestamppb.New(invite.ExpiresAt), ServerTime: timestamppb.Now(),
		NotificationStatus: notificationStatus,
	}, nil
}

func (h *Handler) GetInvite(ctx context.Context, req *pb.GetInviteRequest) (*pb.GetInviteResponse, error) {
	res := &pb.GetInviteResponse{Status: pb.InviteStatus_INVITE_STATUS_CLOSED, ServerTime: timestamppb.Now()}
	code, err := valueobject.ParseInviteCode(req.GetCode())
	if err != nil {
		return res, nil
	}
	invite, err := h.invites.Get(ctx, code.String())
	if err != nil {
		return nil, inviteRPCError(ctx, err)
	}
	if invite == nil {
		return res, nil
	}
	res.Status = pb.InviteStatus_INVITE_STATUS_OPEN
	res.InviterDisplayName = invite.DisplayName
	res.InviterAvatarUrl = invite.AvatarURL
	res.ExpiresAt = timestamppb.New(invite.ExpiresAt)
	return res, nil
}

func (h *Handler) AcceptInvite(ctx context.Context, req *pb.AcceptInviteRequest) (*pb.AcceptInviteResponse, error) {
	userID, err := inviteActor(ctx)
	if err != nil {
		return nil, err
	}
	code, err := valueobject.ParseInviteCode(req.GetCode())
	if err != nil {
		return nil, inviteRPCError(ctx, err)
	}
	match, err := h.invites.Accept(ctx, code.String(), userID)
	if err != nil {
		return nil, inviteRPCError(ctx, err)
	}
	return &pb.AcceptInviteResponse{Match: h.inviteMatchView(ctx, match)}, nil
}

func (h *Handler) CancelInvite(ctx context.Context, req *pb.CancelInviteRequest) (*pb.CancelInviteResponse, error) {
	userID, err := inviteActor(ctx)
	if err != nil {
		return nil, err
	}
	code, err := valueobject.ParseInviteCode(req.GetCode())
	if err != nil {
		return nil, inviteRPCError(ctx, err)
	}
	if err := h.invites.Cancel(ctx, code.String(), userID); err != nil {
		return nil, inviteRPCError(ctx, err)
	}
	return &pb.CancelInviteResponse{}, nil
}

func (h *Handler) WatchInvite(req *pb.WatchInviteRequest, stream grpc.ServerStreamingServer[pb.WatchInviteResponse]) error {
	return h.handleWatchInvite(stream.Context(), req, stream.Send)
}

func (h *Handler) handleWatchInvite(
	ctx context.Context, req *pb.WatchInviteRequest, send func(*pb.WatchInviteResponse) error,
) error {
	userID, err := inviteActor(ctx)
	if err != nil {
		return err
	}
	code, err := valueobject.ParseInviteCode(req.GetCode())
	if err != nil {
		return inviteRPCError(ctx, err)
	}
	updates, unsubscribe, err := h.invites.Subscribe(ctx, code.String(), userID)
	if err != nil {
		return inviteRPCError(ctx, err)
	}
	defer unsubscribe()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		result, match, err := h.invites.Observe(ctx, code.String(), userID)
		if err != nil {
			return inviteRPCError(ctx, err)
		}
		if match != nil {
			return send(&pb.WatchInviteResponse{
				Event: &pb.WatchInviteResponse_Matched{Matched: h.inviteMatchView(ctx, match)},
			})
		}
		now := time.Now()
		if result.Status != entity.InviteOpen || !now.Before(result.ExpiresAt) {
			return send(&pb.WatchInviteResponse{
				Event: &pb.WatchInviteResponse_Closed{Closed: inviteCloseReason(result.Status)},
			})
		}
		if err := send(&pb.WatchInviteResponse{
			Event: &pb.WatchInviteResponse_Waiting{Waiting: &pb.InviteWaiting{
				ExpiresAt: timestamppb.New(result.ExpiresAt), ServerTime: timestamppb.New(now),
			}},
		}); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case _, ok := <-updates:
			if !ok {
				updates = nil
			}
		case <-ticker.C:
		}
	}
}

func (h *Handler) inviteMatchView(ctx context.Context, match *aggregate.SoloMatch) *pb.SoloMatchView {
	participants := match.Participants()
	ids := make([]string, 0, len(participants))
	for _, participant := range participants {
		ids = append(ids, participant.UserID())
	}
	snapshots, err := h.snapshotRepo.FindByUserIDs(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "Could not load solo invite match profiles", "error", err)
	}
	view := dto.ToSoloMatchDTO(match, snapshots)
	return ToSoloMatchView(&view)
}

func inviteActor(ctx context.Context) (string, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return "", status.Error(codes.Unauthenticated, "user authentication required")
	}
	return actor.UserID, nil
}

func inviteRPCError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, derror.ErrInviteNotFound):
		return status.Error(codes.NotFound, derror.ErrInviteNotFound.Error())
	case errors.Is(err, derror.ErrInviteOpen), errors.Is(err, derror.ErrInviterBusy),
		errors.Is(err, derror.ErrActiveMatchAlreadyExists), errors.Is(err, derror.ErrUserAlreadyInQueue):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, derror.ErrInvalidInviteCode), errors.Is(err, derror.ErrInvalidInvitee),
		errors.Is(err, derror.ErrInviteSelf):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, derror.ErrInviteRecipientChanged):
		return status.Error(codes.AlreadyExists, derror.ErrInviteRecipientChanged.Error())
	case errors.Is(err, derror.ErrInviteRateLimited):
		return status.Error(codes.ResourceExhausted, err.Error())
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, derror.ErrUserBusy):
		return status.Error(codes.Unavailable, "solo invite is still processing")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "solo invite request cancelled")
	case errors.Is(err, derror.ErrInviteInconsistent):
		slog.ErrorContext(ctx, "Solo invite result is inconsistent", "error", err)
		return status.Error(codes.Internal, "solo invite request failed")
	default:
		slog.ErrorContext(ctx, "Solo invite request failed", "error", err)
		return status.Error(codes.Unavailable, "solo invite temporarily unavailable")
	}
}

func inviteCloseReason(outcome entity.InviteOutcome) pb.InviteCloseReason {
	switch outcome {
	case entity.InviteCancelled:
		return pb.InviteCloseReason_INVITE_CLOSE_REASON_CANCELLED
	case entity.InviteReplaced:
		return pb.InviteCloseReason_INVITE_CLOSE_REASON_REPLACED
	case entity.InviteOpen:
		return pb.InviteCloseReason_INVITE_CLOSE_REASON_EXPIRED
	default:
		return pb.InviteCloseReason_INVITE_CLOSE_REASON_ERROR
	}
}
