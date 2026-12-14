package oauth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/viethung213/gym-companion/internal/auth/application/port"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func providerAnswering(status int, transportErr error) *OAuthProvider {
	p := NewOAuthProvider(ProviderConfig{}, ProviderConfig{}, "secret")
	p.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		if transportErr != nil {
			return nil, transportErr
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"error":"x"}`))}, nil
	})}
	return p
}

func TestExchangeClassifiesProviderAnswers(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		transportErr error
		rejected     bool
	}{
		{name: "provider refuses the code", status: http.StatusBadRequest, rejected: true},
		{name: "provider refuses the client", status: http.StatusUnauthorized, rejected: true},
		{name: "provider is down", status: http.StatusServiceUnavailable},
		{name: "network fails", transportErr: errors.New("dial tcp: timeout")},
	}
	for _, tt := range tests {
		for _, provider := range []string{"google", "facebook"} {
			t.Run(provider+": "+tt.name, func(t *testing.T) {
				_, err := providerAnswering(tt.status, tt.transportErr).ExchangeCodeForProfile(context.Background(), provider, "code", "https://app/cb")
				if err == nil || errors.Is(err, port.ErrOAuthCodeRejected) != tt.rejected {
					t.Fatalf("got %v, want rejected=%v", err, tt.rejected)
				}
			})
		}
	}
}

func TestMobileExchangeRejectsMalformedCode(t *testing.T) {
	_, err := providerAnswering(http.StatusOK, nil).ExchangeMobileCodeForProfile(context.Background(), "google", "", "fitai://cb", "v")
	if !errors.Is(err, port.ErrOAuthCodeRejected) {
		t.Fatalf("got %v, want ErrOAuthCodeRejected", err)
	}
}

func TestExchangeFacebookUsesPostFormBodyAndHidesSecretFromErrors(t *testing.T) {
	const fbSecret = "fb-super-secret-value"

	t.Run("sends client_secret in POST form body without query string", func(t *testing.T) {
		var gotMethod, gotRawQuery, gotContentType string
		var gotForm url.Values

		p := NewOAuthProvider(
			ProviderConfig{},
			ProviderConfig{
				ClientID:     "fb-client-id",
				ClientSecret: fbSecret,
				RedirectURI:  "https://app/auth/callback/facebook",
			},
			"state-secret",
		)
		p.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/oauth/access_token") {
				gotMethod = r.Method
				gotRawQuery = r.URL.RawQuery
				gotContentType = r.Header.Get("Content-Type")
				bodyBytes, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("read body: %v", err)
				}
				gotForm, err = url.ParseQuery(string(bodyBytes))
				if err != nil {
					t.Fatalf("parse form body: %v", err)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"access_token":"fb-access-token"}`)),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"id":"fb-1","email":"u@example.com","name":"FB User"}`)),
			}, nil
		})}

		profile, err := p.ExchangeCodeForProfile(context.Background(), "facebook", "auth-code-123", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if profile.ID != "fb-1" {
			t.Fatalf("got profile ID %q, want %q", profile.ID, "fb-1")
		}
		if gotMethod != http.MethodPost {
			t.Fatalf("got method %q, want %q", gotMethod, http.MethodPost)
		}
		if gotRawQuery != "" {
			t.Fatalf("got query string %q, want empty", gotRawQuery)
		}
		if gotContentType != "application/x-www-form-urlencoded" {
			t.Fatalf("got Content-Type %q, want %q", gotContentType, "application/x-www-form-urlencoded")
		}
		if got := gotForm.Get("client_secret"); got != fbSecret {
			t.Fatalf("got form client_secret %q, want %q", got, fbSecret)
		}
		if got := gotForm.Get("client_id"); got != "fb-client-id" {
			t.Fatalf("got form client_id %q, want %q", got, "fb-client-id")
		}
		if got := gotForm.Get("code"); got != "auth-code-123" {
			t.Fatalf("got form code %q, want %q", got, "auth-code-123")
		}
		if got := gotForm.Get("redirect_uri"); got != "https://app/auth/callback/facebook" {
			t.Fatalf("got form redirect_uri %q, want %q", got, "https://app/auth/callback/facebook")
		}
	})

	t.Run("network error does not leak client_secret", func(t *testing.T) {
		p := NewOAuthProvider(
			ProviderConfig{},
			ProviderConfig{
				ClientID:     "fb-client-id",
				ClientSecret: fbSecret,
				RedirectURI:  "https://app/auth/callback/facebook",
			},
			"state-secret",
		)
		p.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp: i/o timeout")
		})}

		_, err := p.ExchangeCodeForProfile(context.Background(), "facebook", "auth-code-123", "")
		if err == nil {
			t.Fatal("expected error on network failure, got nil")
		}
		if strings.Contains(err.Error(), fbSecret) {
			t.Fatalf("error leaked client_secret: %v", err)
		}
	})
}
