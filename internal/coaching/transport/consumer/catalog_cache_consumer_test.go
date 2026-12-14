package consumer

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/adapters"
)

type countingInvalidator struct{ calls atomic.Int32 }

func (c *countingInvalidator) Invalidate() { c.calls.Add(1) }

func exerciseEvent(eventType string) []byte {
	return []byte(`{"specversion":"1.0","id":"evt-1","source":"services/exercise-service","type":"` +
		eventType + `","data":{"exerciseId":"ex-1"}}`)
}

func TestCatalogCacheConsumer_InvalidatesOnEveryCatalogChange(t *testing.T) {
	for _, eventType := range []string{
		"contracts.supporting.exercise.v1.exerciseCreated",
		"contracts.supporting.exercise.v1.exerciseApproved",
		"contracts.supporting.exercise.v1.exerciseArchived",
		"contracts.supporting.exercise.v1.exerciseRestored",
	} {
		t.Run(eventType, func(t *testing.T) {
			cache := &countingInvalidator{}
			c := NewCatalogCacheConsumer(nil, cache)

			if err := c.HandleMessage(context.Background(), exerciseEvent(eventType)); err != nil {
				t.Fatalf("handle: %v", err)
			}
			if got := cache.calls.Load(); got != 1 {
				t.Errorf("Invalidate called %d times, want 1", got)
			}
		})
	}
}

func TestCatalogCacheConsumer_IgnoresUnrelatedEvents(t *testing.T) {
	cache := &countingInvalidator{}
	c := NewCatalogCacheConsumer(nil, cache)

	if err := c.HandleMessage(context.Background(), exerciseEvent("contracts.core.workout_execution.v1.sessionCompleted")); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if got := cache.calls.Load(); got != 0 {
		t.Errorf("Invalidate called %d times, want 0", got)
	}
}

func TestCatalogCacheConsumer_InvalidatesOnUnreadableMessage(t *testing.T) {
	cache := &countingInvalidator{}
	c := NewCatalogCacheConsumer(nil, cache)

	// A stale catalog costs more than one extra refetch, so an unreadable message still clears it.
	if err := c.HandleMessage(context.Background(), []byte("not json")); err != nil {
		t.Errorf("an unreadable message must not be retried or sent to the DLQ: %v", err)
	}
	if got := cache.calls.Load(); got != 1 {
		t.Errorf("Invalidate called %d times, want 1", got)
	}
}

func TestCatalogCacheConsumer_NextReadSeesTheEdit(t *testing.T) {
	name := "Squat"
	var fetches atomic.Int32
	next := &listerFunc{fn: func(context.Context) ([]port.Exercise, error) {
		fetches.Add(1)
		return []port.Exercise{{ExerciseID: "ex-1", Name: name}}, nil
	}}
	cache := adapters.NewCachedCatalogReader(next, time.Hour)
	c := NewCatalogCacheConsumer(nil, cache)

	if _, err := cache.ListAll(context.Background()); err != nil {
		t.Fatalf("warm cache: %v", err)
	}
	name = "Back Squat" // the catalog changes, e.g. an exercise is archived and another approved
	if err := c.HandleMessage(context.Background(), exerciseEvent("contracts.supporting.exercise.v1.exerciseArchived")); err != nil {
		t.Fatalf("handle: %v", err)
	}
	got, err := cache.ListAll(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	if got[0].Name != "Back Squat" || fetches.Load() != 2 {
		t.Errorf("got %q after %d fetches, want the renamed exercise from a second fetch", got[0].Name, fetches.Load())
	}
}

func TestCatalogCacheGroupID_IsPerInstance(t *testing.T) {
	a, b := CatalogCacheGroupID("pod-a"), CatalogCacheGroupID("pod-b")
	if a == b {
		t.Errorf("two instances share group %q; only one of them would see each event", a)
	}
	if a != "coaching-catalog-cache-pod-a" {
		t.Errorf("got group %q, want coaching-catalog-cache-pod-a", a)
	}
	if CatalogCacheGroupID("") == CatalogCacheGroupID("") {
		t.Error("without a hostname each instance still needs its own group")
	}
}

func TestConsumerManager_WithCatalogCache_SkipsWithoutKafkaOrCache(t *testing.T) {
	mgr := &ConsumerManager{}

	if got := mgr.WithCatalogCache(nil, &countingInvalidator{}); got.catalogConsumer != nil {
		t.Error("no Kafka registry, yet a catalog consumer was created")
	}
	if got := mgr.WithCatalogCache(nil, nil); got.catalogConsumer != nil {
		t.Error("no cache, yet a catalog consumer was created")
	}
	var none *ConsumerManager
	if got := none.WithCatalogCache(nil, &countingInvalidator{}); got != nil {
		t.Error("a nil manager must stay nil")
	}
}

type listerFunc struct {
	port.ExerciseCatalogReader
	fn func(context.Context) ([]port.Exercise, error)
}

func (l *listerFunc) ListAll(ctx context.Context) ([]port.Exercise, error) { return l.fn(ctx) }
