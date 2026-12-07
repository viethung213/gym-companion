package worker

import (
	"context"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
)

const (
	// defaultExecutionTimeout caps one claimed roadmap generation run
	// (Draft uses 5m; generation.StaleAfter is 6m).
	defaultExecutionTimeout = generation.StaleAfter
	// defaultQueueOpTimeout bounds individual queue/DB operations.
	defaultQueueOpTimeout = 30 * time.Second
)

// generationRunner runs one claimed generation and expires dead ones
// (command.RunRoadmapGenerationHandler).
type generationRunner interface {
	Handle(ctx context.Context, job generation.Generation)
	ExpireStale(ctx context.Context) error
}

// GenerationDispatcher draws queued roadmap generations and runs at most
// concurrency of them at once in this process. Instances share the queue:
// each claim skips rows another instance holds.
type GenerationDispatcher struct {
	queue          port.GenerationQueue
	run            generationRunner
	slots          chan struct{}
	tick           time.Duration
	watch          time.Duration
	execTimeout    time.Duration
	queueOpTimeout time.Duration
	running        sync.WaitGroup
	stop           chan struct{}
	stopOnce       sync.Once
}

// NewGenerationDispatcher wires the dispatcher: tick is the claim interval,
// watch how often a running generation is checked for cancellation.
func NewGenerationDispatcher(
	queue port.GenerationQueue, run generationRunner, concurrency int, tick, watch time.Duration,
) *GenerationDispatcher {
	if concurrency < 1 {
		concurrency = 1
	}
	return &GenerationDispatcher{
		queue:          queue,
		run:            run,
		slots:          make(chan struct{}, concurrency),
		tick:           tick,
		watch:          watch,
		execTimeout:    defaultExecutionTimeout,
		queueOpTimeout: defaultQueueOpTimeout,
		stop:           make(chan struct{}),
	}
}

// Start claims work every tick until Stop or ctx ends; runs already started
// finish on their own (a process that dies leaves them to ExpireStale).
func (d *GenerationDispatcher) Start(ctx context.Context) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(ctx, "Panic recovered in GenerationDispatcher loop",
					slog.Any("panic", r),
					slog.String("stack", string(debug.Stack())),
				)
			}
		}()

		ticker := time.NewTicker(d.tick)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-d.stop:
				return
			case <-ticker.C:
				d.safeRunOnce(ctx)
			}
		}
	}()
}

// Stop ends the claim loop.
func (d *GenerationDispatcher) Stop() { d.stopOnce.Do(func() { close(d.stop) }) }

// Wait blocks until every started run has returned.
func (d *GenerationDispatcher) Wait() { d.running.Wait() }

// RunOnce expires dead generations, then claims as many as there are free
// slots and starts them; it returns how many it started.
func (d *GenerationDispatcher) RunOnce(ctx context.Context) int {
	expireCtx, expireCancel := context.WithTimeout(ctx, d.queueOpTimeout)
	err := d.run.ExpireStale(expireCtx)
	expireCancel()
	if err != nil {
		slog.ErrorContext(ctx, "Expiring stale roadmap generations failed", slog.Any("error", err))
	}
	d.logQueue(ctx)

	started := 0
	for {
		select {
		case d.slots <- struct{}{}:
		default:
			return started // every slot is busy
		}
		claimCtx, claimCancel := context.WithTimeout(ctx, d.queueOpTimeout)
		job, err := d.queue.ClaimNext(claimCtx, time.Now())
		claimCancel()
		if err != nil || job == nil {
			<-d.slots
			if err != nil {
				slog.ErrorContext(ctx, "Claiming a roadmap generation failed", slog.Any("error", err))
			}
			return started
		}
		started++
		d.running.Add(1)
		go d.execute(ctx, *job)
	}
}

func (d *GenerationDispatcher) safeRunOnce(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "Panic recovered in GenerationDispatcher.RunOnce",
				slog.Any("panic", r),
				slog.String("stack", string(debug.Stack())),
			)
		}
	}()
	d.RunOnce(ctx)
}

//nolint:gocritic // the claimed generation is a snapshot passed by value
func (d *GenerationDispatcher) execute(parent context.Context, job generation.Generation) {
	defer d.running.Done()
	defer func() { <-d.slots }()
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(parent, "Panic recovered in roadmap generation execution",
				slog.String("generation_id", job.ID),
				slog.Any("panic", r),
				slog.String("stack", string(debug.Stack())),
			)
		}
	}()

	// A run outlives the claim loop's context (shutdown), is bounded by
	// execTimeout, and ends early when the athlete cancels it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), d.execTimeout)
	defer cancel()
	go d.watchCancel(ctx, cancel, job.ID)

	d.run.Handle(ctx, job)
}

func (d *GenerationDispatcher) watchCancel(ctx context.Context, cancel context.CancelFunc, id string) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "Panic recovered in GenerationDispatcher.watchCancel",
				slog.String("generation_id", id),
				slog.Any("panic", r),
				slog.String("stack", string(debug.Stack())),
			)
		}
	}()

	ticker := time.NewTicker(d.watch)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			getCtx, getCancel := context.WithTimeout(ctx, d.queueOpTimeout)
			g, err := d.queue.Get(getCtx, id)
			getCancel()
			if err != nil {
				continue
			}
			if g == nil || g.Status == generation.StatusCancelled {
				cancel()
				return
			}
		}
	}
}

func (d *GenerationDispatcher) logQueue(ctx context.Context) {
	statsCtx, statsCancel := context.WithTimeout(ctx, d.queueOpTimeout)
	queued, oldest, err := d.queue.QueueStats(statsCtx)
	statsCancel()
	if err != nil || queued == 0 {
		return
	}
	attrs := []any{slog.Int("queued", queued), slog.Int("running", len(d.slots))}
	if oldest != nil {
		attrs = append(attrs, slog.Duration("oldest_queued_age", time.Since(*oldest)))
	}
	slog.InfoContext(ctx, "Roadmap generation queue", attrs...)
}
