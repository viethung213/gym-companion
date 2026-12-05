// Package profileclient reads what workout_execution needs from the Profile context.
package profileclient

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	profilemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/service/profilev1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/shared/telemetry"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
)

var _ port.UserTimeZoneReader = (*ConnectProfileClient)(nil)

// ConnectProfileClient reads user profiles through the internal API Gateway.
type ConnectProfileClient struct {
	client profilev1serviceconnect.ProfileServiceClient
	secret string
}

// NewConnectProfileClient creates a ConnectProfileClient for the gateway at gatewayURL.
func NewConnectProfileClient(gatewayURL, secret string, httpClient *http.Client) *ConnectProfileClient {
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 3 * time.Second,
			Transport: telemetry.WrapHTTPTransport(&http.Transport{
				ForceAttemptHTTP2: true,
				IdleConnTimeout:   30 * time.Second,
			}),
		}
	}
	transport := connecthttp.NewTransport(httpClient, gatewayURL)
	return &ConnectProfileClient{
		client: profilev1serviceconnect.NewProfileServiceClient(connect.NewClient(transport)),
		secret: secret,
	}
}

// UserTimeZone reads the user's own profile, signed as that user, so the call
// can never reach another user's data. A user without a profile, or with a
// zone the runtime does not know, gets UTC like the profile module's default.
func (c *ConnectProfileClient) UserTimeZone(ctx context.Context, userID string) (*time.Location, error) {
	token, err := internaltoken.Generate(userID, middleware.RoleService, "core-workout-profile", time.Minute, c.secret)
	if err != nil {
		return nil, fmt.Errorf("sign profile request: %w", err)
	}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(middleware.HeaderInternalToken, token)

	profile, err := c.client.GetProfile(ctx, &profilemsg.GetProfileRequest{})
	if connect.CodeOf(err) == connect.CodeNotFound {
		return time.UTC, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read profile time zone: %w", err)
	}

	name := strings.TrimSpace(profile.GetTimezone())
	if name == "" {
		return time.UTC, nil
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		slog.WarnContext(ctx, "profile time zone is unknown; using UTC", "time_zone", name, "error", err)
		return time.UTC, nil
	}
	return zone, nil
}
