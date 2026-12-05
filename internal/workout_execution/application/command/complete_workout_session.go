package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/service"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

// catalogLookupTimeout bounds each catalog lookup made to complete a session.
const catalogLookupTimeout = 3 * time.Second

// CompleteWorkoutSessionCommand parameters.
type CompleteWorkoutSessionCommand struct {
	SessionID       string
	UserID          string
	ConfirmOverload bool
	WeightUpdateKg  *float32 // optional: nil nếu người dùng không cập nhật cân nặng mới
}

// CompleteWorkoutSessionResult result.
type CompleteWorkoutSessionResult struct {
	SessionID        string
	CompletedAt      string
	TotalSets        int
	TotalVolume      float32
	AverageFormScore *float32
	AverageRPE       float32
}

// CompleteWorkoutSessionHandler handles session completion.
type CompleteWorkoutSessionHandler struct {
	sessionRepo    repository.WorkoutSessionRepository
	loadGuard      *service.TrainingLoadGuard
	exerciseClient port.ExerciseCatalogClient
	eventRecorder  port.EventRecorder
	txManager      port.TxManager
}

// NewCompleteWorkoutSessionHandler constructs CompleteWorkoutSessionHandler.
func NewCompleteWorkoutSessionHandler(
	sessionRepo repository.WorkoutSessionRepository,
	loadGuard *service.TrainingLoadGuard,
	exerciseClient port.ExerciseCatalogClient,
	eventRecorder port.EventRecorder,
	txManager port.TxManager,
) *CompleteWorkoutSessionHandler {
	return &CompleteWorkoutSessionHandler{
		sessionRepo:    sessionRepo,
		loadGuard:      loadGuard,
		exerciseClient: exerciseClient,
		eventRecorder:  eventRecorder,
		txManager:      txManager,
	}
}

// Handle executes session completion.
func (h *CompleteWorkoutSessionHandler) Handle(
	ctx context.Context,
	cmd CompleteWorkoutSessionCommand,
) (*CompleteWorkoutSessionResult, error) {
	if cmd.SessionID == "" {
		return nil, apperror.ErrInvalidInput
	}

	// Ask the catalog before locking the row, so a slow catalog never holds the lock.
	units := h.lookupUnitsBeforeLock(ctx, cmd.SessionID)

	var result *CompleteWorkoutSessionResult
	var isTimeout bool
	saveFunc := func(txCtx context.Context) error {
		session, err := h.sessionRepo.FindByIDForUpdate(txCtx, cmd.SessionID)
		if err != nil {
			return fmt.Errorf("failed to fetch session: %w", err)
		}
		if session == nil {
			return derror.ErrWorkoutSessionNotFound
		}
		if cmd.UserID != "" && session.UserID() != cmd.UserID {
			return derror.ErrForbidden
		}

		timed := h.timedExercises(txCtx, session, units)

		// 1. Check Training Load Overload
		var isOverloaded bool
		if h.loadGuard != nil && len(session.Sets()) > 0 {
			vol := session.CalculateTotalVolume(timed)
			overloaded, _, guardErr := h.loadGuard.IsOverloaded(txCtx, session.UserID(), vol)
			if guardErr != nil {
				slog.WarnContext(txCtx, "Training load history unavailable; completing without the overload check",
					slog.String("session_id", session.ID()), slog.Any("error", guardErr))
			} else {
				isOverloaded = overloaded
			}
		}

		// 2. Transition domain state to COMPLETED (or ANOMALOUS if timed out)
		if completeErr := session.Complete(cmd.ConfirmOverload, isOverloaded, timed); completeErr != nil {
			if errors.Is(completeErr, derror.ErrAnomalousSessionTimeout) {
				isTimeout = true
			} else {
				return completeErr
			}
		}

		// 3. Record optional BodyMetricUpdated event if weight update was provided by user (UC-03.4 A3)
		if !isTimeout && cmd.WeightUpdateKg != nil && *cmd.WeightUpdateKg > 0 {
			session.RecordBodyMetricUpdate(*cmd.WeightUpdateKg)
		}

		// 4. Save and Publish Outbox Events
		if err := h.sessionRepo.Save(txCtx, session); err != nil {
			return err
		}
		events := session.PopEvents()
		if len(events) > 0 && h.eventRecorder != nil {
			if err := h.eventRecorder.RecordEvents(txCtx, events); err != nil {
				return err
			}
		}

		if isTimeout {
			return nil
		}

		summary := session.CalculateSummary()
		var completedAtStr string
		if session.EndedAt() != nil {
			completedAtStr = session.EndedAt().Format("2006-01-02T15:04:05Z07:00")
		}

		result = &CompleteWorkoutSessionResult{
			SessionID:        session.ID(),
			CompletedAt:      completedAtStr,
			TotalSets:        summary.TotalSets,
			TotalVolume:      summary.TotalVolume,
			AverageFormScore: summary.AverageFormScore,
			AverageRPE:       summary.AverageRPE,
		}
		return nil
	}

	if h.txManager != nil {
		if err := h.txManager.WithTransaction(ctx, saveFunc); err != nil {
			return nil, fmt.Errorf("failed to complete session tx: %w", err)
		}
	} else {
		if err := saveFunc(ctx); err != nil {
			return nil, err
		}
	}

	if isTimeout {
		return nil, derror.ErrAnomalousSessionTimeout
	}

	return result, nil
}

