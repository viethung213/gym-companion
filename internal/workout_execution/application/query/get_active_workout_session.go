package query

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
)

type ActiveWorkoutSessionResult struct {
	SessionID string
	PlanID    string
	StartedAt *time.Time
	UpdatedAt time.Time
}

type GetActiveWorkoutSessionQueryHandler struct {
	sessionRepo repository.WorkoutSessionRepository
}

func NewGetActiveWorkoutSessionQueryHandler(
	sessionRepo repository.WorkoutSessionRepository,
) *GetActiveWorkoutSessionQueryHandler {
	return &GetActiveWorkoutSessionQueryHandler{sessionRepo: sessionRepo}
}

// Handle returns (nil, nil) when the user has no session in progress.
func (h *GetActiveWorkoutSessionQueryHandler) Handle(
	ctx context.Context,
	userID string,
) (*ActiveWorkoutSessionResult, error) {
	if userID == "" {
		return nil, apperror.ErrInvalidInput
	}

	session, err := h.sessionRepo.FindActiveSessionByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get active workout session query: %w", err)
	}
	if session == nil {
		return nil, nil
	}

	return &ActiveWorkoutSessionResult{
		SessionID: session.ID(),
		PlanID:    session.PlanID(),
		StartedAt: session.StartedAt(),
		UpdatedAt: session.UpdatedAt(),
	}, nil
}
