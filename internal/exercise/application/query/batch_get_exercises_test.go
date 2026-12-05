package query_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/exercise/application/query"
	"github.com/viethung213/gym-companion/internal/exercise/domain"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
)

// idsRepo serves FindByIDs from a fixed set and records the ids it was asked for.
type idsRepo struct {
	mockRandomRepo
	exercises map[string]*domain.Exercise
	asked     [][]string
	err       error
}

func (r *idsRepo) FindByIDs(_ context.Context, ids []string) ([]*domain.Exercise, error) {
	r.asked = append(r.asked, ids)
	if r.err != nil {
		return nil, r.err
	}
	var found []*domain.Exercise
	// Reverse order: the handler must not rely on storage order.
	for _, id := range slices.Backward(ids) {
		if exercise, ok := r.exercises[id]; ok {
			found = append(found, exercise)
		}
	}
	return found, nil
}

func batchExercise(t *testing.T, id string, status domain.Status) *domain.Exercise {
	t.Helper()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	exercise, err := domain.RehydrateExercise(domain.Info{
		ID:              id,
		Slug:            id,
		Name:            id,
		Instructions:    []string{"Move."},
		PrimaryMuscle:   domain.MuscleGroupChest,
		Equipment:       domain.EquipmentBodyOnly,
		Category:        domain.CategoryStrength,
		Level:           domain.LevelBeginner,
		Source:          domain.SourceCustom,
		Status:          status,
		MeasurementType: domain.MeasurementTypeReps,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err != nil {
		t.Fatalf("rehydrate %s: %v", id, err)
	}
	return exercise
}

func exerciseIDs(exercises []*domain.Exercise) []string {
	ids := make([]string, 0, len(exercises))
	for _, exercise := range exercises {
		ids = append(ids, exercise.Info().ID)
	}
	return ids
}

func TestBatchGetExercises_OrderDedupAndVisibility(t *testing.T) {
	newRepo := func() *idsRepo {
		return &idsRepo{exercises: map[string]*domain.Exercise{
			"ex-a":     batchExercise(t, "ex-a", domain.StatusActive),
			"ex-b":     batchExercise(t, "ex-b", domain.StatusActive),
			"ex-draft": batchExercise(t, "ex-draft", domain.StatusDraft),
		}}
	}
	asked := []string{"ex-b", "ex-missing", "ex-draft", "ex-a", "ex-b"}

	cases := []struct {
		name string
		ctx  context.Context
		want []string
	}{
		{"guest", context.Background(), []string{"ex-b", "ex-a"}},
		{"user", middleware.WithActor(context.Background(), "u-1", "User"), []string{"ex-b", "ex-a"}},
		{"admin", middleware.WithActor(context.Background(), "a-1", "Admin"), []string{"ex-b", "ex-draft", "ex-a"}},
		{"service", middleware.WithActor(context.Background(), "system", middleware.RoleService), []string{"ex-b", "ex-draft", "ex-a"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newRepo()
			got, err := query.NewBatchGetExercisesHandler(repo).Handle(tc.ctx, query.BatchGetExercisesQuery{IDs: asked})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(exerciseIDs(got), tc.want) {
				t.Errorf("got %v, want %v", exerciseIDs(got), tc.want)
			}
			if len(repo.asked) != 1 || !slices.Equal(repo.asked[0], []string{"ex-b", "ex-missing", "ex-draft", "ex-a"}) {
				t.Errorf("repository asked %v, want one deduplicated lookup", repo.asked)
			}
		})
	}
}

func TestBatchGetExercises_Validation(t *testing.T) {
	tooMany := make([]string, query.MaxBatchGetExercises+1)
	for i := range tooMany {
		tooMany[i] = "ex"
	}
	atLimit := make([]string, query.MaxBatchGetExercises)
	for i := range atLimit {
		atLimit[i] = "ex"
	}

	cases := []struct {
		name    string
		ids     []string
		wantErr bool
		wantDB  bool
	}{
		{"empty skips the database", nil, false, false},
		{"limit is inclusive", atLimit, false, true},
		{"over the limit", tooMany, true, false},
		{"blank id", []string{"ex-a", " "}, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &idsRepo{}
			_, err := query.NewBatchGetExercisesHandler(repo).Handle(context.Background(), query.BatchGetExercisesQuery{IDs: tc.ids})
			if gotErr := errors.Is(err, query.ErrInvalidQuery); gotErr != tc.wantErr {
				t.Fatalf("got error %v, want invalid query = %v", err, tc.wantErr)
			}
			if gotDB := len(repo.asked) > 0; gotDB != tc.wantDB {
				t.Errorf("database queried = %v, want %v", gotDB, tc.wantDB)
			}
		})
	}
}

func TestBatchGetExercises_RepositoryError(t *testing.T) {
	dbErr := errors.New("db down")
	_, err := query.NewBatchGetExercisesHandler(&idsRepo{err: dbErr}).Handle(
		context.Background(),
		query.BatchGetExercisesQuery{IDs: []string{"ex-a"}},
	)
	if !errors.Is(err, dbErr) || errors.Is(err, query.ErrInvalidQuery) {
		t.Fatalf("got %v, want the repository error", err)
	}
}
