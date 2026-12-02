package proxy

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/gateway/gwerror"
	"golang.org/x/net/http2"
)

// Engine manages reverse proxies with HTTP/2 (h2c) cleartext multiplexing for RPC traffic
// and HTTP/1.1 fallback for WebSocket upgrade handshakes.
type Engine struct {
	h2cTransport   *http2.Transport
	http1Transport *http.Transport
}

// NewEngine initializes an upstream transport engine supporting h2c RPC and HTTP/1.1 WebSockets.
func NewEngine() *Engine {
	return &Engine{
		h2cTransport: &http2.Transport{
			AllowHTTP: true,
			DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, network, addr)
			},
			ReadIdleTimeout: 30 * time.Second,
			PingTimeout:     5 * time.Second,
		},
		http1Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2: false,
			IdleConnTimeout:   90 * time.Second,
		},
	}
}

type protocolSwitchTransport struct {
	h2c   http.RoundTripper
	http1 http.RoundTripper
}

func (t *protocolSwitchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.EqualFold(req.Header.Get("Upgrade"), "websocket") {
		return t.http1.RoundTrip(req)
	}
	return t.h2c.RoundTrip(req)
}

// Hooks defines optional lifecycle callbacks invoked before response headers are written to client.
type Hooks struct {
	OnResponse func(statusCode int)
	OnError    func(err error)
}

// CreateProxy creates an httputil.ReverseProxy with h2c transport, HTTP/1.1 WebSocket upgrade support, and optional lifecycle hooks.
func (pe *Engine) CreateProxy(target *url.URL, hooks ...Hooks) *httputil.ReverseProxy {
	p := httputil.NewSingleHostReverseProxy(target)
	p.Transport = &protocolSwitchTransport{
		h2c:   pe.h2cTransport,
		http1: pe.http1Transport,
	}
	p.FlushInterval = -1 // Flush immediately for real-time ConnectRPC & AI streaming

	originalDirector := p.Director
	p.Director = func(req *http.Request) {
		origHost := req.Host
		originalDirector(req)
		if req.Header.Get("X-Forwarded-Host") == "" && origHost != "" {
			req.Header.Set("X-Forwarded-Host", origHost)
		}
		req.Host = target.Host
	}

	var hook Hooks
	if len(hooks) > 0 {
		hook = hooks[0]
	}

	if hook.OnResponse != nil {
		p.ModifyResponse = func(resp *http.Response) error {
			hook.OnResponse(resp.StatusCode)
			return nil
		}
	}

	p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		reqID := r.Header.Get("X-Request-ID")
		slog.ErrorContext(r.Context(), "Gateway proxy error",
			"req_id", reqID,
			"method", r.Method,
			"path", r.URL.Path,
			"target", target.String(),
			"error", err,
		)
		if hook.OnError != nil {
			hook.OnError(err)
		}
		gwerror.BadGateway(w, r, "Service temporarily unavailable. Please try again later.")
	}

	return p
}
