package catalogclient_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	exercisemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/service/exercisev1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/catalogclient"
)

type exerciseHandler struct {
	exercisev1serviceconnect.UnimplementedExerciseServiceHandler

	catalog map[string]*exercisemsg.ExerciseInfo
	failure connect.Code

	mu      sync.Mutex
	batches [][]string
	roles   []string
}

const secret = "synthetic-catalog-client-test-secret"

func (h *exerciseHandler) BatchGetExercises(
	ctx context.Context, req *exercisemsg.BatchGetExercisesRequest,
) (*exercisemsg.BatchGetExercisesResponse, error) {
	// Like the internal gateway listener, refuse a call without a valid internal token.
	call, ok := connect.CallInfoForServerContext(ctx)
	if !ok || call == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "request metadata missing")
	}
	claims, err := internaltoken.Validate(call.RequestHeader().Get(middleware.HeaderInternalToken), secret)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "missing X-Internal-Token for internal gateway call")
	}
	h.mu.Lock()
	h.batches = append(h.batches, req.GetIds())
	h.roles = append(h.roles, claims.Role)
	h.mu.Unlock()
	if h.failure != 0 {
		return nil, connect.NewError(h.failure, "synthetic upstream failure")
	}
	if len(req.GetIds()) > 100 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "at most 100 ids are allowed")
	}
	res := &exercisemsg.BatchGetExercisesResponse{}
	for _, id := range req.GetIds() {
		if info, ok := h.catalog[id]; ok {
			res.Exercises = append(res.Exercises, info)
		}
	}
	return res, nil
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

// testCatalog holds a timed exercise, a rep exercise, and one with no muscle group.
func testCatalog() map[string]*exercisemsg.ExerciseInfo {
	return map[string]*exercisemsg.ExerciseInfo{
		"plank": {
			Id:              "plank",
			PrimaryMuscle:   exercisemsg.MuscleGroup_MUSCLE_GROUP_ABDOMINALS,
			MeasurementType: exercisemsg.ExerciseMeasurementType_EXERCISE_MEASUREMENT_TYPE_DURATION,
		},
		"squat": {
			Id:              "squat",
			PrimaryMuscle:   exercisemsg.MuscleGroup_MUSCLE_GROUP_QUADRICEPS,
			MeasurementType: exercisemsg.ExerciseMeasurementType_EXERCISE_MEASUREMENT_TYPE_REPS,
		},
		"unsorted": {Id: "unsorted"},
	}
}

func TestConnectCatalogClient_LookupExercises(t *testing.T) {
	t.Parallel()
	handler := &exerciseHandler{catalog: testCatalog()}
	client := newClient(t, handler)

	got, err := client.LookupExercises(t.Context(), []string{"plank", "squat", "removed", "squat", "unsorted"})
	if err != nil {
		t.Fatal(err)
	}
	want := vo.CatalogExercises{
		"plank":    {PrimaryMuscle: "ABDOMINALS", Timed: true},
		"squat":    {PrimaryMuscle: "QUADRICEPS"},
		"unsorted": {PrimaryMuscle: vo.UnspecifiedMuscle},
	}
	// A removed exercise is unknown, so it is absent rather than failing the lookup.
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if len(handler.batches) != 1 || !slices.Equal(handler.batches[0], []string{"plank", "squat", "removed", "unsorted"}) {
		t.Fatalf("batches = %v, want one deduplicated call", handler.batches)
	}
	if handler.roles[0] != middleware.RoleService {
		t.Fatalf("role = %q, want %q so archived exercises stay readable", handler.roles[0], middleware.RoleService)
	}
}

func TestConnectCatalogClient_LookupExercisesUsesCache(t *testing.T) {
	t.Parallel()
	catalog := testCatalog()
	delete(catalog, "unsorted")
	handler := &exerciseHandler{catalog: catalog}
	client := newClient(t, handler)

	if _, err := client.LookupExercises(t.Context(), []string{"plank", "removed"}); err != nil {
		t.Fatal(err)
	}
	got, err := client.LookupExercises(t.Context(), []string{"plank", "squat", "removed"})
	if err != nil {
		t.Fatal(err)
	}
	if !got["plank"].Timed || got["squat"].PrimaryMuscle != "QUADRICEPS" {
		t.Fatalf("got %v, want plank from the cache and squat from the catalog", got)
	}
	// The second call asks only for what the first did not return.
	if len(handler.batches) != 2 || !slices.Equal(handler.batches[1], []string{"squat", "removed"}) {
		t.Fatalf("batches = %v, want the second call to skip the cached plank", handler.batches)
	}

	if _, err := client.LookupExercises(t.Context(), []string{"plank", "squat"}); err != nil {
		t.Fatal(err)
	}
	if len(handler.batches) != 2 {
		t.Fatalf("batches = %v, want no call when every exercise is cached", handler.batches)
	}
}

func TestConnectCatalogClient_LookupExercisesInBatches(t *testing.T) {
	t.Parallel()
	catalog := make(map[string]*exercisemsg.ExerciseInfo)
	ids := make([]string, 0, 101)
	for i := range 101 {
		id := fmt.Sprintf("ex-%03d", i)
		catalog[id] = &exercisemsg.ExerciseInfo{Id: id, PrimaryMuscle: exercisemsg.MuscleGroup_MUSCLE_GROUP_CHEST}
		ids = append(ids, id)
	}
	handler := &exerciseHandler{catalog: catalog}

	got, err := newClient(t, handler).LookupExercises(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 101 {
		t.Fatalf("got %d exercises, want 101", len(got))
	}
	if len(handler.batches) != 2 || len(handler.batches[0]) != 100 || len(handler.batches[1]) != 1 {
		t.Fatalf("batch sizes = %v, want 100 then 1", handler.batches)
	}
}

func TestConnectCatalogClient_LookupExercisesUnavailable(t *testing.T) {
	t.Parallel()
	handler := &exerciseHandler{failure: connect.CodeUnavailable}
	client := newClient(t, handler)
	if _, err := client.LookupExercises(t.Context(), []string{"plank"}); err == nil {
		t.Fatal("got nil, want the catalog failure")
	}
	// A failure is not cached: the next lookup asks again.
	if _, err := client.LookupExercises(t.Context(), []string{"plank"}); err == nil {
		t.Fatal("got nil, want the catalog failure")
	}
	if len(handler.batches) != 2 {
		t.Fatalf("batches = %v, want a retry after the failure", handler.batches)
	}
}

func TestConnectCatalogClient_LookupNothing(t *testing.T) {
	t.Parallel()
	handler := &exerciseHandler{}
	got, err := newClient(t, handler).LookupExercises(t.Context(), nil)
	if err != nil || len(got) != 0 || len(handler.batches) != 0 {
		t.Fatalf("got %v, %v after %v calls; want nothing asked", got, err, handler.batches)
	}
}

func TestConnectCatalogClient_MissingSecret(t *testing.T) {
	t.Parallel()
	client := catalogclient.NewConnectCatalogClient("http://127.0.0.1:1", "", nil)
	if _, err := client.LookupExercises(t.Context(), []string{"plank"}); err == nil {
		t.Fatal("got nil, want a signing failure")
	}
}
