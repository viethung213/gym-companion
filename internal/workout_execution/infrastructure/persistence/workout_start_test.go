//go:build integration

package persistence_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	workoutevent "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/event"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/persistence"
	"gorm.io/gorm"
)

type startPlanValidator struct {
	arrivals atomic.Int32
	gate     chan struct{}
	status   port.PlanStartStatus
}

func (v *startPlanValidator) GetPlanStartStatus(ctx context.Context, _, _ string) (port.PlanStartStatus, error) {
	status := v.status
	if status == port.PlanCannotStart {
		status = port.PlanPending
	}
	if v.gate == nil {
		return status, nil
	}
	if v.arrivals.Add(1) == 2 {
		close(v.gate)
	}
	select {
	case <-v.gate:
		return status, nil
	case <-ctx.Done():
		return port.PlanCannotStart, ctx.Err()
	}
}

type failingStartRecorder struct{}

func (failingStartRecorder) RecordEvents(context.Context, []any) error {
	return errors.New("synthetic outbox failure")
}

func startTestDB(t *testing.T) (*gorm.DB, string, string) {
	t.Helper()
	db := getTestDB(t)
	userID, planID := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		if err := db.Exec("DELETE FROM workout_execution.workout_sessions WHERE user_id = ?", userID).Error; err != nil {
			t.Error(err)
		}
		if err := db.Exec("DELETE FROM workout_execution.outbox WHERE partition_key = ?", userID).Error; err != nil {
			t.Error(err)
		}
	})
	return db, userID, planID
}

func assertStartRows(t *testing.T, db *gorm.DB, userID string, want int64) {
	t.Helper()
	for _, table := range []struct{ name, field string }{
		{"workout_execution.workout_sessions", "user_id"},
		{"workout_execution.outbox", "partition_key"},
	} {
		var got int64
		if err := db.Table(table.name).Where(table.field+" = ?", userID).Count(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("got %d rows in %s, want %d", got, table.name, want)
		}
	}
}

func TestWorkoutStart_ConcurrentRequests(t *testing.T) {
	for _, differentPlans := range []bool{false, true} {
		name := "same plan resumes one execution"
		if differentPlans {
			name = "different plans keep one active execution"
		}
		t.Run(name, func(t *testing.T) {
			db, userID, planID := startTestDB(t)
			repo := persistence.NewPostgresWorkoutSessionRepository(db)
			validator := &startPlanValidator{gate: make(chan struct{})}
			recorder := workoutevent.NewOutboxWriter(persistence.NewPostgresOutboxRepository(db))
			handler := command.NewStartWorkoutSessionHandler(repo, validator, recorder, persistence.NewSQLTransactionManager(db))
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			var results [2]struct {
				result *command.StartWorkoutSessionResult
				err    error
			}
			var group sync.WaitGroup
			for i := range results {
				index := i
				requestedPlan := planID
				if differentPlans && i == 1 {
					requestedPlan = uuid.NewString()
				}
				group.Go(func() {
					results[index].result, results[index].err = handler.Handle(ctx, command.StartWorkoutSessionCommand{UserID: userID, PlanID: requestedPlan})
				})
			}
			group.Wait()
			if !differentPlans {
				if results[0].err != nil || results[1].err != nil {
					t.Fatalf("got start errors %v, %v", results[0].err, results[1].err)
				}
				if results[0].result.SessionID != results[1].result.SessionID {
					t.Fatal("concurrent starts returned different executions")
				}
			} else {
				successes := 0
				for _, result := range results {
					if result.err == nil {
						successes++
						continue
					}
					if !errors.Is(result.err, derror.ErrActiveSessionAlreadyExists) {
						t.Fatalf("got %v, want active session conflict", result.err)
					}
				}
				if successes != 1 {
					t.Fatalf("got %d successful starts, want 1", successes)
				}
			}
			assertStartRows(t, db, userID, 1)
		})
	}
}

