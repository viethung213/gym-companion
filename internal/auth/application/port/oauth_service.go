package port

import (
	"context"
	"errors"
)

// ErrOAuthCodeRejected marks a provider answer that refuses the authorization code or client.
var ErrOAuthCodeRejected = errors.New("oauth provider rejected the authorization code")

// OAuthUserProfile represents user profile information retrieved from Google/Facebook.
type OAuthUserProfile struct {
	ID            string
	Email         string
	FullName      string
	AvatarURL     string
	EmailVerified bool
}

// OAuthService defines the application port for communicating with Google and Facebook OAuth APIs.
type OAuthService interface {
	GetOAuthLoginURL(ctx context.Context, provider string, state string, redirectURI string) (string, error)
	ExchangeCodeForProfile(ctx context.Context, provider string, code string, redirectURI string) (*OAuthUserProfile, error)
	GenerateState(ctx context.Context) (string, error)
	ValidateState(ctx context.Context, state string) error
}

type MobileOAuthService interface {
	GetMobileLoginURL(ctx context.Context, provider, challenge, returnURI string) (string, string, error)
	ValidateMobileState(ctx context.Context, provider, state, verifier string) (string, error)
	ExchangeMobileCodeForProfile(ctx context.Context, provider, code, redirectURI, verifier string) (*OAuthUserProfile, error)
}
