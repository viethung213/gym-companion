package adapters_test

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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/adapters"
	exercisemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/service/exercisev1serviceconnect"
)

func catalogInfo(id string) *exercisemsg.ExerciseInfo {
	return &exercisemsg.ExerciseInfo{
		Id:            id,
		Name:          id,
		PrimaryMuscle: exercisemsg.MuscleGroup_MUSCLE_GROUP_CHEST,
		Equipment:     exercisemsg.Equipment_EQUIPMENT_BARBELL,
		Category:      exercisemsg.ExerciseCategory_EXERCISE_CATEGORY_STRENGTH,
		Level:         exercisemsg.ExerciseLevel_EXERCISE_LEVEL_BEGINNER,
	}
}

// pagedCatalog serves rows by offset and limit, like the exercise service.
type pagedCatalog struct {
	mu       sync.Mutex
	rows     []*exercisemsg.ExerciseInfo
	total    int32 // reported total; 0 means len(rows)
	failAt   int32 // offset that fails; -1 never
	requests []*exercisemsg.SearchExercisesRequest
	// afterFirst runs once, after the first page is served (e.g. an exercise gets approved).
	afterFirst func(p *pagedCatalog)
}

func (p *pagedCatalog) search(_ context.Context, req *exercisemsg.SearchExercisesRequest) (*exercisemsg.SearchExercisesResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	if req.GetOffset() == p.failAt {
		return nil, connect.NewError(connect.CodeUnavailable, "exercise service down")
	}
	start := min(int(req.GetOffset()), len(p.rows))
	end := min(start+int(req.GetLimit()), len(p.rows))
	total := p.total
	if total == 0 {
		total = int32(len(p.rows))
	}
	res := &exercisemsg.SearchExercisesResponse{Exercises: slices.Clone(p.rows[start:end]), TotalCount: total}
	if p.afterFirst != nil {
		p.afterFirst(p)
		p.afterFirst = nil
	}
	return res, nil
}

func newPagedReader(t *testing.T, p *pagedCatalog) *adapters.ConnectExerciseCatalogReader {
	t.Helper()
	mux := http.NewServeMux()
	connServer := connect.NewServer()
	exercisev1serviceconnect.RegisterExerciseServiceHandler(connServer, &mockExerciseHandler{searchFn: p.search})
	connecthttp.Mount(mux, connServer)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return adapters.NewConnectExerciseCatalogReader(server.URL, "test-secret", server.Client())
}

func catalogRows(n int) []*exercisemsg.ExerciseInfo {
	rows := make([]*exercisemsg.ExerciseInfo, n)
	for i := range rows {
		rows[i] = catalogInfo(fmt.Sprintf("ex-%04d", i))
	}
	return rows
}

func TestConnectExerciseCatalogReader_ListAll_ReadsEveryPage(t *testing.T) {
	catalog := &pagedCatalog{rows: catalogRows(1234), failAt: -1}
	reader := newPagedReader(t, catalog)

	got, err := reader.ListAll(context.Background())

	require.NoError(t, err)
	require.Equal(t, 1234, len(got), "every row past the first page is returned")
	seen := make(map[string]bool, len(got))
	for _, ex := range got {
		assert.False(t, seen[ex.ExerciseID], "duplicate %s", ex.ExerciseID)
		seen[ex.ExerciseID] = true
	}
	assert.Greater(t, len(catalog.requests), 1, "a catalog larger than one page takes several requests")
	for _, req := range catalog.requests {
		assert.Equal(t, exercisemsg.ExerciseStatus_EXERCISE_STATUS_ACTIVE, req.GetStatus())
		assert.Positive(t, req.GetLimit())
	}
}

func TestConnectExerciseCatalogReader_ListAll_AdvancesPastSkippedRows(t *testing.T) {
	rows := catalogRows(450)
	rows[199] = &exercisemsg.ExerciseInfo{Id: "legacy-row", Name: "Legacy Row"} // unknown taxonomy
	catalog := &pagedCatalog{rows: rows, failAt: -1}
	reader := newPagedReader(t, catalog)

	got, err := reader.ListAll(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 449, len(got), "only the unmappable row is dropped; the next page starts after it")
}

func TestConnectExerciseCatalogReader_ListAll_StopsWhenCatalogShrinks(t *testing.T) {
	// The service reports more rows than it serves, e.g. some were archived mid-read.
	catalog := &pagedCatalog{rows: catalogRows(250), total: 900, failAt: -1}
	reader := newPagedReader(t, catalog)

	got, err := reader.ListAll(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 250, len(got))
	assert.LessOrEqual(t, len(catalog.requests), 3, "an empty page ends the read instead of looping")
}

func TestConnectExerciseCatalogReader_ListAll_FailsOnPageError(t *testing.T) {
	catalog := &pagedCatalog{rows: catalogRows(500), failAt: 200}
	reader := newPagedReader(t, catalog)

	_, err := reader.ListAll(context.Background())

	require.Error(t, err, "a partial catalog must not pass for the whole one")
}

func TestConnectExerciseCatalogReader_ListAll_SkipsRowsShiftedIntoTheNextPage(t *testing.T) {
	catalog := &pagedCatalog{rows: catalogRows(450), failAt: -1, afterFirst: func(p *pagedCatalog) {
		// An approval sorts first, pushing every row one place down mid-read.
		p.rows = append([]*exercisemsg.ExerciseInfo{catalogInfo("ex-new")}, p.rows...)
	}}
	reader := newPagedReader(t, catalog)

	got, err := reader.ListAll(context.Background())

	require.NoError(t, err)
	seen := map[string]int{}
	for _, e := range got {
		seen[e.ExerciseID]++
	}
	for id, n := range seen {
		assert.Equal(t, 1, n, "exercise %s listed %d times", id, n)
	}
}
