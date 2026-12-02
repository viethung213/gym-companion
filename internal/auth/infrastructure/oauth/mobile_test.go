package oauth

import (
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
)

func TestMobileOAuthStateBindsVerifierProviderAndCallback(t *testing.T) {
	ctx := t.Context()
	const redirect = "https://fitai.example/auth/callback/google"
	const returnURI = "fitai://oauth-return"
	provider := NewOAuthProvider(ProviderConfig{
		ClientID: "test", ClientSecret: "test", RedirectURI: redirect,
	}, ProviderConfig{}, "local-test-state-secret")
	verifier := strings.Repeat("a", 43)
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	login, state, err := provider.GetMobileLoginURL(ctx, "google", challenge, returnURI)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(login)
	if err != nil || u.Query().Get("code_challenge") != challenge ||
		u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("state") != state {
		t.Fatalf("unexpected authorization URL: %q, %v", login, err)
	}
	if callback, err := provider.ValidateMobileState(ctx, "google", state, verifier); err != nil || callback != redirect {
		t.Fatalf("callback = %q, %v", callback, err)
	}
	if _, err := provider.ValidateMobileState(ctx, "google", state, strings.Repeat("b", 43)); err == nil {
		t.Fatal("accepted the wrong verifier")
	}
	if _, err := provider.ValidateMobileState(ctx, "facebook", state, verifier); err == nil {
		t.Fatal("accepted the wrong provider")
	}
	if err := provider.ValidateState(ctx, state); err == nil {
		t.Fatal("accepted mobile state in the ordinary web flow")
	}
	if _, _, err := provider.GetMobileLoginURL(ctx, "google", challenge, "http://example.invalid"); err == nil {
		t.Fatal("accepted an unregistered application callback")
	}
}
