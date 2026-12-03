package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
)

func TestStartWorkoutSessionHandler(t *testing.T) {
	t.Run("missing validator fails closed", func(t *testing.T) {
		repo := &mockSessionRepo{}
		h := command.NewStartWorkoutSessionHandler(repo, nil, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if !errors.Is(err, apperror.ErrDailyPlanUnavailable) || repo.saveCalls != 0 {
			t.Fatalf("got %v and %d writes, want unavailable without a write", err, repo.saveCalls)
		}
	})
	t.Run("missing transaction fails closed", func(t *testing.T) {
		repo := &mockSessionRepo{}
		h := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{exists: true}, nil, nil)
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if !errors.Is(err, apperror.ErrTransactionFailed) || repo.saveCalls != 0 {
			t.Fatalf("got %v and %d writes, want transaction error without a write", err, repo.saveCalls)
		}
	})
	t.Run("existing running workout resumes while validation is unavailable", func(t *testing.T) {
		active, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		repo := &mockSessionRepo{activeSession: active}
		h := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{err: errors.New("offline")}, nil, &mockTxManager{})
		res, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err != nil || res.SessionID != "s1" || repo.saveCalls != 0 {
			t.Fatalf("got %+v, %v and %d writes, want original session", res, err, repo.saveCalls)
		}
	})
	t.Run("finished plan is not restarted even when coaching still allows it", func(t *testing.T) {
		existing, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		if err := existing.Complete(false, false, nil); err != nil {
			t.Fatal(err)
		}
		repo := &mockSessionRepo{planSession: existing}
		h := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{exists: true}, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if !errors.Is(err, apperror.ErrPlanAlreadyUsed) || repo.saveCalls != 0 {
			t.Fatalf("got %v and %d writes, want already used without a write", err, repo.saveCalls)
		}
	})
	for _, reason := range []string{"user_cancelled", "out-of-time", "uncomfortable", "pain: private note", ""} {
		t.Run("retry after "+reason, func(t *testing.T) {
			existing, err := aggregate.NewWorkoutSession("previous", "u1", "p1")
			if err != nil {
				t.Fatal(err)
			}
			if err := existing.Abort(reason); err != nil {
				t.Fatal(err)
			}
			repo := &mockSessionRepo{planSession: existing}
			handler := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{exists: true}, nil, &mockTxManager{})
			result, err := handler.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
			if err != nil || result.SessionID == "previous" || repo.saveCalls != 1 || existing.Status() != aggregate.StatusAborted {
				t.Fatalf("expected an independent attempt: %+v, %v, %d writes", result, err, repo.saveCalls)
			}
		})
	}
	t.Run("retry after the system stopped a stale workout", func(t *testing.T) {
		existing, err := aggregate.NewWorkoutSession("previous", "u1", "p1")
		if err != nil {
			t.Fatal(err)
		}
		existing.CheckTimeoutAndAutoAbort(time.Now().Add(241 * time.Minute))
		repo := &mockSessionRepo{planSession: existing}
		handler := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{exists: true}, nil, &mockTxManager{})
		result, err := handler.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err != nil || result.SessionID == "previous" || repo.saveCalls != 1 || existing.Status() != aggregate.StatusAnomalous {
			t.Fatalf("expected an independent attempt with the stale one kept anomalous: %+v, %v, %d writes", result, err, repo.saveCalls)
		}
	})
	t.Run("scheduled execution is started in place", func(t *testing.T) {
		existing, err := aggregate.NewScheduledWorkoutSession("s1", "u1", "p1", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		repo := &mockSessionRepo{planSession: existing}
		h := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{exists: true}, nil, &mockTxManager{})
		res, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err != nil || res.SessionID != "s1" || existing.Status() != aggregate.StatusInProgress || repo.saveCalls != 1 {
			t.Fatalf("got %+v, %v and %d writes, want scheduled s1 started", res, err, repo.saveCalls)
		}
	})
	t.Run("lock failure prevents writes", func(t *testing.T) {
		repo := &mockSessionRepo{lockErr: errors.New("lock unavailable")}
		h := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{exists: true}, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err == nil || repo.saveCalls != 0 {
			t.Fatalf("got %v and %d writes", err, repo.saveCalls)
		}
	})
	t.Run("history failure prevents writes", func(t *testing.T) {
		repo := &mockSessionRepo{historyErr: errors.New("history unavailable")}
		h := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{exists: true}, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err == nil || repo.saveCalls != 0 {
			t.Fatalf("got %v and %d writes", err, repo.saveCalls)
		}
	})
	t.Run("invalid input", func(t *testing.T) {
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{}, nil, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{})
		if !errors.Is(err, apperror.ErrInvalidInput) {
			t.Errorf("got %v, want %v", err, apperror.ErrInvalidInput)
		}
	})

	t.Run("query active session error", func(t *testing.T) {
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{findErr: errors.New("db error")}, nil, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("active session of another plan conflicts", func(t *testing.T) {
		active, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{activeSession: active}, nil, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p2"})
		if !errors.Is(err, derror.ErrActiveSessionAlreadyExists) {
			t.Errorf("got %v, want %v", err, derror.ErrActiveSessionAlreadyExists)
		}
	})

	// A reload of the live screen starts the same plan again: it resumes the
	// running session instead of locking the athlete out of it.
	t.Run("active session of the same plan resumes", func(t *testing.T) {
		active, _ := aggregate.NewWorkoutSession("s1", "u1", "p1")
		repo := &mockSessionRepo{activeSession: active}
		h := command.NewStartWorkoutSessionHandler(repo, &mockPlanClient{exists: true}, &mockOutboxWriter{}, &mockTxManager{})
		res, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err != nil || res.SessionID != "s1" {
			t.Fatalf("got %+v, %v; want session s1 resumed", res, err)
		}
	})

	t.Run("plan validation error", func(t *testing.T) {
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{}, &mockPlanClient{err: errors.New("plan error")}, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("plan not found", func(t *testing.T) {
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{}, &mockPlanClient{exists: false}, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if !errors.Is(err, apperror.ErrDailyPlanNotFound) {
			t.Errorf("got %v, want %v", err, apperror.ErrDailyPlanNotFound)
		}
	})

	t.Run("save session tx error", func(t *testing.T) {
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{saveErr: errors.New("save err")}, &mockPlanClient{exists: true}, nil, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("outbox write tx error", func(t *testing.T) {
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{}, &mockPlanClient{exists: true}, &mockOutboxWriter{err: errors.New("outbox err")}, &mockTxManager{})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("tx manager error", func(t *testing.T) {
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{}, &mockPlanClient{exists: true}, &mockOutboxWriter{}, &mockTxManager{err: errors.New("tx err")})
		_, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})

	t.Run("success", func(t *testing.T) {
		h := command.NewStartWorkoutSessionHandler(&mockSessionRepo{}, &mockPlanClient{exists: true}, &mockOutboxWriter{}, &mockTxManager{})
		res, err := h.Handle(context.Background(), command.StartWorkoutSessionCommand{UserID: "u1", PlanID: "p1"})
		if err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}
		if res.SessionID == "" || res.StartedAt == "" {
			t.Errorf("got empty result fields")
		}
	})
}
