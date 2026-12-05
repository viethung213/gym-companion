package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"golang.org/x/sync/singleflight"
)

const (
	trainingStatsTTL          = time.Minute
	trainingStatsQueryTimeout = 3 * time.Second
	trainingStatsRedisTimeout = 250 * time.Millisecond
)

type trainingStatsSnapshot struct {
	end   time.Time
	stats query.TrainingStats
}

// TrainingStatsCache shares snapshots across Core replicas, with a local fallback.
type TrainingStatsCache struct {
	reader query.TrainingStatsReader
	redis  *redis.Client
	now    func() time.Time
	reads  singleflight.Group
	mu     sync.Mutex
	local  map[int]trainingStatsSnapshot // One snapshot for each supported range.
}

var _ query.TrainingStatsReader = (*TrainingStatsCache)(nil)

func NewTrainingStatsCache(reader query.TrainingStatsReader, client *redis.Client) *TrainingStatsCache {
	if client != nil {
		client = client.WithTimeout(trainingStatsRedisTimeout)
	}
	return &TrainingStatsCache{
		reader: reader,
		redis:  client,
		now:    time.Now,
		local:  make(map[int]trainingStatsSnapshot),
	}
}

func (c *TrainingStatsCache) ReadTrainingStats(
	ctx context.Context, window query.TrainingStatsWindow,
) (query.TrainingStats, error) {
	if err := ctx.Err(); err != nil {
		return query.TrainingStats{}, err
	}
	key := "workout_execution:training_stats:v1:" + window.End.AddDate(0, 0, -1).Format(time.DateOnly) +
		":" + strconv.Itoa(window.RangeDays)

	// A canceled caller can leave without interrupting the bounded read for other callers.
	result := c.reads.DoChan(key, func() (any, error) {
		return c.load(context.WithoutCancel(ctx), key, window)
	})
	select {
	case <-ctx.Done():
		return query.TrainingStats{}, ctx.Err()
	case res := <-result:
		if res.Err != nil {
			return query.TrainingStats{}, res.Err
		}
		stats, ok := res.Val.(query.TrainingStats)
		if !ok {
			return query.TrainingStats{}, fmt.Errorf("unexpected training statistics result: %T", res.Val)
		}
		stats.TopExercises = slices.Clone(stats.TopExercises)
		stats.Days = slices.Clone(stats.Days)
		return stats, nil
	}
}

func (c *TrainingStatsCache) load(
	ctx context.Context, key string, window query.TrainingStatsWindow,
) (query.TrainingStats, error) {
	if c.redis == nil {
		if stats, ok := c.loadLocal(window); ok {
			return stats, nil
		}
	} else {
		stats, err := c.loadRedis(ctx, key, window.RangeDays)
		if err == nil {
			c.saveLocal(window, stats)
			return stats, nil
		}
		if !errors.Is(err, redis.Nil) {
			local, ok := c.loadLocal(window)
			slog.WarnContext(ctx, "training statistics cache read failed",
				"range_days", window.RangeDays, "local_hit", ok, "error", err)
			if ok {
				return local, nil
			}
		}
	}

	queryCtx, cancel := context.WithTimeout(ctx, trainingStatsQueryTimeout)
	defer cancel()
	started := time.Now()
	stats, err := c.reader.ReadTrainingStats(queryCtx, window)
	if err != nil {
		if ctxErr := queryCtx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
			err = errors.Join(ctxErr, err)
		}
		return query.TrainingStats{}, err
	}

	stats.GeneratedAt = c.now().UTC()
	slog.DebugContext(ctx, "computed training statistics",
		"range_days", window.RangeDays, "duration", time.Since(started))
	c.saveLocal(window, stats)
	if c.redis != nil {
		if err := c.saveRedis(ctx, key, stats); err != nil {
			slog.WarnContext(ctx, "training statistics cache write failed",
				"range_days", window.RangeDays, "error", err)
		}
	}
	return stats, nil
}

func (c *TrainingStatsCache) loadRedis(
	ctx context.Context, key string, rangeDays int,
) (query.TrainingStats, error) {
	data, err := c.redis.Get(ctx, key).Bytes()
	if err != nil {
		return query.TrainingStats{}, err
	}
	var stats query.TrainingStats
	if err := json.Unmarshal(data, &stats); err != nil {
		return query.TrainingStats{}, fmt.Errorf("decode training statistics: %w", err)
	}
	if stats.GeneratedAt.IsZero() || len(stats.Days) != rangeDays {
		return query.TrainingStats{}, fmt.Errorf("invalid training statistics snapshot for %d days", rangeDays)
	}
	return stats, nil
}

func (c *TrainingStatsCache) saveRedis(ctx context.Context, key string, stats query.TrainingStats) error {
	data, err := json.Marshal(stats)
	if err != nil {
		return fmt.Errorf("encode training statistics: %w", err)
	}
	return c.redis.Set(ctx, key, data, trainingStatsTTL).Err()
}

func (c *TrainingStatsCache) loadLocal(window query.TrainingStatsWindow) (query.TrainingStats, bool) {
	c.mu.Lock()
	snapshot := c.local[window.RangeDays]
	c.mu.Unlock()
	if !snapshot.end.Equal(window.End) || !c.now().Before(snapshot.stats.GeneratedAt.Add(trainingStatsTTL)) {
		return query.TrainingStats{}, false
	}
	return snapshot.stats, true
}

func (c *TrainingStatsCache) saveLocal(window query.TrainingStatsWindow, stats query.TrainingStats) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if current := c.local[window.RangeDays]; !current.end.After(window.End) {
		c.local[window.RangeDays] = trainingStatsSnapshot{end: window.End, stats: stats}
	}
}
