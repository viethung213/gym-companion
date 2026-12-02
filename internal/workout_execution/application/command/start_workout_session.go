package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
)

// StartWorkoutSessionCommand contains parameters to start an ad-hoc session.
type StartWorkoutSessionCommand struct {
	UserID string
	PlanID string
}

// StartWorkoutSessionResult returns result of starting a session.
type StartWorkoutSessionResult struct {
	SessionID string
	StartedAt string
}

// StartWorkoutSessionHandler handles initiating an ad-hoc workout session.
type StartWorkoutSessionHandler struct {
	sessionRepo   port.WorkoutStartRepository
	planClient    port.DailyWorkoutPlanClient
	eventRecorder port.EventRecorder
	txManager     port.TxManager
}

// NewStartWorkoutSessionHandler constructs the command handler.
func NewStartWorkoutSessionHandler(
	sessionRepo port.WorkoutStartRepository,
	planClient port.DailyWorkoutPlanClient,
	eventRecorder port.EventRecorder,
	txManager port.TxManager,
) *StartWorkoutSessionHandler {
	return &StartWorkoutSessionHandler{
		sessionRepo:   sessionRepo,
		planClient:    planClient,
		eventRecorder: eventRecorder,
		txManager:     txManager,
	}
}

// Handle executes the StartWorkoutSession command.
func (h *StartWorkoutSessionHandler) Handle(
	ctx context.Context,
	cmd StartWorkoutSessionCommand,
) (*StartWorkoutSessionResult, error) {
	if cmd.UserID == "" || cmd.PlanID == "" {
		return nil, apperror.ErrInvalidInput
	}

	active, err := h.sessionRepo.FindActiveSessionByUserID(ctx, cmd.UserID)
	if err != nil {
		return nil, fmt.Errorf("query active workout: %w", err)
	}
	if active != nil {
		if active.PlanID() != cmd.PlanID {
			return nil, derror.ErrActiveSessionAlreadyExists
		}
		return startedSessionResult(active), nil
	}
	if h.planClient == nil {
		return nil, apperror.ErrDailyPlanUnavailable
	}
	if h.txManager == nil {
		return nil, apperror.ErrTransactionFailed
	}
	planStatus, planErr := h.planClient.GetPlanStartStatus(ctx, cmd.UserID, cmd.PlanID)
	if planErr != nil {
		return nil, fmt.Errorf("%w: %w", apperror.ErrDailyPlanUnavailable, planErr)
	}
	if planStatus == port.PlanCannotStart {
		return nil, apperror.ErrDailyPlanNotFound
	}

	sessionID := uuid.NewString()
	session, err := aggregate.NewWorkoutSession(sessionID, cmd.UserID, cmd.PlanID)
	if err != nil {
		return nil, err
	}

	saveFunc := func(txCtx context.Context) error {
		if err := h.sessionRepo.LockUserStart(txCtx, cmd.UserID); err != nil {
			return fmt.Errorf("lock workout start: %w", err)
		}
		activeSession, err := h.sessionRepo.FindActiveSessionByUserID(txCtx, cmd.UserID)
		if err != nil {
			return fmt.Errorf("failed to query active sessions: %w", err)
		}
		if activeSession != nil {
			// Re-opening the workout already running (a reload, a second tab)
			// resumes it; only a different plan is a conflict.
			if activeSession.PlanID() == cmd.PlanID {
				session = activeSession
				return nil
			}
			return derror.ErrActiveSessionAlreadyExists
		}
		history, err := h.sessionRepo.FindPlanStartHistory(txCtx, cmd.UserID, cmd.PlanID)
		if err != nil {
			return fmt.Errorf("query workout plan history: %w", err)
		}
		var scheduled *aggregate.WorkoutSession
		retryAllowed := false
		for _, previous := range history {
			switch {
			case previous.CanRetryPlan():
				retryAllowed = true
			case previous.Status() == aggregate.StatusScheduled:
				if scheduled == nil {
					scheduled = previous
				}
			default:
				return apperror.ErrPlanAlreadyUsed
			}
		}
		if planStatus == port.PlanAborted && !retryAllowed {
			return apperror.ErrPlanAlreadyUsed
		}
		if scheduled != nil {
			if err := scheduled.Start(); err != nil {
				return err
			}
			session = scheduled
		}

		if err := h.sessionRepo.Save(txCtx, session); err != nil {
			return err
		}
		events := session.PopEvents()
		if len(events) > 0 && h.eventRecorder != nil {
			if err := h.eventRecorder.RecordEvents(txCtx, events); err != nil {
				return err
			}
		}
		return nil
	}

	if err := h.txManager.WithTransaction(ctx, saveFunc); err != nil {
		return nil, fmt.Errorf("start workout transaction: %w", err)
	}
	return startedSessionResult(session), nil
}

func startedSessionResult(session *aggregate.WorkoutSession) *StartWorkoutSessionResult {
	var startedAtStr string
	if session.StartedAt() != nil {
		startedAtStr = session.StartedAt().Format("2006-01-02T15:04:05Z07:00")
	}

	return &StartWorkoutSessionResult{
		SessionID: session.ID(),
		StartedAt: startedAtStr,
	}
}
