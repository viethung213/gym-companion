package adapters_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/adapters"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

// fakeLister counts ListAll calls and serves whatever its fn returns.
type fakeLister struct {
	port.ExerciseCatalogReader
	calls atomic.Int32
	fn    func(ctx context.Context) ([]port.Exercise, error)
}

func (f *fakeLister) ListAll(ctx context.Context) ([]port.Exercise, error) {
	f.calls.Add(1)
	return f.fn(ctx)
}

func exercisesNamed(names ...string) []port.Exercise {
	out := make([]port.Exercise, len(names))
	for i, n := range names {
		out[i] = port.Exercise{ExerciseID: n, Name: n}
	}
	return out
}

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newCache(next *fakeLister, clock *fakeClock) *adapters.CachedCatalogReader {
	return adapters.NewCachedCatalogReader(next, 15*time.Minute, adapters.WithCatalogClock(clock.now))
}

func TestCachedCatalogReader_ServesFreshCatalogWithoutRefetching(t *testing.T) {
	next := &fakeLister{fn: func(context.Context) ([]port.Exercise, error) { return exercisesNamed("squat"), nil }}
	clock := &fakeClock{t: time.Unix(0, 0)}
	cache := newCache(next, clock)

	for range 3 {
		got, err := cache.ListAll(context.Background())
		require.NoError(t, err)
		require.Len(t, got, 1)
		clock.advance(time.Minute)
	}

	assert.Equal(t, int32(1), next.calls.Load())
}

func TestCachedCatalogReader_RefetchesAfterTTL(t *testing.T) {
	next := &fakeLister{fn: func(context.Context) ([]port.Exercise, error) { return exercisesNamed("squat"), nil }}
	clock := &fakeClock{t: time.Unix(0, 0)}
	cache := newCache(next, clock)

	_, _ = cache.ListAll(context.Background())
	clock.advance(15*time.Minute + time.Second)
	_, err := cache.ListAll(context.Background())

	require.NoError(t, err)
	assert.Equal(t, int32(2), next.calls.Load())
}

func TestCachedCatalogReader_ConcurrentCallersShareOneFetch(t *testing.T) {
	release := make(chan struct{})
	next := &fakeLister{fn: func(context.Context) ([]port.Exercise, error) {
		<-release
		return exercisesNamed("squat", "bench"), nil
	}}
	cache := newCache(next, &fakeClock{t: time.Unix(0, 0)})

	const callers = 20
	var wg sync.WaitGroup
	results := make([]int, callers)
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := cache.ListAll(context.Background())
			if err == nil {
				results[i] = len(got)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond) // let every caller join the in-flight fetch
	close(release)
	wg.Wait()

	assert.Equal(t, int32(1), next.calls.Load(), "one fetch serves every waiting caller")
	for i, n := range results {
		assert.Equal(t, 2, n, "caller %d", i)
	}
}

func TestCachedCatalogReader_KeepsOneCatalogPerLocale(t *testing.T) {
	next := &fakeLister{fn: func(ctx context.Context) ([]port.Exercise, error) {
		if i18n.FromContext(ctx) == i18n.LocaleVI {
			return exercisesNamed("Gánh đùi"), nil
		}
		return exercisesNamed("Squat"), nil
	}}
	cache := newCache(next, &fakeClock{t: time.Unix(0, 0)})

	vi, err := cache.ListAll(i18n.WithLocale(context.Background(), i18n.LocaleVI))
	require.NoError(t, err)
	en, err := cache.ListAll(i18n.WithLocale(context.Background(), i18n.LocaleEN))
	require.NoError(t, err)

	assert.Equal(t, "Gánh đùi", vi[0].Name)
	assert.Equal(t, "Squat", en[0].Name)
}

func TestCachedCatalogReader_ServesStaleCatalogWhenRefreshFails(t *testing.T) {
	fail := false
	next := &fakeLister{fn: func(context.Context) ([]port.Exercise, error) {
		if fail {
			return nil, errors.New("exercise service down")
		}
		return exercisesNamed("squat"), nil
	}}
	clock := &fakeClock{t: time.Unix(0, 0)}
	cache := newCache(next, clock)

	_, err := cache.ListAll(context.Background())
	require.NoError(t, err)
	fail = true
	clock.advance(time.Hour)

	got, err := cache.ListAll(context.Background())

	require.NoError(t, err, "a stale catalog beats failing the coaching run")
	assert.Len(t, got, 1)
}

func TestCachedCatalogReader_ReturnsErrorWithoutAnyCatalog(t *testing.T) {
	next := &fakeLister{fn: func(context.Context) ([]port.Exercise, error) {
		return nil, errors.New("exercise service down")
	}}
	cache := newCache(next, &fakeClock{t: time.Unix(0, 0)})

	_, err := cache.ListAll(context.Background())

	require.Error(t, err)
}

func TestCachedCatalogReader_DoesNotCacheEmptyCatalog(t *testing.T) {
	var served atomic.Int32
	next := &fakeLister{fn: func(context.Context) ([]port.Exercise, error) {
		if served.Add(1) == 1 {
			return nil, nil
		}
		return exercisesNamed("squat"), nil
	}}
	cache := newCache(next, &fakeClock{t: time.Unix(0, 0)})

	first, err := cache.ListAll(context.Background())
	require.NoError(t, err)
	second, err := cache.ListAll(context.Background())
	require.NoError(t, err)

	assert.Empty(t, first)
	assert.Len(t, second, 1, "an empty read is retried instead of pinned for the TTL")
}

func TestCachedCatalogReader_FetchOutlivesCancelledCaller(t *testing.T) {
	release := make(chan struct{})
	var fetchErr atomic.Value
	next := &fakeLister{fn: func(ctx context.Context) ([]port.Exercise, error) {
		<-release
		if ctx.Err() != nil {
			fetchErr.Store(ctx.Err())
			return nil, ctx.Err()
		}
		return exercisesNamed("squat"), nil
	}}
	cache := newCache(next, &fakeClock{t: time.Unix(0, 0)})

	firstCtx, cancel := context.WithCancel(context.Background())
	go func() { _, _ = cache.ListAll(firstCtx) }()
	time.Sleep(20 * time.Millisecond)

	done := make(chan []port.Exercise)
	go func() {
		got, _ := cache.ListAll(context.Background())
		done <- got
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	close(release)

	assert.Len(t, <-done, 1, "the second caller still gets the catalog")
	assert.Nil(t, fetchErr.Load(), "the shared fetch ignores the first caller's cancel")
}

func TestCachedCatalogReader_CallerCannotCorruptCache(t *testing.T) {
	next := &fakeLister{fn: func(context.Context) ([]port.Exercise, error) { return exercisesNamed("squat"), nil }}
	cache := newCache(next, &fakeClock{t: time.Unix(0, 0)})

	for range 2 { // the first call fills the cache, the second is served from it
		got, err := cache.ListAll(context.Background())
		require.NoError(t, err)
		got[0].Name = "mutated"
	}

	again, err := cache.ListAll(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "squat", again[0].Name)
}

func TestCachedCatalogReader_InvalidateForcesRefetch(t *testing.T) {
	next := &fakeLister{fn: func(context.Context) ([]port.Exercise, error) { return exercisesNamed("squat"), nil }}
	cache := newCache(next, &fakeClock{t: time.Unix(0, 0)})

	_, _ = cache.ListAll(context.Background())
	cache.Invalidate()
	_, err := cache.ListAll(context.Background())

	require.NoError(t, err)
	assert.Equal(t, int32(2), next.calls.Load())
}
