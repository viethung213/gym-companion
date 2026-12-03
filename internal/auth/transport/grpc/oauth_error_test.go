//go:build unit

package grpc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestOAuthLoginError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code codes.Code
		msg  string
	}{
		{"locked", derror.ErrUserLocked, codes.PermissionDenied, "tài khoản của bạn đã bị khóa, vui lòng liên hệ quản trị viên"},
		{"suspended", derror.ErrUserSuspended, codes.PermissionDenied, "tài khoản của bạn đã bị tạm đình chỉ, vui lòng liên hệ quản trị viên"},
		{"rejected", derror.ErrOAuthRejected, codes.Unauthenticated, "sign-in failed; start a new sign-in"},
		{"unauthorized", derror.ErrUnauthorized, codes.Unauthenticated, "sign-in failed; start a new sign-in"},
		{"unverified email", derror.ErrOAuthEmailUnverified, codes.FailedPrecondition, "verify your email with the provider first"},
		{"provider unavailable", derror.ErrOAuthProviderUnavailable, codes.Unavailable, "sign-in provider is unavailable; try again shortly"},
		{"unsupported provider", derror.ErrOAuthProviderUnsupported, codes.InvalidArgument, "unsupported sign-in provider"},
		{"server fault", errors.New("key store down"), codes.Internal, "sign-in is temporarily unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := status.Convert(oauthLoginError(context.Background(), fmt.Errorf("login: %w", tt.err)))
			if got.Code() != tt.code || got.Message() != tt.msg {
				t.Fatalf("got %s %q, want %s %q", got.Code(), got.Message(), tt.code, tt.msg)
			}
		})
	}
}

func TestOAuthLoginErrorLogsRejectionsAsWarnings(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	_ = oauthLoginError(context.Background(), fmt.Errorf("%w: oauth exchange failed: status 400", derror.ErrOAuthRejected))

	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "status 400") {
		t.Fatalf("got log %q, want a warning with the cause", logs.String())
	}
}
