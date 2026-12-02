package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
)

func TestPipeline_WebSocketQueryTokenAuth(t *testing.T) {
	t.Parallel()

	const secret = "test-internal-secret-for-ws-auth-123456"
	hf := NewHostFilter()
	hf.SetAllowedHosts([]string{"localhost", "127.0.0.1"})

	p := NewPipeline(PipelineOptions{
		HostFilter:     hf,
		InternalSecret: secret,
		TokenTTL:       time.Minute,
	})

	var gotUserID, gotInternalToken string
	handler := p.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserID = r.Header.Get("X-User-Id")
		gotInternalToken = r.Header.Get(HeaderInternalToken)
		w.WriteHeader(http.StatusOK)
	}))

	streamTok, err := internaltoken.Generate("user-ws-1", "User", "wt-stream", 5*time.Minute, secret)
	require.NoError(t, err)

	// 1. Valid stream token in query param succeeds on WebSocket upgrade
	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/execution/solo-stream?token="+streamTok, nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "user-ws-1", gotUserID)
	assert.NotEmpty(t, gotInternalToken)

	// 2. Missing token on WebSocket upgrade returns 401
	reqNoTok := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/execution/solo-stream", nil)
	reqNoTok.Header.Set("Connection", "Upgrade")
	reqNoTok.Header.Set("Upgrade", "websocket")
	recNoTok := httptest.NewRecorder()
	handler.ServeHTTP(recNoTok, reqNoTok)

	assert.Equal(t, http.StatusUnauthorized, recNoTok.Code)
}