// exerciseUnits is what the catalog said about a session's weighted exercises
// before the row was locked.
type exerciseUnits struct {
	asked  map[string]bool
	timed  vo.TimedExercises
	failed bool
}

// lookupUnitsBeforeLock reads the session without locking it and asks the
// catalog which of its exercises are timed. It returns nil when the session
// cannot be read here; the locked read then reports the problem.
func (h *CompleteWorkoutSessionHandler) lookupUnitsBeforeLock(ctx context.Context, sessionID string) *exerciseUnits {
	if h.exerciseClient == nil {
		return nil
	}
	session, err := h.sessionRepo.FindByID(ctx, sessionID)
	if err != nil || session == nil {
		return nil
	}
	ids := session.WeightedExerciseIDs()
	units := &exerciseUnits{asked: make(map[string]bool, len(ids))}
	if len(ids) == 0 {
		return units
	}
	timed, err := h.lookupTimed(ctx, sessionID, ids)
	if err != nil {
		units.failed = true
		return units
	}
	for _, id := range ids {
		units.asked[id] = true
	}
	units.timed = timed
	return units
}

// timedExercises completes the answer read before the lock with the exercises
// logged since. Completion does not wait on the catalog: an exercise it cannot
// answer for counts its sets as repetitions.
func (h *CompleteWorkoutSessionHandler) timedExercises(
	ctx context.Context, session *aggregate.WorkoutSession, before *exerciseUnits,
) vo.TimedExercises {
	ids := session.WeightedExerciseIDs()
	if h.exerciseClient == nil || len(ids) == 0 {
		return nil
	}
	if before != nil && before.failed {
		// The catalog just failed; asking again would only hold the lock longer.
		return nil
	}
	timed := make(vo.TimedExercises)
	var missing []string
	for _, id := range ids {
		switch {
		case before == nil || !before.asked[id]:
			missing = append(missing, id)
		case before.timed[id]:
			timed[id] = true
		}
	}
	if len(missing) == 0 {
		return timed
	}
	found, err := h.lookupTimed(ctx, session.ID(), missing)
	if err != nil {
		return timed
	}
	for id := range found {
		timed[id] = true
	}
	return timed
}

func (h *CompleteWorkoutSessionHandler) lookupTimed(
	ctx context.Context, sessionID string, ids []string,
) (vo.TimedExercises, error) {
	ctx, cancel := context.WithTimeout(ctx, catalogLookupTimeout)
	defer cancel()
	exercises, err := h.exerciseClient.LookupExercises(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "Exercise units unavailable; counting their sets as repetitions",
			slog.String("session_id", sessionID), slog.Any("error", err))
		return nil, err
	}
	return exercises.Timed(), nil
}
