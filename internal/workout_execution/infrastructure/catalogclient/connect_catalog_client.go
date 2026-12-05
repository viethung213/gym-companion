package catalogclient

import (
	"context"
	"fmt"
	"net/http"
	"strings"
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

const (
	// batchSize matches the most ids ExerciseService.BatchGetExercises accepts.
	batchSize = 100
	// cacheTTL bounds how long a changed unit or muscle can go unnoticed.
	cacheTTL = 10 * time.Minute
	// muscleGroupPrefix is dropped from catalog enum names: MUSCLE_GROUP_CHEST becomes CHEST.
	muscleGroupPrefix = "MUSCLE_GROUP_"
)

var _ port.ExerciseCatalogClient = (*ConnectCatalogClient)(nil)

// ConnectCatalogClient reads exercises from the catalog through the internal API Gateway.
type ConnectCatalogClient struct {
	client exercisev1serviceconnect.ExerciseServiceClient
	secret string
	cache  *exerciseCache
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
		cache:  newExerciseCache(cacheTTL, time.Now),
	}
}

// LookupExercises answers from the cache and asks the catalog only for the
// remaining ids, in batches. Ids the catalog does not have are left out, not failed.
func (c *ConnectCatalogClient) LookupExercises(ctx context.Context, exerciseIDs []string) (vo.CatalogExercises, error) {
	found, missing := c.cache.split(unique(exerciseIDs))
	if len(missing) == 0 {
		return found, nil
	}
	ctx, err := c.signed(ctx)
	if err != nil {
		return nil, err
	}
	fetched := make(vo.CatalogExercises, len(missing))
	for start := 0; start < len(missing); start += batchSize {
		batch := missing[start:min(start+batchSize, len(missing))]
		response, err := c.client.BatchGetExercises(ctx, &exercisemsg.BatchGetExercisesRequest{Ids: batch})
		if err != nil {
			return nil, fmt.Errorf("read %d catalog exercises: %w", len(batch), err)
		}
		for _, info := range response.GetExercises() {
			fetched[info.GetId()] = toCatalogExercise(info)
		}
	}
	c.cache.store(fetched)
	for id, exercise := range fetched {
		found[id] = exercise
	}
	return found, nil
}

// signed attaches an internal token. The internal gateway listener refuses any
// call without one, and the service role lets the catalog return unpublished
// exercises a user trained before they were archived.
func (c *ConnectCatalogClient) signed(ctx context.Context) (context.Context, error) {
	token, err := internaltoken.Generate("system", middleware.RoleService, "core-workout-catalog", time.Minute, c.secret)
	if err != nil {
		return nil, fmt.Errorf("sign catalog request: %w", err)
	}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(middleware.HeaderInternalToken, token)
	return ctx, nil
}

func toCatalogExercise(info *exercisemsg.ExerciseInfo) vo.CatalogExercise {
	muscle := vo.UnspecifiedMuscle
	if group := info.GetPrimaryMuscle(); group != exercisemsg.MuscleGroup_MUSCLE_GROUP_UNSPECIFIED {
		muscle = strings.TrimPrefix(group.String(), muscleGroupPrefix)
	}
	return vo.CatalogExercise{
		PrimaryMuscle: muscle,
		Timed:         info.GetMeasurementType() == exercisemsg.ExerciseMeasurementType_EXERCISE_MEASUREMENT_TYPE_DURATION,
	}
}

func unique(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok || id == "" {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
