package middleware

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
)

func TestPipeline_WebSocketQueryTokenAuth(t *testing.T) {
	t.Parallel()

	const secret = "test-internal-secret-for-ws-auth-123456"
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	hf := NewHostFilter()
	hf.SetAllowedHosts([]string{"localhost", "127.0.0.1"})

	p := NewPipeline(PipelineOptions{
		HostFilter:     hf,
		KeyProvider:    &staticKeyProvider{pubKey: &privKey.PublicKey},
		InternalSecret: secret,
		TokenTTL:       time.Minute,
	})

	var gotUserID, gotRole, gotInternalToken, gotRawQuery string
	handler := p.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserID = r.Header.Get("X-User-Id")
		gotRole = r.Header.Get("X-User-Role")
		gotInternalToken = r.Header.Get(HeaderInternalToken)
		gotRawQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))

	accessTok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":  DefaultJWTIssuer,
		"aud":  DefaultJWTAudience,
		"sub":  "user-ws-1",
		"role": "Member",
		"exp":  time.Now().Add(5 * time.Minute).Unix(),
	})
	accessTok.Header["kid"] = "kid-ws-1"
	accessTokenStr, err := accessTok.SignedString(privKey)
	require.NoError(t, err)

	internalTok, err := internaltoken.Generate("attacker-1", "Admin", "wt-stream", 5*time.Minute, secret)
	require.NoError(t, err)

	t.Run("valid access JWT on whitelisted WS upgrade succeeds and strips query token", func(t *testing.T) {
		gotUserID, gotRole, gotInternalToken, gotRawQuery = "", "", "", ""
		req := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/execution/solo-stream?token="+accessTokenStr+"&session=abc", nil)
		req.Header.Set("Connection", "keep-alive, Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "user-ws-1", gotUserID)
		assert.Equal(t, "Member", gotRole)
		assert.NotEmpty(t, gotInternalToken)
		assert.Equal(t, "session=abc", gotRawQuery)
	})

	t.Run("internal token in query param is rejected even on WS upgrade", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/execution/solo-stream?token="+internalTok, nil)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("non-WS route with Upgrade websocket header cannot use query token", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://localhost/contracts.core.workout.v1.service.WorkoutService/CreateWorkoutPlan?token="+accessTokenStr, nil)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("WS path missing Sec-WebSocket-Key or Connection Upgrade is rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/execution/solo-stream?token="+accessTokenStr, nil)
		req.Header.Set("Upgrade", "websocket")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("missing token on WS upgrade returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/execution/solo-stream", nil)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}
