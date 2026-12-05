package cache

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
)

type trainingStatsReaderFunc func(context.Context, query.TrainingStatsWindow) (query.TrainingStats, error)

func (f trainingStatsReaderFunc) ReadTrainingStats(
	ctx context.Context, window query.TrainingStatsWindow,
) (query.TrainingStats, error) {
	return f(ctx, window)
}

func TestTrainingStatsRedisTTLAndWindowKeys(t *testing.T) {
	server, client := trainingStatsTestRedis(t)
	now := time.Date(2026, 12, 3, 23, 59, 50, 0, time.UTC)
	calls := 0
	reader := trainingStatsReaderFunc(func(_ context.Context, window query.TrainingStatsWindow) (query.TrainingStats, error) {
		calls++
		return emptyTrainingStats(window), nil
	})
	cache := NewTrainingStatsCache(reader, client)
	cache.now = func() time.Time { return now }
	otherCore := NewTrainingStatsCache(reader, client)
	otherCore.now = cache.now
	window := statsTestWindow(now, 7)
	first, err := cache.ReadTrainingStats(t.Context(), window)
	if err != nil {
		t.Fatal(err)
	}
	if !first.GeneratedAt.Equal(now) {
		t.Fatalf("first generated_at = %v, want %v", first.GeneratedAt, now)
	}
	first.Days[0].Date = "mutated"

	now = now.Add(5 * time.Second)
	stored, err := otherCore.ReadTrainingStats(t.Context(), window)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !stored.GeneratedAt.Equal(first.GeneratedAt) || stored.Days[0].Date == "mutated" {
		t.Fatalf("shared hit: DB calls = %d, snapshot = %+v", calls, stored)
	}
	if _, err := cache.ReadTrainingStats(t.Context(), statsTestWindow(now, 30)); err != nil {
		t.Fatal(err)
	}
	now = now.Add(5 * time.Second)
	next, err := cache.ReadTrainingStats(t.Context(), statsTestWindow(now, 7))
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 || !next.GeneratedAt.Equal(now) || next.Days[0].Date == stored.Days[0].Date {
		t.Fatalf("window isolation: DB calls = %d, snapshot = %+v", calls, next)
	}

	server.FastForward(59 * time.Second)
	now = now.Add(49 * time.Second)
	if _, err := cache.ReadTrainingStats(t.Context(), window); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("before expiry DB calls = %d, want 3", calls)
	}
	server.FastForward(time.Second)
	now = now.Add(time.Second)
	reloaded, err := cache.ReadTrainingStats(t.Context(), window)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 4 || !reloaded.GeneratedAt.Equal(now) {
		t.Fatalf("expired hit: DB calls = %d, generated_at = %v, want %v", calls, reloaded.GeneratedAt, now)
	}
}

func TestTrainingStatsRedisFailureFallsBackWithoutCachingDBError(t *testing.T) {
	server, client := trainingStatsTestRedis(t)
	now := time.Date(2026, 12, 3, 23, 59, 50, 0, time.UTC)
	dbErr := errors.New("database unavailable")
	var readerErr error
	calls := 0
	reader := trainingStatsReaderFunc(func(_ context.Context, window query.TrainingStatsWindow) (query.TrainingStats, error) {
		calls++
		return emptyTrainingStats(window), readerErr
	})
	cache := NewTrainingStatsCache(reader, client)
	cache.now = func() time.Time { return now }
	window := statsTestWindow(now, 7)
	first, err := cache.ReadTrainingStats(t.Context(), window)
	if err != nil {
		t.Fatal(err)
	}

	otherCore := NewTrainingStatsCache(reader, client)
	otherCore.now = cache.now
	if _, err := otherCore.ReadTrainingStats(t.Context(), window); err != nil {
		t.Fatal(err)
	}
	server.SetError("ERR Redis unavailable")
	readerErr = dbErr
	cached, err := otherCore.ReadTrainingStats(t.Context(), window)
	if err != nil || calls != 1 || !cached.GeneratedAt.Equal(first.GeneratedAt) {
		t.Fatalf("Redis outage using shared snapshot: DB calls = %d, got %+v, error = %v", calls, cached, err)
	}

	now = now.Add(10 * time.Second)
	next := statsTestWindow(now, 7)
	if _, err := otherCore.ReadTrainingStats(t.Context(), next); !errors.Is(err, dbErr) {
		t.Fatalf("new day: error = %v, want %v", err, dbErr)
	}
	now = now.Add(50 * time.Second)
	if _, err := otherCore.ReadTrainingStats(t.Context(), window); !errors.Is(err, dbErr) {
		t.Fatalf("expired fallback: error = %v, want %v", err, dbErr)
	}
	readerErr = nil
	reloaded, err := otherCore.ReadTrainingStats(t.Context(), next)
	if err != nil || calls != 4 || !reloaded.GeneratedAt.Equal(now) {
		t.Fatalf("retry during Redis outage: DB calls = %d, got %+v, error = %v", calls, reloaded, err)
	}
	if _, err := otherCore.ReadTrainingStats(t.Context(), next); err != nil || calls != 4 {
		t.Fatalf("retry populated local fallback: DB calls = %d, error = %v", calls, err)
	}
	server.SetError("")
	if _, err := otherCore.ReadTrainingStats(t.Context(), next); err != nil || calls != 5 {
		t.Fatalf("after Redis recovery: DB calls = %d, error = %v", calls, err)
	}
}

func TestTrainingStatsCoalescesConcurrentReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		window := statsTestWindow(time.Now(), 7)
		started := make(chan struct{})
		release := make(chan struct{})
		calls := 0
		cache := NewTrainingStatsCache(trainingStatsReaderFunc(func(_ context.Context, window query.TrainingStatsWindow) (query.TrainingStats, error) {
			calls++
			if calls == 1 {
				close(started)
			}
			<-release
			return emptyTrainingStats(window), nil
		}), nil)

		leaderCtx, cancelLeader := context.WithCancel(t.Context())
		defer cancelLeader()
		leader := make(chan error, 1)
		go func() {
			_, err := cache.ReadTrainingStats(leaderCtx, window)
			leader <- err
		}()
		synctest.Wait()
		select {
		case <-started:
		default:
			t.Fatal("cache did not start reading from DB")
		}
		const waiterCount = 10
		waiters := make(chan error)
		for range waiterCount {
			go func() {
				_, err := cache.ReadTrainingStats(t.Context(), window)
				waiters <- err
			}()
		}
		synctest.Wait()
		cancelLeader()
		if err := <-leader; !errors.Is(err, context.Canceled) {
			t.Errorf("leader error = %v, want context canceled", err)
		}
		close(release)
		for range waiterCount {
			if err := <-waiters; err != nil {
				t.Error(err)
			}
		}
		if calls != 1 {
			t.Errorf("DB calls = %d, want 1", calls)
		}
	})
}

func TestTrainingStatsDatabaseDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dbErr := errors.New("statement canceled")
		cache := NewTrainingStatsCache(trainingStatsReaderFunc(func(ctx context.Context, _ query.TrainingStatsWindow) (query.TrainingStats, error) {
			<-ctx.Done()
			return query.TrainingStats{}, dbErr
		}), nil)

		start := time.Now()
		_, err := cache.ReadTrainingStats(t.Context(), statsTestWindow(start, 7))
		if !errors.Is(err, dbErr) || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want DB cause and deadline exceeded", err)
		}
		if got := time.Since(start); got != 3*time.Second {
			t.Errorf("elapsed = %v, want 3s", got)
		}
	})
}

func trainingStatsTestRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	return server, client
}

func statsTestWindow(now time.Time, rangeDays int) query.TrainingStatsWindow {
	today := now.Truncate(24 * time.Hour)
	return query.TrainingStatsWindow{
		Start: today.AddDate(0, 0, 1-rangeDays), End: today.AddDate(0, 0, 1), RangeDays: rangeDays,
	}
}

func emptyTrainingStats(window query.TrainingStatsWindow) query.TrainingStats {
	days := make([]query.TrainingDayStats, window.RangeDays)
	for i := range days {
		days[i].Date = window.Start.AddDate(0, 0, i).Format(time.DateOnly)
	}
	return query.TrainingStats{Days: days}
}
