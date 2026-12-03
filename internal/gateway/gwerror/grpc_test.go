package gwerror

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestGRPCClientReceivesGatewayStatus(t *testing.T) {
	t.Parallel()
	const message = "Session expired: sign in + retry / thử lại %"
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Unauthenticated(w, r, message)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	conn, err := grpc.NewClient(strings.TrimPrefix(server.URL, "https://"),
		grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			RootCAs: roots, MinVersion: tls.VersionTLS12,
		})))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = conn.Invoke(ctx, "/test.Service/Unary", &emptypb.Empty{}, &emptypb.Empty{})
	got := status.Convert(err)
	if got.Code() != codes.Unauthenticated || got.Message() != message {
		t.Fatalf("got %v, want UNAUTHENTICATED with %q", got, message)
	}
}

func TestGRPCGatewayErrorMapping(t *testing.T) {
	t.Parallel()
	tests := []struct {
		give string
		want string
	}{
		{CodeBadRequest, "3"}, {CodeNotFound, "5"}, {CodeForbidden, "7"},
		{CodeRateLimited, "8"}, {CodeTLSRequired, "9"}, {CodeMethodNotAllowed, "12"},
		{CodeInternal, "13"}, {CodeBadGateway, "14"}, {CodeCircuitOpen, "14"},
		{CodeServiceUnavailable, "14"}, {CodeUnauthenticated, "16"},
	}
	for _, tt := range tests {
		t.Run(tt.give, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPost, "/test.Service/Unary", nil)
			req.Header.Set("Content-Type", "application/grpc+proto; charset=utf-8")
			recorder := httptest.NewRecorder()
			Write(recorder, req, http.StatusInternalServerError, tt.give, "message")
			response := recorder.Result()
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK || response.Trailer.Get("Grpc-Status") != tt.want {
				t.Fatalf("got HTTP %d, gRPC %q; want HTTP 200, gRPC %s",
					response.StatusCode, response.Trailer.Get("Grpc-Status"), tt.want)
			}
		})
	}
}

func TestGRPCWebKeepsExistingGatewayErrors(t *testing.T) {
	t.Parallel()
	for _, contentType := range []string{"application/json", "application/grpc-web+proto", "application/grpc-web-text"} {
		t.Run(contentType, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test.Service/Unary", nil)
			req.Header.Set("Content-Type", contentType)
			recorder := httptest.NewRecorder()
			Unauthenticated(recorder, req, "expired")
			if recorder.Code != http.StatusUnauthorized || recorder.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("got HTTP %d and %s, want existing JSON error", recorder.Code, recorder.Header().Get("Content-Type"))
			}
		})
	}
}
