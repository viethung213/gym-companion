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
	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/persistence"
)

type soloStartRule struct{}

func (soloStartRule) GetRule(context.Context, string) (*vo.ExerciseMotionRule, error) {
	return &vo.ExerciseMotionRule{
		ExerciseID: "squat", ChallengeType: vo.ChallengeTypeReps,
		PhaseDetection: &vo.PhaseDetectionConfig{Metric: "knee_angle"},
	}, nil
}

type concurrentSoloRepository struct {
	*persistence.PostgresWorkoutSessionRepository
	arrivals atomic.Int32
	gate     chan struct{}
}

func (r *concurrentSoloRepository) FindActiveSessionByUserID(
	ctx context.Context, userID string,
) (*aggregate.WorkoutSession, error) {
	session, err := r.PostgresWorkoutSessionRepository.FindActiveSessionByUserID(ctx, userID)
	if r.arrivals.Add(1) == 2 {
		close(r.gate)
	}
	select {
	case <-r.gate:
		return session, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSoloStart_ConcurrentPlansPreserveOneWorkout(t *testing.T) {
	db, userID, _ := startTestDB(t)
	repo := persistence.NewPostgresWorkoutSessionRepository(db)
	concurrent := &concurrentSoloRepository{
		PostgresWorkoutSessionRepository: repo,
		gate:                             make(chan struct{}),
	}
	tracker := command.NewSoloTrackingService(soloStartRule{}, nil, nil, nil, concurrent,
		persistence.NewSQLTransactionManager(db))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var results [2]error
	var group sync.WaitGroup
	for i := range results {
		group.Go(func() {
			_, _, results[i] = tracker.InitializeSession(ctx, uuid.NewString(), userID,
				"squat", vo.ChallengeTypeReps, 300, uuid.NewString())
		})
	}
	group.Wait()
	successes := 0
	for _, err := range results {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, derror.ErrActiveSessionAlreadyExists) {
			t.Fatalf("got %v; want active-session conflict", err)
		}
	}
	if successes != 1 {
		t.Fatalf("got %d successful starts; want 1", successes)
	}
	active, err := repo.FindActiveSessionByUserID(ctx, userID)
	if err != nil || active == nil {
		t.Fatalf("active workout missing: %v", err)
	}
	tracker = command.NewSoloTrackingService(soloStartRule{}, nil, nil, nil, repo,
		persistence.NewSQLTransactionManager(db))
	_, _, err = tracker.InitializeSession(ctx, uuid.NewString(), userID,
		"squat", vo.ChallengeTypeReps, 300, uuid.NewString())
	if !errors.Is(err, derror.ErrActiveSessionAlreadyExists) {
		t.Fatalf("got %v; want existing workout preserved", err)
	}
	var count int64
	if err := db.Model(&persistence.WorkoutSessionModel{}).
		Where("user_id = ?", userID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("got %d workouts; want only the original winner", count)
	}
}
