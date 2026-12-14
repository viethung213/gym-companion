package adapters

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
	"golang.org/x/sync/singleflight"
)

// DefaultCatalogTTL bounds how long an admin edit can go unseen by the coach.
const DefaultCatalogTTL = 15 * time.Minute

var _ port.ExerciseCatalogReader = (*CachedCatalogReader)(nil)

// CachedCatalogReader keeps the full active catalog in memory, one copy per
// locale because exercise names are localized. Only ListAll is cached;
// lookups by ID pass straight through.
type CachedCatalogReader struct {
	port.ExerciseCatalogReader

	ttl   time.Duration
	now   func() time.Time
	group singleflight.Group

	mu      sync.RWMutex
	entries map[i18n.Locale]catalogEntry
	// gen changes on every Invalidate, so a fetch begun before it is neither stored nor joined.
	gen uint64
}

type catalogEntry struct {
	items     []port.Exercise
	fetchedAt time.Time
}

// CatalogCacheOption configures a CachedCatalogReader.
type CatalogCacheOption func(*CachedCatalogReader)

// WithCatalogClock replaces the clock used for expiry.
func WithCatalogClock(now func() time.Time) CatalogCacheOption {
	return func(c *CachedCatalogReader) { c.now = now }
}

// NewCachedCatalogReader wraps next with a catalog cache that expires after ttl.
func NewCachedCatalogReader(next port.ExerciseCatalogReader, ttl time.Duration, opts ...CatalogCacheOption) *CachedCatalogReader {
	c := &CachedCatalogReader{
		ExerciseCatalogReader: next,
		ttl:                   ttl,
		now:                   time.Now,
		entries:               make(map[i18n.Locale]catalogEntry),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// ListAll serves the cached catalog while it is fresh. Concurrent misses share
// one fetch, and a failed refresh of an expired copy falls back to it. After
// Invalidate there is no copy left, so a failed refetch returns the error
// rather than a catalog known to be out of date.
func (c *CachedCatalogReader) ListAll(ctx context.Context) ([]port.Exercise, error) {
	locale := i18n.FromContext(ctx)
	entry, cached := c.entry(locale)
	if cached && c.now().Sub(entry.fetchedAt) < c.ttl {
		return slices.Clone(entry.items), nil
	}

	gen := c.generation()
	v, err, _ := c.group.Do(fmt.Sprintf("%s#%d", locale, gen), func() (any, error) {
		// One caller giving up must not fail the others waiting on this fetch.
		items, err := c.ExerciseCatalogReader.ListAll(context.WithoutCancel(ctx))
		if err != nil {
			return nil, err
		}
		if len(items) > 0 {
			c.store(locale, gen, items)
		}
		return items, nil
	})
	if err != nil {
		if cached {
			slog.WarnContext(ctx, "Serving stale exercise catalog after refresh failed",
				slog.String("locale", string(locale)),
				slog.Duration("age", c.now().Sub(entry.fetchedAt)),
				slog.String("error", err.Error()))
			return slices.Clone(entry.items), nil
		}
		return nil, err
	}
	items, _ := v.([]port.Exercise) // the only value the fetch above returns
	return slices.Clone(items), nil
}

// Invalidate drops every cached catalog so the next ListAll refetches.
func (c *CachedCatalogReader) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
	c.gen++
}

func (c *CachedCatalogReader) generation() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.gen
}

func (c *CachedCatalogReader) entry(locale i18n.Locale) (catalogEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries[locale]
	return e, ok
}

func (c *CachedCatalogReader) store(locale i18n.Locale, gen uint64, items []port.Exercise) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return // the catalog changed while this copy was being read
	}
	c.entries[locale] = catalogEntry{items: slices.Clone(items), fetchedAt: c.now()}
}
