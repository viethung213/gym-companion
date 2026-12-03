package planclient

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	coachingmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/service/coachingv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/shared/telemetry"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
)

var _ port.DailyWorkoutPlanClient = (*ConnectPlanClient)(nil)

type ConnectPlanClient struct {
	client coachingv1serviceconnect.CoachingServiceClient
	secret string
}

func NewConnectPlanClient(gatewayURL, secret string, httpClient *http.Client) *ConnectPlanClient {
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 10 * time.Second,
			Transport: telemetry.WrapHTTPTransport(&http.Transport{
				ForceAttemptHTTP2: true,
				IdleConnTimeout:   30 * time.Second,
			}),
		}
	}
	transport := connecthttp.NewTransport(httpClient, gatewayURL)
	return &ConnectPlanClient{
		client: coachingv1serviceconnect.NewCoachingServiceClient(connect.NewClient(transport)),
		secret: secret,
	}
}

func (c *ConnectPlanClient) GetPlanStartStatus(
	ctx context.Context, userID, planID string,
) (port.PlanStartStatus, error) {
	if userID == "" || planID == "" {
		return port.PlanCannotStart, nil
	}
	token, err := internaltoken.Generate(userID, "User", "core-workout-start", time.Minute, c.secret)
	if err != nil {
		return port.PlanCannotStart, fmt.Errorf("sign workout plan request: %w", err)
	}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(middleware.HeaderInternalToken, token)
	response, err := c.client.GetSessionPlan(ctx, &coachingmsg.GetSessionPlanRequest{
		SessionPlanId: planID,
	})
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound || connect.CodeOf(err) == connect.CodePermissionDenied {
			return port.PlanCannotStart, nil
		}
		return port.PlanCannotStart, fmt.Errorf("read coaching session plan: %w", err)
	}
	plan := response.GetSessionPlan()
	if plan == nil || plan.GetSessionPlanId() != planID || plan.GetUserId() != userID {
		return port.PlanCannotStart, nil
	}
	switch plan.GetStatus() {
	case coachingmsg.SessionPlanStatus_SESSION_PLAN_STATUS_PENDING:
		return port.PlanPending, nil
	case coachingmsg.SessionPlanStatus_SESSION_PLAN_STATUS_ABORTED:
		return port.PlanAborted, nil
	default:
		return port.PlanCannotStart, nil
	}
}