func TestWorkoutStart_ConcurrentRetryRetainsAbortedHistory(t *testing.T) {
	db, userID, planID := startTestDB(t)
	repo := persistence.NewPostgresWorkoutSessionRepository(db)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	previous, err := aggregate.NewWorkoutSession(uuid.NewString(), userID, planID)
	if err != nil {
		t.Fatal(err)
	}
	if err := previous.Abort("user_cancelled"); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, previous); err != nil {
		t.Fatal(err)
	}
	validator := &startPlanValidator{gate: make(chan struct{}), status: port.PlanAborted}
	handler := command.NewStartWorkoutSessionHandler(repo, validator, nil, persistence.NewSQLTransactionManager(db))
	results := make(chan string, 2)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			result, err := handler.Handle(ctx, command.StartWorkoutSessionCommand{UserID: userID, PlanID: planID})
			if err != nil {
				errs <- err
				return
			}
			results <- result.SessionID
		}()
	}
	var currentID string
	for range 2 {
		select {
		case id := <-results:
			if id == previous.ID() || (currentID != "" && currentID != id) {
				t.Fatalf("unexpected session for retry: %q (prior retry %q)", id, currentID)
			}
			currentID = id
		case err := <-errs:
			t.Fatal(err)
		}
	}
	history, err := repo.FindPlanStartHistory(ctx, userID, planID)
	if err != nil || len(history) != 2 || !aggregate.SummarizePlanHistory(history).Aborted {
		t.Fatalf("expected both attempts, including the cancelled one: %v, %v", history, err)
	}
}

func TestWorkoutStart_FinishedPlanCannotBeRecreated(t *testing.T) {
	db, userID, planID := startTestDB(t)
	repo := persistence.NewPostgresWorkoutSessionRepository(db)
	recorder := workoutevent.NewOutboxWriter(persistence.NewPostgresOutboxRepository(db))
	handler := command.NewStartWorkoutSessionHandler(repo, &startPlanValidator{}, recorder, persistence.NewSQLTransactionManager(db))
	ctx := t.Context()
	result, err := handler.Handle(ctx, command.StartWorkoutSessionCommand{UserID: userID, PlanID: planID})
	if err != nil {
		t.Fatal(err)
	}
	session, err := repo.FindByID(ctx, result.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Complete(false, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, session); err != nil {
		t.Fatal(err)
	}
	_, err = handler.Handle(ctx, command.StartWorkoutSessionCommand{UserID: userID, PlanID: planID})
	if !errors.Is(err, apperror.ErrPlanAlreadyUsed) {
		t.Fatalf("got %v, want finished-plan rejection", err)
	}
	assertStartRows(t, db, userID, 1)
}

func TestWorkoutStart_ScheduledExecutionIsReused(t *testing.T) {
	db, userID, planID := startTestDB(t)
	repo := persistence.NewPostgresWorkoutSessionRepository(db)
	ctx := t.Context()
	existing, err := aggregate.NewScheduledWorkoutSession(uuid.NewString(), userID, planID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, existing); err != nil {
		t.Fatal(err)
	}
	recorder := workoutevent.NewOutboxWriter(persistence.NewPostgresOutboxRepository(db))
	handler := command.NewStartWorkoutSessionHandler(repo, &startPlanValidator{}, recorder, persistence.NewSQLTransactionManager(db))
	result, err := handler.Handle(ctx, command.StartWorkoutSessionCommand{UserID: userID, PlanID: planID})
	if err != nil || result.SessionID != existing.ID() {
		t.Fatalf("got %+v, %v; want scheduled execution %s", result, err, existing.ID())
	}
	assertStartRows(t, db, userID, 1)
}

func TestWorkoutStart_RollbackReleasesLockAndPreservesAtomicOutbox(t *testing.T) {
	db, userID, planID := startTestDB(t)
	repo := persistence.NewPostgresWorkoutSessionRepository(db)
	tx := persistence.NewSQLTransactionManager(db)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	handler := command.NewStartWorkoutSessionHandler(repo, &startPlanValidator{}, failingStartRecorder{}, tx)
	_, err := handler.Handle(ctx, command.StartWorkoutSessionCommand{UserID: userID, PlanID: planID})
	if err == nil {
		t.Fatal("expected synthetic outbox failure")
	}
	assertStartRows(t, db, userID, 0)
	recorder := workoutevent.NewOutboxWriter(persistence.NewPostgresOutboxRepository(db))
	handler = command.NewStartWorkoutSessionHandler(repo, &startPlanValidator{}, recorder, tx)
	if _, err := handler.Handle(ctx, command.StartWorkoutSessionCommand{UserID: userID, PlanID: planID}); err != nil {
		t.Fatal(err)
	}
	assertStartRows(t, db, userID, 1)
}

func TestWorkoutStart_LockRequiresTransaction(t *testing.T) {
	db, userID, _ := startTestDB(t)
	repo := persistence.NewPostgresWorkoutSessionRepository(db)
	if err := repo.LockUserStart(t.Context(), userID); err == nil {
		t.Fatal("expected a missing transaction error")
	}
}
