package worker

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
)

// listQueue hands out its queued jobs once and reports statuses set by the test.
type listQueue struct {
	port.GenerationQueue
	mu       sync.Mutex
	queued   []generation.Generation
	statuses map[string]generation.Status
}

func (q *listQueue) ClaimNext(context.Context, time.Time) (*generation.Generation, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.queued) == 0 {
		return nil, nil
	}
	g := q.queued[0]
	q.queued = q.queued[1:]
	g.Status = generation.StatusRunning
	return &g, nil
}

func (q *listQueue) Get(_ context.Context, id string) (*generation.Generation, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	status, ok := q.statuses[id]
	if !ok {
		status = generation.StatusRunning
	}
	return &generation.Generation{ID: id, Status: status}, nil
}

func (q *listQueue) QueueStats(context.Context) (int, *time.Time, error) { return 0, nil, nil }

func (q *listQueue) cancel(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.statuses[id] = generation.StatusCancelled
}

// blockingRunner holds each job until release is closed or its ctx ends.
type blockingRunner struct {
	release  chan struct{}
	inFlight atomic.Int32
	peak     atomic.Int32
	done     atomic.Int32
	ctxEnded atomic.Int32
	expired  atomic.Int32
}

func (r *blockingRunner) Handle(ctx context.Context, _ generation.Generation) {
	n := r.inFlight.Add(1)
	for {
		p := r.peak.Load()
		if n <= p || r.peak.CompareAndSwap(p, n) {
			break
		}
	}
	select {
	case <-r.release:
	case <-ctx.Done():
		r.ctxEnded.Add(1)
	}
	r.inFlight.Add(-1)
	r.done.Add(1)
}

func (r *blockingRunner) ExpireStale(context.Context) error {
	r.expired.Add(1)
	return nil
}

func jobs(ids ...string) []generation.Generation {
	out := make([]generation.Generation, 0, len(ids))
	for _, id := range ids {
		out = append(out, generation.Generation{ID: id, Status: generation.StatusQueued})
	}
	return out
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestDispatcher_RespectsConcurrency(t *testing.T) {
	q := &listQueue{queued: jobs("a", "b", "c", "d", "e"), statuses: map[string]generation.Status{}}
	r := &blockingRunner{release: make(chan struct{})}
	d := NewGenerationDispatcher(q, r, 2, time.Hour, time.Hour)
	ctx := context.Background()

	if claimed := d.RunOnce(ctx); claimed != 2 {
		t.Fatalf("claimed %d, want 2 (the concurrency)", claimed)
	}
	if claimed := d.RunOnce(ctx); claimed != 0 {
		t.Fatalf("claimed %d with every slot busy, want 0", claimed)
	}
	close(r.release)
	d.Wait()
	for range 3 {
		d.RunOnce(ctx)
		d.Wait()
	}
	if r.done.Load() != 5 || r.peak.Load() > 2 {
		t.Fatalf("done %d peak %d, want 5 done with at most 2 at once", r.done.Load(), r.peak.Load())
	}
	if r.expired.Load() == 0 {
		t.Fatal("each tick must expire stale generations")
	}
}

func TestDispatcher_CancelWatchStopsRun(t *testing.T) {
	q := &listQueue{queued: jobs("x"), statuses: map[string]generation.Status{}}
	r := &blockingRunner{release: make(chan struct{})}
	d := NewGenerationDispatcher(q, r, 1, time.Hour, 10*time.Millisecond)

	d.RunOnce(context.Background())
	waitFor(t, func() bool { return r.inFlight.Load() == 1 })
	q.cancel("x")
	waitFor(t, func() bool { return r.done.Load() == 1 })
	d.Wait()
	if r.ctxEnded.Load() != 1 {
		t.Fatal("cancelling the generation must end its run's context")
	}
}

type panickingRunner struct {
	panicOnID string
	done      atomic.Int32
}

func (r *panickingRunner) Handle(_ context.Context, job generation.Generation) {
	if job.ID == r.panicOnID {
		panic("boom in generation runner")
	}
	r.done.Add(1)
}

func (r *panickingRunner) ExpireStale(context.Context) error { return nil }

func TestDispatcher_RecoversFromRunnerPanic(t *testing.T) {
	q := &listQueue{queued: jobs("bad", "good"), statuses: map[string]generation.Status{}}
	r := &panickingRunner{panicOnID: "bad"}
	d := NewGenerationDispatcher(q, r, 1, time.Hour, time.Hour)

	if claimed := d.RunOnce(context.Background()); claimed != 1 {
		t.Fatalf("got claimed %d, want 1", claimed)
	}
	d.Wait()

	// Slot must be released after panic so the next job can run.
	if claimed := d.RunOnce(context.Background()); claimed != 1 {
		t.Fatalf("got claimed %d after panic recovery, want 1", claimed)
	}
	d.Wait()
	if got := r.done.Load(); got != 1 {
		t.Fatalf("got done %d, want 1", got)
	}
}

func TestDispatcher_ExecutionTimeoutCancelsRun(t *testing.T) {
	q := &listQueue{queued: jobs("slow"), statuses: map[string]generation.Status{}}
	r := &blockingRunner{release: make(chan struct{})}
	d := NewGenerationDispatcher(q, r, 1, time.Hour, time.Hour)
	d.execTimeout = 30 * time.Millisecond

	d.RunOnce(context.Background())
	waitFor(t, func() bool { return r.done.Load() == 1 })
	d.Wait()
	if got := r.ctxEnded.Load(); got != 1 {
		t.Fatalf("got ctxEnded %d, want 1 (timed out)", got)
	}
}
