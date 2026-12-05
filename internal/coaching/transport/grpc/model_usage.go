package grpc

import (
	"context"
	"errors"
	"log/slog"

	"github.com/viethung213/gym-companion/internal/coaching/application/query"
	pbmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s *Server) WithModelUsage(handler *query.ModelUsageHandler) *Server {
	s.modelUsage = handler
	return s
}

func (s *Server) AdminGetCoachingModelUsage(
	ctx context.Context, req *pbmsg.AdminGetCoachingModelUsageRequest,
) (*pbmsg.AdminGetCoachingModelUsageResponse, error) {
	if _, err := middleware.RequireAdmin(ctx); err != nil {
		if errors.Is(err, middleware.ErrForbidden) {
			return nil, status.Error(codes.PermissionDenied, "admin role required")
		}
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if s.modelUsage == nil {
		return nil, status.Error(codes.Unavailable, "coaching model usage is unavailable")
	}
	rows, err := s.modelUsage.Handle(ctx, int(req.GetRangeDays()))
	if err != nil {
		switch {
		case errors.Is(err, query.ErrModelUsageRange):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case errors.Is(err, context.Canceled):
			return nil, status.FromContextError(context.Canceled).Err()
		case errors.Is(err, context.DeadlineExceeded):
			return nil, status.FromContextError(context.DeadlineExceeded).Err()
		default:
			slog.ErrorContext(ctx, "read coaching model usage", "error", err)
			return nil, status.Error(codes.Internal, "could not read coaching model usage")
		}
	}
	result := &pbmsg.AdminGetCoachingModelUsageResponse{
		Rows: make([]*pbmsg.CoachingModelUsageRow, 0, len(rows)),
	}
	for _, row := range rows {
		result.Rows = append(result.Rows, &pbmsg.CoachingModelUsageRow{
			Day: row.Day, Model: row.Model, Feature: row.Feature, Calls: row.Calls,
			CallsWithUsage: row.CallsWithUsage, InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
		})
	}
	return result, nil
}

func (c *ConnectCoachingHandler) AdminGetCoachingModelUsage(
	ctx context.Context, req *pbmsg.AdminGetCoachingModelUsageRequest,
) (*pbmsg.AdminGetCoachingModelUsageResponse, error) {
	result, err := c.server.AdminGetCoachingModelUsage(ctx, req)
	return result, middleware.ToConnectError(err)
}
