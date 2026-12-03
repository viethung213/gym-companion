package grpc

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestInviteRPCError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want codes.Code
	}{
		{"recipient changed", derror.ErrInviteRecipientChanged, codes.AlreadyExists},
		{"invite gone", derror.ErrInviteNotFound, codes.NotFound},
		{"inconsistent result", fmt.Errorf("%w: x", derror.ErrInviteInconsistent), codes.Internal},
		{"redis down", errors.New("redis: connection refused"), codes.Unavailable},
		{"cancelled", context.Canceled, codes.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := status.Code(inviteRPCError(context.Background(), tt.err)); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}
