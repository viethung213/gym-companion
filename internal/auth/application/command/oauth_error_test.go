//go:build unit

package command

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
)

type mobileOAuthStub struct {
	mockOAuthService
	stateErr error
}

func (mobileOAuthStub) GetMobileLoginURL(context.Context, string, string, string) (string, string, error) {
	return "", "", nil
}

func (m mobileOAuthStub) ValidateMobileState(context.Context, string, string, string) (string, error) {
	return "fitai://callback", m.stateErr
}

func (m mobileOAuthStub) ExchangeMobileCodeForProfile(ctx context.Context, provider, code, _, _ string) (*port.OAuthUserProfile, error) {
	return m.ExchangeCodeForProfile(ctx, provider, code, "")
}

type failingKeyRepo struct{ mockKeyRepo }

func (*failingKeyRepo) GetActiveKey(context.Context) (*port.JWKRecord, error) {
	return nil, errors.New("key store down")
}

func oauthHandlerWith(oauth port.OAuthService, keys port.KeyRepository) *OAuthLoginHandler {
	return NewOAuthLoginHandler(&mockUserRepo{}, keys, &mockSessionRepo{}, mockTokenService{}, oauth, &mockEventRecorder{}, &mockTxManager{})
}

func TestOAuthLoginErrorsAreClassified(t *testing.T) {
	ctx := context.Background()
	t.Run("rejected mobile proof is an oauth rejection", func(t *testing.T) {
		handler := oauthHandlerWith(mobileOAuthStub{stateErr: errors.New("state expired")}, &mockKeyRepo{})
		_, _, _, err := handler.HandleMobile(ctx, "google", "code", "state", "verifier")
		if !errors.Is(err, derror.ErrOAuthRejected) {
			t.Fatalf("got %v, want ErrOAuthRejected", err)
		}
	})
	t.Run("rejected web state is an oauth rejection", func(t *testing.T) {
		handler := oauthHandlerWith(mockOAuthService{}, &mockKeyRepo{})
		_, _, _, err := handler.Handle(ctx, OAuthLoginCommand{Provider: "google", Code: "code", State: "forged"})
		if !errors.Is(err, derror.ErrOAuthRejected) {
			t.Fatalf("got %v, want ErrOAuthRejected", err)
		}
	})
	t.Run("missing signing key is not blamed on the user", func(t *testing.T) {
		handler := oauthHandlerWith(mobileOAuthStub{}, &failingKeyRepo{})
		_, _, _, err := handler.HandleMobile(ctx, "google", "code", "state", "verifier")
		if err == nil || errors.Is(err, derror.ErrOAuthRejected) {
			t.Fatalf("got %v, want a server error", err)
		}
	})
	t.Run("unverified provider email has its own error without the address", func(t *testing.T) {
		handler := oauthHandlerWith(mockUnverifiedOAuthService{}, &mockKeyRepo{keys: activeKeys()})
		_, _, _, err := handler.Handle(ctx, OAuthLoginCommand{Provider: "google", Code: "code"})
		if !errors.Is(err, derror.ErrOAuthEmailUnverified) || strings.Contains(err.Error(), "existing@example.com") {
			t.Fatalf("got %v, want ErrOAuthEmailUnverified without the address", err)
		}
	})
}

func activeKeys() []*port.JWKRecord {
	return []*port.JWKRecord{{ID: "active-kid", Status: port.KeyStatusActive, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}}
}
