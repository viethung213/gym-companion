package grpc

import (
	"errors"
	"fmt"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

func TestSocialErrorPreservesOutcomeCodes(t *testing.T) {
	tests := []struct {
		name string
		give error
		want connect.Code
	}{
		{name: "permission", give: fmt.Errorf("delete: %w", derror.ErrUnauthorized), want: connect.CodePermissionDenied},
		{name: "missing post", give: derror.ErrPostNotFound, want: connect.CodeNotFound},
		{name: "missing comment", give: derror.ErrCommentNotFound, want: connect.CodeNotFound},
		{name: "self follow", give: derror.ErrSelfFollow, want: connect.CodeInvalidArgument},
		{name: "empty", give: derror.ErrEmptyContent, want: connect.CodeInvalidArgument},
		{name: "invalid id", give: derror.ErrInvalidUserID, want: connect.CodeInvalidArgument},
		{name: "unknown persistence outcome", give: errors.New("commit connection lost"), want: connect.CodeInternal},
		{name: "existing status", give: connect.NewError(connect.CodeUnavailable, "retry later"), want: connect.CodeUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := socialError(tt.give)
			if got := connect.CodeOf(err); got != tt.want {
				t.Fatalf("got code %v, want %v", got, tt.want)
			}
			if !errors.Is(err, tt.give) {
				t.Fatalf("got error %v without original cause %v", err, tt.give)
			}
		})
	}
}
