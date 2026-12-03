package catalogclient

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	exercisemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/service/exercisev1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/shared/telemetry"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

var _ port.ExerciseCatalogClient = (*ConnectCatalogClient)(nil)

// ConnectCatalogClient reads exercises from the catalog through the internal API Gateway.
type ConnectCatalogClient struct {
	client exercisev1serviceconnect.ExerciseServiceClient
	secret string
}

// NewConnectCatalogClient creates a ConnectCatalogClient for the gateway at gatewayURL.
func NewConnectCatalogClient(gatewayURL, secret string, httpClient *http.Client) *ConnectCatalogClient {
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
	return &ConnectCatalogClient{
		client: exercisev1serviceconnect.NewExerciseServiceClient(connect.NewClient(transport)),
		secret: secret,
	}
}

// GetExerciseMuscleGroup returns the exercise's primary muscle.
func (c *ConnectCatalogClient) GetExerciseMuscleGroup(ctx context.Context, exerciseID string) (string, error) {
	info, err := c.exercise(ctx, exerciseID)
	if err != nil {
		return "", err
	}
	return info.GetPrimaryMuscle().String(), nil
}

// TimedExercises reports which of the exercises the catalog measures in
// seconds. An exercise the catalog no longer has is left out, not failed.
func (c *ConnectCatalogClient) TimedExercises(ctx context.Context, exerciseIDs []string) (vo.TimedExercises, error) {
	timed := make(vo.TimedExercises)
	for _, id := range exerciseIDs {
		info, err := c.exercise(ctx, id)
		if connect.CodeOf(err) == connect.CodeNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.GetMeasurementType() == exercisemsg.ExerciseMeasurementType_EXERCISE_MEASUREMENT_TYPE_DURATION {
			timed[id] = true
		}
	}
	return timed, nil
}

func (c *ConnectCatalogClient) exercise(ctx context.Context, exerciseID string) (*exercisemsg.ExerciseInfo, error) {
	// The internal gateway listener refuses any call without an internal token,
	// even to a procedure that is public on the public listener.
	token, err := internaltoken.Generate("system", "User", "core-workout-units", time.Minute, c.secret)
	if err != nil {
		return nil, fmt.Errorf("sign catalog request: %w", err)
	}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(middleware.HeaderInternalToken, token)
	response, err := c.client.GetExercise(ctx, &exercisemsg.GetExerciseRequest{Id: exerciseID})
	if err != nil {
		return nil, fmt.Errorf("read catalog exercise %s: %w", exerciseID, err)
	}
	return response.GetExercise(), nil
}
