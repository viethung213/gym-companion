package query

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/viethung213/gym-companion/internal/exercise/application/port"
	"github.com/viethung213/gym-companion/internal/exercise/domain"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
)

// MaxBatchGetExercises bounds the ids accepted by one BatchGetExercises call.
const MaxBatchGetExercises = 100

// ErrInvalidQuery reports query input that the caller must correct.
var ErrInvalidQuery = errors.New("invalid query")

type BatchGetExercisesQuery struct {
	IDs []string
}

type BatchGetExercisesHandler struct {
	repo port.Repository
}

func NewBatchGetExercisesHandler(repo port.Repository) *BatchGetExercisesHandler {
	return &BatchGetExercisesHandler{
		repo: repo,
	}
}

// Handle returns the visible exercises among q.IDs in request order; unknown
// and hidden ids are omitted.
func (h *BatchGetExercisesHandler) Handle(
	ctx context.Context,
	q BatchGetExercisesQuery,
) ([]*domain.Exercise, error) {
	if len(q.IDs) > MaxBatchGetExercises {
		return nil, fmt.Errorf("%w: at most %d ids are allowed", ErrInvalidQuery, MaxBatchGetExercises)
	}

	ids := make([]string, 0, len(q.IDs))
	seen := make(map[string]struct{}, len(q.IDs))
	for _, id := range q.IDs {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("%w: ids must not be empty", ErrInvalidQuery)
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, nil
	}

	found, err := h.repo.FindByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("find exercises: %w", err)
	}

	byID := make(map[string]*domain.Exercise, len(found))
	for _, exercise := range found {
		byID[exercise.Info().ID] = exercise
	}

	actor, _ := middleware.RequireAuthenticated(ctx)
	exercises := make([]*domain.Exercise, 0, len(byID))
	for _, id := range ids {
		if exercise, ok := byID[id]; ok && visibleTo(actor, exercise) {
			exercises = append(exercises, exercise)
		}
	}

	return exercises, nil
}

// visibleTo hides unpublished exercises from everyone but admins and backend
// modules, which read them for history recorded before they were unpublished.
func visibleTo(actor middleware.Actor, exercise *domain.Exercise) bool {
	return exercise.Info().Status == domain.StatusActive || actor.IsAdmin() || actor.IsService()
}
