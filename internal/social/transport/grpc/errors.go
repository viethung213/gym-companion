package grpc

import (
	"errors"

	"connectrpc.com/connect/v2"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

func socialError(err error) error {
	var transportErr *connect.Error
	if errors.As(err, &transportErr) {
		return err
	}
	switch {
	case errors.Is(err, derror.ErrUnauthorized):
		return connect.NewError(connect.CodePermissionDenied, "not allowed on this social resource").WithCause(err)
	case errors.Is(err, derror.ErrPostNotFound), errors.Is(err, derror.ErrActivityNotFound), errors.Is(err, derror.ErrCommentNotFound):
		return connect.NewError(connect.CodeNotFound, "social resource not found").WithCause(err)
	case errors.Is(err, derror.ErrSelfFollow), errors.Is(err, derror.ErrEmptyContent),
		errors.Is(err, derror.ErrEmptySearchQuery), errors.Is(err, derror.ErrSearchQueryTooShort),
		errors.Is(err, derror.ErrInvalidUserID), errors.Is(err, derror.ErrInvalidTargetType),
		errors.Is(err, derror.ErrInvalidReactionType), errors.Is(err, derror.ErrInvalidSponsoredContent),
		errors.Is(err, derror.ErrInvalidImageType), errors.Is(err, derror.ErrInvalidSortBy),
		errors.Is(err, derror.ErrInvalidDateRange):
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	default:
		return connect.NewError(connect.CodeInternal, "social request failed").WithCause(err)
	}
}
