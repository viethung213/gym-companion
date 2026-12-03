package oauth

import (
	"context"
	"errors"
	"io"
	"net/http"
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
