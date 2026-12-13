package adapters

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
)

type gatedLister struct {
	port.ExerciseCatalogReader
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
}

func (g *gatedLister) ListAll(context.Context) ([]port.Exercise, error) {
	n := g.calls.Add(1)
	if n == 1 {
		close(g.started)
		<-g.release
		return []port.Exercise{{ExerciseID: "ex-1", Name: "Squat"}}, nil
	}
	return []port.Exercise{{ExerciseID: "ex-1", Name: "Back Squat"}}, nil
}

func TestCachedCatalogReader_CallerAfterInvalidateDoesNotJoinOldFetch(t *testing.T) {
	next := &gatedLister{started: make(chan struct{}), release: make(chan struct{})}
	c := NewCachedCatalogReader(next, time.Hour)

	go func() { _, _ = c.ListAll(context.Background()) }()
	<-next.started
	c.Invalidate()

	defer close(next.release)

	type result struct {
		items []port.Exercise
		err   error
	}
	out := make(chan result, 1)
	go func() {
		items, err := c.ListAll(context.Background())
		out <- result{items, err}
	}()
	var got []port.Exercise
	select {
	case r := <-out:
		if r.err != nil {
			t.Fatalf("list: %v", r.err)
		}
		got = r.items
	case <-time.After(2 * time.Second):
		t.Fatal("a caller after Invalidate is stuck waiting on the pre-edit fetch")
	}
	if got[0].Name != "Back Squat" {
		t.Errorf("got %q, want a fresh post-edit fetch", got[0].Name)
	}
}

func TestCachedCatalogReader_InvalidateDuringFetchIsNotLost(t *testing.T) {
	next := &gatedLister{started: make(chan struct{}), release: make(chan struct{})}
	c := NewCachedCatalogReader(next, time.Hour)

	done := make(chan struct{})
	go func() { defer close(done); _, _ = c.ListAll(context.Background()) }()
	<-next.started
	c.Invalidate() // the edit lands while the old catalog is still being read
	close(next.release)
	<-done

	got, err := c.ListAll(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if got[0].Name != "Back Squat" {
		t.Errorf("got %q, want the post-edit catalog; the pre-edit fetch was cached after Invalidate", got[0].Name)
	}
}
