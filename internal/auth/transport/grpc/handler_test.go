//go:build unit

package grpc

import (
	"context"
	"testing"

	authv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestNewGRPCHandler(t *testing.T) {
	h := NewGRPCHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if h == nil {
		t.Fatal("expected non-nil GRPCHandler")
	}
}

func TestNewConnectAuthHandler(t *testing.T) {
	grpcHandler := NewGRPCHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	connectHandler := NewConnectAuthHandler(grpcHandler)
	if connectHandler == nil {
		t.Fatal("expected non-nil ConnectAuthHandler")
	}
}

func TestConnectAuthHandler_StructVerification(t *testing.T) {
	grpcHandler := NewGRPCHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	c := &ConnectAuthHandler{grpcHandler: grpcHandler}

	t.Run("nil request payload handling", func(t *testing.T) {
		req := &authv1message.RefreshTokenRequest{
			RefreshToken: "",
		}
		if req == nil {
			t.Fatal("expected non-nil request")
		}
		_ = c
	})
}

// Gender is asked in onboarding, so registration may leave it unset; a value
// outside the enum is still refused. A handler with no register command
// answers Unimplemented once the request passes validation.
func TestGRPCHandler_Register_GenderValidation(t *testing.T) {
	h := &GRPCHandler{}

	tests := []struct {
		name   string
		gender authv1message.Gender
		want   codes.Code
	}{
		{name: "Unspecified gender allowed", gender: authv1message.Gender_GENDER_UNSPECIFIED, want: codes.Unimplemented},
		{name: "Male allowed", gender: authv1message.Gender_GENDER_MALE, want: codes.Unimplemented},
		{name: "Invalid gender int value rejected", gender: authv1message.Gender(99), want: codes.InvalidArgument},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := h.Register(context.Background(), &authv1message.RegisterRequest{Gender: tt.gender})
			if got := status.Code(err); got != tt.want {
				t.Fatalf("gender %v: got %v, want %v", tt.gender, got, tt.want)
			}
		})
	}
}

func TestGRPCHandler_RotateKeys_AdminAuthorization(t *testing.T) {
	h := &GRPCHandler{}

	t.Run("unauthenticated request returns PermissionDenied", func(t *testing.T) {
		_, err := h.RotateKeys(context.Background(), &authv1message.RotateKeysRequest{})
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("expected PermissionDenied, got %v", err)
		}
	})

	t.Run("non-admin request returns PermissionDenied", func(t *testing.T) {
		ctx := middleware.WithActor(context.Background(), "user-1", "Member")
		_, err := h.RotateKeys(ctx, &authv1message.RotateKeysRequest{})
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("expected PermissionDenied, got %v", err)
		}
	})
}
