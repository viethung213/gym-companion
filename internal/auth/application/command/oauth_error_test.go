//go:build unit

package command

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
)

type mobileOAuthStub struct {
	mockOAuthService
	stateErr    error
	exchangeErr error
}

func (m mobileOAuthStub) ExchangeCodeForProfile(ctx context.Context, provider, code, redirectURI string) (*port.OAuthUserProfile, error) {
	if m.exchangeErr != nil {
		return nil, m.exchangeErr
	}
	return m.mockOAuthService.ExchangeCodeForProfile(ctx, provider, code, redirectURI)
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
	t.Run("provider refusing the code is an oauth rejection", func(t *testing.T) {
		refused := mobileOAuthStub{exchangeErr: fmt.Errorf("status 400: %w", port.ErrOAuthCodeRejected)}
		_, _, _, webErr := oauthHandlerWith(refused, &mockKeyRepo{keys: activeKeys()}).Handle(ctx, OAuthLoginCommand{Provider: "google", Code: "code"})
		_, _, _, mobileErr := oauthHandlerWith(refused, &mockKeyRepo{keys: activeKeys()}).HandleMobile(ctx, "google", "code", "state", "verifier")
		if !errors.Is(webErr, derror.ErrOAuthRejected) || !errors.Is(mobileErr, derror.ErrOAuthRejected) {
			t.Fatalf("got %v / %v, want ErrOAuthRejected", webErr, mobileErr)
		}
	})
	t.Run("provider outage is not blamed on the user", func(t *testing.T) {
		down := mobileOAuthStub{exchangeErr: errors.New("dial tcp: timeout")}
		_, _, _, webErr := oauthHandlerWith(down, &mockKeyRepo{keys: activeKeys()}).Handle(ctx, OAuthLoginCommand{Provider: "google", Code: "code"})
		_, _, _, mobileErr := oauthHandlerWith(down, &mockKeyRepo{keys: activeKeys()}).HandleMobile(ctx, "google", "code", "state", "verifier")
		for _, err := range []error{webErr, mobileErr} {
			if !errors.Is(err, derror.ErrOAuthProviderUnavailable) || errors.Is(err, derror.ErrOAuthRejected) {
				t.Fatalf("got %v, want ErrOAuthProviderUnavailable", err)
			}
		}
	})
	t.Run("unsupported provider is a client error", func(t *testing.T) {
		_, _, _, webErr := oauthHandlerWith(mobileOAuthStub{}, &mockKeyRepo{}).Handle(ctx, OAuthLoginCommand{Provider: "github", Code: "code"})
		_, _, _, mobileErr := oauthHandlerWith(mobileOAuthStub{}, &mockKeyRepo{}).HandleMobile(ctx, "github", "code", "state", "verifier")
		if !errors.Is(webErr, derror.ErrOAuthProviderUnsupported) || !errors.Is(mobileErr, derror.ErrOAuthProviderUnsupported) {
			t.Fatalf("got %v / %v, want ErrOAuthProviderUnsupported", webErr, mobileErr)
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
