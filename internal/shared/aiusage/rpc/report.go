package rpc

import (
	"context"
	"errors"
	"log/slog"

	"github.com/viethung213/gym-companion/internal/shared/aiusage"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func ReadReport(ctx context.Context, report *aiusage.Report, days int) ([]aiusage.Row, error) {
	if _, err := middleware.RequireAdmin(ctx); err != nil {
		if errors.Is(err, middleware.ErrForbidden) {
			return nil, status.Error(codes.PermissionDenied, "admin role required")
		}
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if report == nil {
		return nil, status.Error(codes.Unavailable, "model usage is unavailable")
	}
	rows, err := report.Handle(ctx, days)
	switch {
	case err == nil:
		return rows, nil
	case errors.Is(err, aiusage.ErrRange):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, context.Canceled):
		return nil, status.FromContextError(context.Canceled).Err()
	case errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(context.DeadlineExceeded).Err()
	default:
		slog.ErrorContext(ctx, "read model usage", "error", err)
		return nil, status.Error(codes.Internal, "could not read model usage")
	}
}
