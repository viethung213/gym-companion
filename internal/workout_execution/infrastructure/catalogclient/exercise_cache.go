package catalogclient

import (
	"sync"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

// exerciseCache keeps catalog answers for a while: an exercise's unit and
// muscle rarely change, and every completed session asks about the same few.
type exerciseCache struct {
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries map[string]cachedExercise
}

type cachedExercise struct {
	exercise  vo.CatalogExercise
	expiresAt time.Time
}

func newExerciseCache(ttl time.Duration, now func() time.Time) *exerciseCache {
	return &exerciseCache{ttl: ttl, now: now, entries: make(map[string]cachedExercise)}
}

// split returns the cached exercises among ids and the ids still to ask for.
func (c *exerciseCache) split(ids []string) (vo.CatalogExercises, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	found := make(vo.CatalogExercises, len(ids))
	var missing []string
	for _, id := range ids {
		entry, ok := c.entries[id]
		if ok && now.Before(entry.expiresAt) {
			found[id] = entry.exercise
			continue
		}
		if ok {
			delete(c.entries, id)
		}
		missing = append(missing, id)
	}
	return found, missing
}

// store caches exercises the catalog returned. Ids it did not return are not
// cached, so an exercise created later is found on the next lookup.
func (c *exerciseCache) store(exercises vo.CatalogExercises) {
	c.mu.Lock()
	defer c.mu.Unlock()
	expiresAt := c.now().Add(c.ttl)
	for id, exercise := range exercises {
		c.entries[id] = cachedExercise{exercise: exercise, expiresAt: expiresAt}
	}
}
