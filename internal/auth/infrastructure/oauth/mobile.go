package oauth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/auth/application/port"
)

var _ port.MobileOAuthService = (*OAuthProvider)(nil)

var (
	mobileChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	mobileReturnURI = regexp.MustCompile(`^fitai(?:-(?:development|preview|e2e))?://oauth-return$`)
	mobileVerifier  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

type mobileClaims struct {
	Provider    string `json:"provider"`
	Challenge   string `json:"challenge"`
	ReturnURI   string `json:"returnUri"`
	RedirectURI string `json:"redirectUri"`
	ExpiresAt   int64  `json:"expiresAt"`
	Nonce       string `json:"nonce"`
}

func (p *OAuthProvider) GetMobileLoginURL(
	ctx context.Context, provider, challenge, returnURI string,
) (string, string, error) {
	if !mobileChallenge.MatchString(challenge) || !mobileReturnURI.MatchString(returnURI) {
		return "", "", errors.New("invalid mobile oauth request")
	}
	var config ProviderConfig
	switch provider {
	case "google":
		config = p.googleConfig
	case "facebook":
		config = p.facebookConfig
	default:
		return "", "", errors.New("unsupported oauth provider")
	}
	if config.ClientID == "" || config.ClientSecret == "" || p.stateSecret == "" {
		return "", "", errors.New("mobile oauth provider is not configured")
	}
	redirectURI := config.RedirectURI
	u, err := url.Parse(redirectURI)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Path != "/auth/callback/"+provider ||
		(u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "localhost")) {
		return "", "", errors.New("configure the web oauth callback before mobile login")
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", "", fmt.Errorf("generate mobile nonce: %w", err)
	}
	payload, err := json.Marshal(mobileClaims{
		Provider: provider, Challenge: challenge, ReturnURI: returnURI, RedirectURI: redirectURI,
		ExpiresAt: time.Now().Add(10 * time.Minute).Unix(), Nonce: hex.EncodeToString(nonce),
	})
	if err != nil {
		return "", "", fmt.Errorf("encode mobile state: %w", err)
	}
	value := "m1." + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(p.stateSecret))
	mac.Write([]byte(value))
	state := value + "." + hex.EncodeToString(mac.Sum(nil))
	loginURL, err := p.GetOAuthLoginURL(ctx, provider, state, redirectURI)
	if err != nil {
		return "", "", err
	}
	if provider == "google" {
		loginURL += "&code_challenge_method=S256&code_challenge=" + url.QueryEscape(challenge)
	}
	return loginURL, state, nil
}

func (p *OAuthProvider) ValidateMobileState(
	_ context.Context, provider, state, verifier string,
) (string, error) {
	if len(state) > 4096 || p.stateSecret == "" ||
		!mobileVerifier.MatchString(verifier) {
		return "", ErrInvalidStateFormat
	}
	parts := strings.Split(state, ".")
	if len(parts) != 3 || parts[0] != "m1" {
		return "", ErrInvalidStateFormat
	}
	mac := hmac.New(sha256.New, []byte(p.stateSecret))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	signature, err := hex.DecodeString(parts[2])
	if err != nil || !hmac.Equal(signature, mac.Sum(nil)) {
		return "", ErrInvalidStateSignature
	}
	encoded, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrInvalidStateFormat
	}
	var claims mobileClaims
	if err := json.Unmarshal(encoded, &claims); err != nil || claims.Provider != provider ||
		claims.Nonce == "" || claims.ExpiresAt <= time.Now().Unix() {
		return "", ErrStateExpired
	}
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	if !hmac.Equal([]byte(challenge), []byte(claims.Challenge)) {
		return "", ErrInvalidStateSignature
	}
	return claims.RedirectURI, nil
}

func (p *OAuthProvider) ExchangeMobileCodeForProfile(
	ctx context.Context, provider, code, redirectURI, verifier string,
) (*port.OAuthUserProfile, error) {
	if code == "" || len(code) > 4096 {
		return nil, fmt.Errorf("%w: invalid authorization code", port.ErrOAuthCodeRejected)
	}
	if provider == "google" {
		return p.exchangeGoogle(ctx, code, redirectURI, verifier)
	}
	if provider == "facebook" {
		return p.exchangeFacebook(ctx, code, redirectURI)
	}
	return nil, errors.New("unsupported oauth provider")
}
