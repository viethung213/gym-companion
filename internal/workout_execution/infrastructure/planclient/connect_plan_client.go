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

func (c *ConnectPlanClient) ValidatePlanExists(
	ctx context.Context, userID, planID string,
) (bool, error) {
	if userID == "" || planID == "" {
		return false, nil
	}
	token, err := internaltoken.Generate(userID, "User", "core-workout-start", time.Minute, c.secret)
	if err != nil {
		return false, fmt.Errorf("sign workout plan request: %w", err)
	}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(middleware.HeaderInternalToken, token)
	response, err := c.client.GetSessionPlan(ctx, &coachingmsg.GetSessionPlanRequest{
		SessionPlanId: planID,
	})
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound || connect.CodeOf(err) == connect.CodePermissionDenied {
			return false, nil
		}
		return false, fmt.Errorf("read coaching session plan: %w", err)
	}
	plan := response.GetSessionPlan()
	return plan != nil && plan.GetSessionPlanId() == planID && plan.GetUserId() == userID &&
		plan.GetStatus() == coachingmsg.SessionPlanStatus_SESSION_PLAN_STATUS_PENDING, nil
}
