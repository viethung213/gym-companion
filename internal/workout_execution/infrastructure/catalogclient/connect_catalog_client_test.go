package catalogclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	exercisemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/service/exercisev1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/catalogclient"
)

type exerciseHandler struct {
	exercisev1serviceconnect.UnimplementedExerciseServiceHandler

	catalog map[string]*exercisemsg.ExerciseInfo
	failure connect.Code
}

const secret = "synthetic-catalog-client-test-secret"

func (h *exerciseHandler) GetExercise(ctx context.Context, req *exercisemsg.GetExerciseRequest) (*exercisemsg.GetExerciseResponse, error) {
	// Like the internal gateway listener, refuse a call without a valid internal token.
	call, ok := connect.CallInfoForServerContext(ctx)
	if !ok || call == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "request metadata missing")
	}
	if _, err := internaltoken.Validate(call.RequestHeader().Get(middleware.HeaderInternalToken), secret); err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "missing X-Internal-Token for internal gateway call")
	}
	if h.failure != 0 {
		return nil, connect.NewError(h.failure, "synthetic upstream failure")
	}
	info, ok := h.catalog[req.GetId()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, "exercise not found")
	}
	return &exercisemsg.GetExerciseResponse{Exercise: info}, nil
}

func newClient(t *testing.T, h *exerciseHandler) *catalogclient.ConnectCatalogClient {
	t.Helper()
	server := connect.NewServer()
	exercisev1serviceconnect.RegisterExerciseServiceHandler(server, h)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	return catalogclient.NewConnectCatalogClient(httpServer.URL, secret, httpServer.Client())
}

func TestConnectCatalogClient_TimedExercises(t *testing.T) {
	t.Parallel()
	client := newClient(t, &exerciseHandler{catalog: map[string]*exercisemsg.ExerciseInfo{
		"plank": {Id: "plank", MeasurementType: exercisemsg.ExerciseMeasurementType_EXERCISE_MEASUREMENT_TYPE_DURATION},
		"squat": {Id: "squat", MeasurementType: exercisemsg.ExerciseMeasurementType_EXERCISE_MEASUREMENT_TYPE_REPS},
	}})
	timed, err := client.TimedExercises(t.Context(), []string{"plank", "squat", "removed"})
	if err != nil {
		t.Fatal(err)
	}
	// A removed exercise is unknown, so its sets keep counting as repetitions.
	if !timed["plank"] || timed["squat"] || timed["removed"] {
		t.Fatalf("timed = %v, want only plank", timed)
	}
}

func TestConnectCatalogClient_TimedExercisesUnavailable(t *testing.T) {
	t.Parallel()
	client := newClient(t, &exerciseHandler{failure: connect.CodeUnavailable})
	if _, err := client.TimedExercises(t.Context(), []string{"plank"}); err == nil {
		t.Fatal("got nil, want the catalog failure")
	}
}

func TestConnectCatalogClient_MuscleGroup(t *testing.T) {
	t.Parallel()
	client := newClient(t, &exerciseHandler{catalog: map[string]*exercisemsg.ExerciseInfo{
		"squat": {Id: "squat", PrimaryMuscle: exercisemsg.MuscleGroup_MUSCLE_GROUP_QUADRICEPS},
	}})
	got, err := client.GetExerciseMuscleGroup(t.Context(), "squat")
	if err != nil || got != exercisemsg.MuscleGroup_MUSCLE_GROUP_QUADRICEPS.String() {
		t.Fatalf("got %q, %v; want the primary muscle", got, err)
	}
}

func TestConnectCatalogClient_MissingSecret(t *testing.T) {
	t.Parallel()
	client := catalogclient.NewConnectCatalogClient("http://127.0.0.1:1", "", nil)
	if _, err := client.TimedExercises(t.Context(), []string{"plank"}); err == nil {
		t.Fatal("got nil, want a signing failure")
	}
}
