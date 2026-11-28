package adapters

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	profilemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/service/profilev1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
)

var _ port.WorkoutSlotWriter = (*ConnectWorkoutSlotWriter)(nil)

// ConnectWorkoutSlotWriter changes a weekly slot in the Profile bounded context via API Gateway.
type ConnectWorkoutSlotWriter struct {
	client         profilev1serviceconnect.ProfileServiceClient
	internalSecret string
}

// NewConnectWorkoutSlotWriter creates a ConnectWorkoutSlotWriter communicating through API Gateway.
func NewConnectWorkoutSlotWriter(gatewayURL, internalSecret string, httpClient *http.Client) *ConnectWorkoutSlotWriter {
	if httpClient == nil {
		httpClient = newDefaultHTTPClient()
	}
	transport := connecthttp.NewTransport(httpClient, gatewayURL)
	return &ConnectWorkoutSlotWriter{
		client:         profilev1serviceconnect.NewProfileServiceClient(connect.NewClient(transport)),
		internalSecret: internalSecret,
	}
}

// ReplaceSlot swaps the slot from for to; an empty to removes it. A refusal because the
// profile's slots changed is port.ErrSlotNotReplaceable.
func (c *ConnectWorkoutSlotWriter) ReplaceSlot(ctx context.Context, userID, from, to string) error {
	if userID == "" {
		return errors.New("user id cannot be empty")
	}
	tokenStr, err := internaltoken.Generate(userID, "Admin", "ai-coaching", time.Minute, c.internalSecret)
	if err != nil {
		return fmt.Errorf("generate internal token: %w", err)
	}

	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(middleware.HeaderInternalToken, tokenStr)
	_, err = c.client.ReplaceWorkoutSlot(ctx, &profilemsg.ReplaceWorkoutSlotRequest{
		UserId: userID, FromSlot: from, ToSlot: to,
	})
	if connect.CodeOf(err) == connect.CodeFailedPrecondition {
		return fmt.Errorf("%w: %s", port.ErrSlotNotReplaceable, err.Error())
	}
	if err != nil {
		return fmt.Errorf("gateway replace workout slot for coaching user %s: %w", userID, err)
	}

	return nil
}
