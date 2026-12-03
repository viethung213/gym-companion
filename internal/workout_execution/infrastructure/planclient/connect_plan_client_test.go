package planclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	coachingmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/service/coachingv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/planclient"
)

type planHandler struct {
	coachingv1serviceconnect.UnimplementedCoachingServiceHandler

	read func(context.Context, *coachingmsg.GetSessionPlanRequest) (*coachingmsg.GetSessionPlanResponse, error)
}

func (h *planHandler) GetSessionPlan(ctx context.Context, req *coachingmsg.GetSessionPlanRequest) (*coachingmsg.GetSessionPlanResponse, error) {
	return h.read(ctx, req)
}

func TestConnectPlanClient(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		user    string
		plan    string
		status  coachingmsg.SessionPlanStatus
		errCode connect.Code
		want    port.PlanStartStatus
		wantErr bool
	}{
		{name: "owned pending", user: "u1", plan: "p1", status: coachingmsg.SessionPlanStatus_SESSION_PLAN_STATUS_PENDING, want: port.PlanPending},
		{name: "owned aborted", user: "u1", plan: "p1", status: coachingmsg.SessionPlanStatus_SESSION_PLAN_STATUS_ABORTED, want: port.PlanAborted},
		{name: "foreign", user: "u2", plan: "p1", status: coachingmsg.SessionPlanStatus_SESSION_PLAN_STATUS_PENDING},
		{name: "wrong plan", user: "u1", plan: "p2", status: coachingmsg.SessionPlanStatus_SESSION_PLAN_STATUS_PENDING},
		{name: "completed", user: "u1", plan: "p1", status: coachingmsg.SessionPlanStatus_SESSION_PLAN_STATUS_COMPLETED},
		{name: "missing", errCode: connect.CodeNotFound},
		{name: "forbidden", errCode: connect.CodePermissionDenied},
		{name: "unavailable", errCode: connect.CodeUnavailable, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt := tt
			t.Parallel()
			const secret = "synthetic-plan-client-test-secret"
			h := &planHandler{read: func(ctx context.Context, req *coachingmsg.GetSessionPlanRequest) (*coachingmsg.GetSessionPlanResponse, error) {
				info, ok := connect.CallInfoForServerContext(ctx)
				if !ok || info == nil {
					return nil, connect.NewError(connect.CodeUnauthenticated, "request metadata missing")
				}
				claims, err := internaltoken.Validate(info.RequestHeader().Get(middleware.HeaderInternalToken), secret)
				if err != nil || claims.UserID != "u1" || claims.Role != "User" || req.GetSessionPlanId() != "p1" {
					t.Error("request did not carry the scoped internal user identity and plan")
					return nil, connect.NewError(connect.CodeUnauthenticated, "invalid scoped request")
				}
				if tt.errCode != 0 {
					return nil, connect.NewError(tt.errCode, "synthetic upstream failure")
				}
				return &coachingmsg.GetSessionPlanResponse{SessionPlan: &coachingmsg.SessionPlan{UserId: tt.user, SessionPlanId: tt.plan, Status: tt.status}}, nil
			}}
			server := connect.NewServer()
			coachingv1serviceconnect.RegisterCoachingServiceHandler(server, h)
			mux := http.NewServeMux()
			connecthttp.Mount(mux, server)
			httpServer := httptest.NewServer(mux)
			t.Cleanup(httpServer.Close)
			client := planclient.NewConnectPlanClient(httpServer.URL, secret, httpServer.Client())
			got, err := client.GetPlanStartStatus(t.Context(), "u1", "p1")
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Fatalf("got %v, %v; want %v, error=%v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestConnectPlanClient_MissingSecret(t *testing.T) {
	t.Parallel()
	client := planclient.NewConnectPlanClient("http://127.0.0.1:1", "", nil)
	got, err := client.GetPlanStartStatus(t.Context(), "u1", "p1")
	if got != port.PlanCannotStart || err == nil {
		t.Fatalf("got %v, %v; want missing-secret failure", got, err)
	}
}
