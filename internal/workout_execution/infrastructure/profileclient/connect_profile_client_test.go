package profileclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	profilemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/service/profilev1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/profileclient"
)

const secret = "profile-client-test-secret"

type profileHandler struct {
	profilev1serviceconnect.UnimplementedProfileServiceHandler
	timezone string
	err      error
	callers  []middleware.Actor
}

func (h *profileHandler) GetProfile(
	ctx context.Context, req *profilemsg.GetProfileRequest,
) (*profilemsg.GetProfileResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err.Error())
	}
	if req.GetUserId() != "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the client must read its own profile")
	}
	h.callers = append(h.callers, actor)
	if h.err != nil {
		return nil, h.err
	}
	return &profilemsg.GetProfileResponse{UserId: actor.UserID, Timezone: h.timezone}, nil
}

func newClient(t *testing.T, h *profileHandler) *profileclient.ConnectProfileClient {
	t.Helper()
	server := connect.NewServer(middleware.NewConnectInternalAuthInterceptor(secret))
	profilev1serviceconnect.RegisterProfileServiceHandler(server, h)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	return profileclient.NewConnectProfileClient(httpServer.URL, secret, httpServer.Client())
}

func TestConnectProfileClient_UserTimeZone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		timezone string
		err      error
		want     string
	}{
		{name: "stored zone", timezone: "America/New_York", want: "America/New_York"},
		{name: "no zone stored", timezone: "", want: "UTC"},
		{name: "unknown zone", timezone: "Mars/Olympus_Mons", want: "UTC"},
		{name: "no profile yet", err: connect.NewError(connect.CodeNotFound, "user profile not found"), want: "UTC"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handler := &profileHandler{timezone: tt.timezone, err: tt.err}
			zone, err := newClient(t, handler).UserTimeZone(t.Context(), "u1")
			if err != nil {
				t.Fatal(err)
			}
			if zone.String() != tt.want {
				t.Fatalf("zone = %s, want %s", zone, tt.want)
			}
			if len(handler.callers) != 1 || handler.callers[0].UserID != "u1" || handler.callers[0].IsAdmin() {
				t.Fatalf("callers = %+v, want one non-admin call as u1", handler.callers)
			}
		})
	}
}

func TestConnectProfileClient_ProfileUnavailable(t *testing.T) {
	t.Parallel()
	handler := &profileHandler{err: connect.NewError(connect.CodeUnavailable, "profile down")}
	if _, err := newClient(t, handler).UserTimeZone(t.Context(), "u1"); err == nil {
		t.Fatal("got nil, want an error so the caller does not guess the zone")
	}
}

func TestConnectProfileClient_MissingSecret(t *testing.T) {
	t.Parallel()
	client := profileclient.NewConnectProfileClient("http://127.0.0.1:1", "", &http.Client{Timeout: time.Second})
	if _, err := client.UserTimeZone(t.Context(), "u1"); err == nil {
		t.Fatal("got nil, want a signing failure")
	}
}
