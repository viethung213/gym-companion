package adapters

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/protomap"
	exercisemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/service/exercisev1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
)

// catalogPageSize is one ListAll request; the service caps a page at 2000.
const catalogPageSize = 200

var _ port.ExerciseCatalogReader = (*ConnectExerciseCatalogReader)(nil)

// ConnectExerciseCatalogReader queries exercise catalog via API Gateway over ConnectRPC.
type ConnectExerciseCatalogReader struct {
	client         exercisev1serviceconnect.ExerciseServiceClient
	internalSecret string
}

// NewConnectExerciseCatalogReader creates a new ConnectExerciseCatalogReader communicating through API Gateway.
func NewConnectExerciseCatalogReader(gatewayURL, internalSecret string, httpClient *http.Client) *ConnectExerciseCatalogReader {
	if httpClient == nil {
		httpClient = newDefaultHTTPClient()
	}
	transport := connecthttp.NewTransport(httpClient, gatewayURL)
	client := exercisev1serviceconnect.NewExerciseServiceClient(connect.NewClient(transport))
	return &ConnectExerciseCatalogReader{
		client:         client,
		internalSecret: internalSecret,
	}
}

// search sends one SearchExercises request with a fresh internal token.
func (c *ConnectExerciseCatalogReader) search(ctx context.Context, req *exercisemsg.SearchExercisesRequest) (*exercisemsg.SearchExercisesResponse, error) {
	tokenStr, err := internaltoken.Generate("system", "Admin", "ai-coaching", time.Minute, c.internalSecret)
	if err != nil {
		return nil, fmt.Errorf("generate internal token: %w", err)
	}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(middleware.HeaderInternalToken, tokenStr)
	info.RequestHeader().Set("Accept-Language", i18n.FromContext(ctx).String())

	res, err := c.client.SearchExercises(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("gateway search exercises: %w", err)
	}
	return res, nil
}

// mapExercises converts catalog rows, logging and skipping any it cannot map.
func (c *ConnectExerciseCatalogReader) mapExercises(ctx context.Context, items []*exercisemsg.ExerciseInfo) []port.Exercise {
	exercises := make([]port.Exercise, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		ex, mapErr := mapExerciseInfoToPort(item)
		if mapErr != nil {
			// Logged and skipped (docs/05 §7): one bad row must not hide the catalog.
			slog.WarnContext(ctx, "Skipping exercise with unknown taxonomy value",
				slog.String("field", "exercise"), slog.String("value", item.GetId()),
				slog.String("source", "exercise_catalog"), slog.String("error", mapErr.Error()))
			continue
		}
		exercises = append(exercises, ex)
	}
	return exercises
}

// ListAll returns the whole active catalog, reading it page by page until
// the reported total is reached. Any failed page fails the whole read: a
// partial catalog would silently narrow what the coach can choose from.
func (c *ConnectExerciseCatalogReader) ListAll(ctx context.Context) ([]port.Exercise, error) {
	var all []port.Exercise
	// A row shifted across a page boundary mid-read (an approval sorting first) comes back twice.
	seen := make(map[string]bool)
	for offset := int32(0); ; {
		page, err := c.search(ctx, &exercisemsg.SearchExercisesRequest{
			Status: exercisemsg.ExerciseStatus_EXERCISE_STATUS_ACTIVE,
			Limit:  catalogPageSize,
			Offset: offset,
		})
		if err != nil {
			return nil, fmt.Errorf("list exercise catalog at offset %d: %w", offset, err)
		}
		mapped := c.mapExercises(ctx, page.GetExercises())
		for i := range mapped {
			if !seen[mapped[i].ExerciseID] {
				seen[mapped[i].ExerciseID] = true
				all = append(all, mapped[i])
			}
		}
		// Advance by the rows served, not the rows kept, so skipped rows are not re-read.
		offset += int32(len(page.GetExercises()))
		if len(page.GetExercises()) == 0 || offset >= page.GetTotalCount() {
			if offset < page.GetTotalCount() {
				slog.WarnContext(ctx, "Exercise catalog ended before its reported total",
					slog.Int("read", int(offset)), slog.Int("total", int(page.GetTotalCount())))
			}
			return all, nil
		}
	}
}

// GetByID returns an exercise by ID or port.ErrExerciseNotFound if not found.
func (c *ConnectExerciseCatalogReader) GetByID(ctx context.Context, exerciseID string) (port.Exercise, error) {
	if exerciseID == "" {
		return port.Exercise{}, port.ErrExerciseNotFound
	}

	tokenStr, err := internaltoken.Generate("system", "Admin", "ai-coaching", time.Minute, c.internalSecret)
	if err != nil {
		return port.Exercise{}, fmt.Errorf("generate internal token: %w", err)
	}

	req := &exercisemsg.GetExerciseRequest{Id: exerciseID}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(middleware.HeaderInternalToken, tokenStr)
	info.RequestHeader().Set("Accept-Language", i18n.FromContext(ctx).String())

	res, err := c.client.GetExercise(ctx, req)
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return port.Exercise{}, fmt.Errorf("%w: %s", port.ErrExerciseNotFound, exerciseID)
		}
		return port.Exercise{}, fmt.Errorf("gateway get exercise by id %s: %w", exerciseID, err)
	}

	if res.GetExercise() == nil {
		return port.Exercise{}, fmt.Errorf("%w: %s", port.ErrExerciseNotFound, exerciseID)
	}

	ex, err := mapExerciseInfoToPort(res.GetExercise())
	if err != nil {
		return port.Exercise{}, fmt.Errorf("map exercise %s: %w", exerciseID, err)
	}
	return ex, nil
}

func mapExerciseInfoToPort(info *exercisemsg.ExerciseInfo) (port.Exercise, error) {
	primary, err := protomap.MuscleGroup(info.GetPrimaryMuscle())
	if err != nil {
		return port.Exercise{}, fmt.Errorf("primary muscle: %w", err)
	}
	secondary, err := protomap.MuscleGroups(info.GetSecondaryMuscles())
	if err != nil {
		return port.Exercise{}, fmt.Errorf("secondary muscles: %w", err)
	}
	equipment, err := protomap.Equipment(info.GetEquipment())
	if err != nil {
		return port.Exercise{}, fmt.Errorf("equipment: %w", err)
	}
	category, err := protomap.Category(info.GetCategory())
	if err != nil {
		return port.Exercise{}, fmt.Errorf("category: %w", err)
	}
	level, err := protomap.Level(info.GetLevel())
	if err != nil {
		return port.Exercise{}, fmt.Errorf("level: %w", err)
	}
	force, err := protomap.OptionalForce(info.GetForce())
	if err != nil {
		return port.Exercise{}, fmt.Errorf("force: %w", err)
	}
	mechanic, err := protomap.OptionalMechanic(info.GetMechanic())
	if err != nil {
		return port.Exercise{}, fmt.Errorf("mechanic: %w", err)
	}

	measurementType := "REPS"
	if info.GetMeasurementType() == exercisemsg.ExerciseMeasurementType_EXERCISE_MEASUREMENT_TYPE_DURATION {
		measurementType = "DURATION"
	}

	return port.Exercise{
		ExerciseID:       info.GetId(),
		Name:             info.GetName(),
		PrimaryMuscle:    primary,
		SecondaryMuscles: secondary,
		Equipment:        equipment,
		Category:         category,
		Level:            level,
		Force:            force,
		Mechanic:         mechanic,
		MeasurementType:  measurementType,
	}, nil
}
