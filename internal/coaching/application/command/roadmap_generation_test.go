package command

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	domainevent "github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/domain/guardrail"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/coaching/domain/service"
)

// memQueue is an in-memory GenerationQueue with the same RUNNING rules as the table.
type memQueue struct {
	mu   sync.Mutex
	jobs map[string]*generation.Generation
	seen map[string]bool
	n    int
}

func newMemQueue() *memQueue {
	return &memQueue{jobs: map[string]*generation.Generation{}, seen: map[string]bool{}}
}

func (q *memQueue) Enqueue(_ context.Context, userID string, trigger generation.Trigger, source string, now time.Time) (generation.Generation, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, g := range q.jobs {
		if g.UserID == userID && !g.Status.Finished() {
			return *g, nil
		}
	}
	if source != "" && q.seen[source] {
		return generation.Generation{}, generation.ErrDuplicateEvent
	}
	q.seen[source] = true
	q.n++
	g := &generation.Generation{
		ID: "gen-" + string(rune('0'+q.n)), UserID: userID, Status: generation.StatusQueued, Trigger: trigger,
		SourceEventID: source, CreatedAt: now, NextRunAt: now,
	}
	q.jobs[g.ID] = g
	return *g, nil
}

func (q *memQueue) Latest(_ context.Context, userID string) (*generation.Generation, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var latest *generation.Generation
	for _, g := range q.jobs {
		if g.UserID == userID && (latest == nil || g.ID > latest.ID) {
			c := *g
			latest = &c
		}
	}
	return latest, nil
}

func (q *memQueue) Get(_ context.Context, id string) (*generation.Generation, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if g, ok := q.jobs[id]; ok {
		c := *g
		return &c, nil
	}
	return nil, nil
}

func (q *memQueue) set(id string, from []generation.Status, apply func(*generation.Generation)) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	g, ok := q.jobs[id]
	if !ok {
		return false
	}
	for _, s := range from {
		if g.Status == s {
			apply(g)
			return true
		}
	}
	return false
}

func (q *memQueue) Cancel(_ context.Context, id, userID string, now time.Time) (bool, error) {
	q.mu.Lock()
	owned := q.jobs[id] != nil && q.jobs[id].UserID == userID
	q.mu.Unlock()
	if !owned {
		return false, nil
	}
	return q.set(id, []generation.Status{generation.StatusQueued, generation.StatusRunning}, func(g *generation.Generation) {
		g.Status, g.FinishedAt = generation.StatusCancelled, &now
	}), nil
}

func (q *memQueue) ClaimNext(_ context.Context, now time.Time) (*generation.Generation, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, g := range q.jobs {
		if g.Status == generation.StatusQueued && !g.NextRunAt.After(now) {
			g.Status, g.StartedAt = generation.StatusRunning, &now
			g.Attempts++
			c := *g
			return &c, nil
		}
	}
	return nil, nil
}

func (q *memQueue) Succeed(_ context.Context, id, roadmapID string, now time.Time) (bool, bool, error) {
	var pending bool
	ok := q.set(id, []generation.Status{generation.StatusRunning}, func(g *generation.Generation) {
		g.Status, g.RoadmapID, g.FinishedAt = generation.StatusSucceeded, roadmapID, &now
		pending = g.PendingProfileChange
	})
	return pending, ok, nil
}

func (q *memQueue) Fail(_ context.Context, id, reason string, now time.Time) (bool, error) {
	return q.set(id, []generation.Status{generation.StatusRunning}, func(g *generation.Generation) {
		g.Status, g.Error, g.FinishedAt = generation.StatusFailed, reason, &now
	}), nil
}

func (q *memQueue) Requeue(_ context.Context, id string, at time.Time, reason string) (bool, error) {
	return q.set(id, []generation.Status{generation.StatusRunning}, func(g *generation.Generation) {
		g.Status, g.NextRunAt, g.Error, g.StartedAt = generation.StatusQueued, at, reason, nil
	}), nil
}

func (q *memQueue) FailStale(_ context.Context, before, now time.Time) ([]generation.Generation, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []generation.Generation
	for _, g := range q.jobs {
		if g.Status == generation.StatusRunning && g.StartedAt != nil && g.StartedAt.Before(before) {
			g.Status, g.Error, g.FinishedAt = generation.StatusFailed, generation.ReasonTimedOut, &now
			out = append(out, *g)
		}
	}
	return out, nil
}

func (q *memQueue) RestartForProfileChange(_ context.Context, id string, now time.Time) (bool, error) {
	q.mu.Lock()
	g, ok := q.jobs[id]
	flagged := ok && g.PendingProfileChange
	q.mu.Unlock()
	if !flagged {
		return false, nil
	}
	return q.set(id, []generation.Status{generation.StatusRunning}, func(g *generation.Generation) {
		g.Status, g.PendingProfileChange, g.Error, g.NextRunAt, g.StartedAt = generation.StatusQueued, false, generation.ReasonProfileChanged, now, nil
	}), nil
}

func (q *memQueue) MarkPendingChange(_ context.Context, userID string) (bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, g := range q.jobs {
		if g.UserID == userID && g.Status == generation.StatusRunning {
			g.PendingProfileChange = true
			return true, nil
		}
	}
	return false, nil
}

func (q *memQueue) QueueStats(context.Context) (int, *time.Time, error) { return 0, nil, nil }

func (q *memQueue) status(id string) generation.Status {
	g, _ := q.Get(context.Background(), id)
	return g.Status
}

// readinessProfiles reports the missing list it holds, or err.
type readinessProfiles struct {
	missing []string
	err     error
}

func (r *readinessProfiles) GetProfile(_ context.Context, userID string) (port.Profile, error) {
	if r.err != nil {
		return port.Profile{}, r.err
	}
	return port.Profile{UserID: userID, MissingFields: r.missing}, nil
}

// scriptedAgent returns err, or a fresh roadmap after calling during (to act mid-flight).
type scriptedAgent struct {
	fakeCoachAgent
	err    error
	during func()
}

func (s *scriptedAgent) GenerateRoadmap(ctx context.Context, userID string) (*roadmap.Roadmap, error) {
	if s.during != nil {
		s.during()
	}
	if s.err != nil {
		return nil, s.err
	}
	return s.fakeCoachAgent.GenerateRoadmap(ctx, userID)
}

var errQuota = errors.New("429 resource_exhausted")

type genFixture struct {
	queue    *memQueue
	repo     *memRepo
	outbox   *captureOutbox
	profiles *readinessProfiles
	agent    *scriptedAgent
	clock    *fakeClock
	start    *StartRoadmapGenerationHandler
	run      *RunRoadmapGenerationHandler
}

func newGenFixture() *genFixture {
	f := &genFixture{
		queue: newMemQueue(), repo: newMemRepo(), outbox: &captureOutbox{}, profiles: &readinessProfiles{},
		clock: &fakeClock{t: time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)},
	}
	f.agent = &scriptedAgent{fakeCoachAgent: fakeCoachAgent{t: f.clock.t}}
	guard := guardrail.NewEngine(service.NewOverloadValidator(), nil, nil)
	initiate := NewInitiateRoadmapHandler(fakeTx{}, f.repo, f.agent, guard, f.profiles, f.outbox, f.clock)
	f.start = NewStartRoadmapGenerationHandler(f.queue, f.repo, f.profiles, f.clock)
	f.run = NewRunRoadmapGenerationHandler(fakeTx{}, f.queue, f.repo, initiate, f.profiles, f.outbox, f.clock,
		func(err error) bool { return errors.Is(err, errQuota) }, func() float64 { return 0 })
	return f
}

// claim queues and claims a generation for user-1.
func (f *genFixture) claim(t *testing.T) generation.Generation {
	t.Helper()
	if _, err := f.start.Handle(context.Background(), StartRoadmapGenerationCommand{UserID: "user-1", Trigger: generation.TriggerUser}); err != nil {
		t.Fatalf("start: %v", err)
	}
	job, _ := f.queue.ClaimNext(context.Background(), f.clock.t)
	if job == nil {
		t.Fatal("nothing to claim")
	}
	return *job
}

func failedEvents(events []domainevent.Event) int {
	n := 0
	for _, e := range events {
		if _, ok := e.(*domainevent.RoadmapGenerationFailed); ok {
			n++
		}
	}
	return n
}

func TestStart_IncompleteProfileRefused(t *testing.T) {
	f := newGenFixture()
	f.profiles.missing = []string{"equipment", "weight"}
	_, err := f.start.Handle(context.Background(), StartRoadmapGenerationCommand{UserID: "user-1", Trigger: generation.TriggerUser})
	if !errors.Is(err, generation.ErrProfileIncomplete) {
		t.Fatalf("err = %v, want ErrProfileIncomplete", err)
	}
	if latest, _ := f.queue.Latest(context.Background(), "user-1"); latest != nil {
		t.Fatal("nothing must be queued for an incomplete profile")
	}
}

func TestStart_ActiveRoadmapRefused(t *testing.T) {
	f := newGenFixture()
	rm, _ := f.agent.GenerateRoadmap(context.Background(), "user-1")
	_ = f.repo.Save(context.Background(), rm)
	_, err := f.start.Handle(context.Background(), StartRoadmapGenerationCommand{UserID: "user-1", Trigger: generation.TriggerUser})
	if !errors.Is(err, roadmap.ErrActiveRoadmapExists) {
		t.Fatalf("err = %v, want ErrActiveRoadmapExists", err)
	}
}

func TestStart_ReturnsUnfinishedJob(t *testing.T) {
	f := newGenFixture()
	ctx := context.Background()
	first, err := f.start.Handle(ctx, StartRoadmapGenerationCommand{UserID: "user-1", Trigger: generation.TriggerUser})
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.start.Handle(ctx, StartRoadmapGenerationCommand{UserID: "user-1", Trigger: generation.TriggerUser})
	if err != nil || again.ID != first.ID {
		t.Fatalf("second start = %v (%v), want the queued %s", again.ID, err, first.ID)
	}
}

func TestRun_SuccessSavesRoadmapAndEvent(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	f.run.Handle(context.Background(), job)

	if got := f.queue.status(job.ID); got != generation.StatusSucceeded {
		t.Fatalf("status = %s, want SUCCEEDED", got)
	}
	active, err := f.repo.FindActiveByUser(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("roadmap not saved: %v", err)
	}
	if active.Info().RegenerationDue != nil {
		t.Error("no profile change was pending")
	}
	if len(f.outbox.events) != 1 {
		t.Fatalf("events = %d, want one RoadmapInitiated", len(f.outbox.events))
	}
	ev, ok := f.outbox.events[0].(*domainevent.RoadmapInitiated)
	if !ok || ev.GenerationID != job.ID || ev.RoadmapID != active.ID() {
		t.Fatalf("event = %+v, want RoadmapInitiated for %s", f.outbox.events[0], job.ID)
	}
}

func TestRun_CancelledMidFlightDiscardsResult(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	f.agent.during = func() { _, _ = f.queue.Cancel(context.Background(), job.ID, "user-1", f.clock.t) }
	f.run.Handle(context.Background(), job)

	if got := f.queue.status(job.ID); got != generation.StatusCancelled {
		t.Fatalf("status = %s, want CANCELLED", got)
	}
	if _, err := f.repo.FindActiveByUser(context.Background(), "user-1"); !errors.Is(err, roadmap.ErrRoadmapNotFound) {
		t.Fatal("a cancelled generation must not save its roadmap")
	}
	if len(f.outbox.events) != 0 {
		t.Fatalf("events = %v, want none", f.outbox.events)
	}
}

func TestRun_ProfileChangeDuringRunRestartsWithoutSaving(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	f.agent.during = func() { _, _ = f.queue.MarkPendingChange(context.Background(), "user-1") }
	f.run.Handle(context.Background(), job)

	got, _ := f.queue.Get(context.Background(), job.ID)
	if got.Status != generation.StatusQueued {
		t.Fatalf("status = %s, want QUEUED: a plan from the old profile is thrown away", got.Status)
	}
	if got.PendingProfileChange {
		t.Error("the change is taken by the next run; the flag must be cleared")
	}
	if got.NextRunAt.After(f.clock.t) {
		t.Errorf("next run at %v, want now (%v)", got.NextRunAt, f.clock.t)
	}
	if _, err := f.repo.FindActiveByUser(context.Background(), "user-1"); !errors.Is(err, roadmap.ErrRoadmapNotFound) {
		t.Fatal("the outdated roadmap must not be saved")
	}
	if len(f.outbox.events) != 0 {
		t.Fatalf("events = %v, want none until the rerun succeeds", f.outbox.events)
	}

	f.agent.during = nil
	again, _ := f.queue.ClaimNext(context.Background(), f.clock.t)
	if again == nil || again.ID != job.ID {
		t.Fatalf("rerun claim = %+v, want the same generation", again)
	}
	f.run.Handle(context.Background(), *again)
	if st := f.queue.status(job.ID); st != generation.StatusSucceeded {
		t.Fatalf("rerun status = %s, want SUCCEEDED", st)
	}
	active, err := f.repo.FindActiveByUser(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("rerun roadmap not saved: %v", err)
	}
	if active.Info().RegenerationDue != nil {
		t.Error("the rerun read the new profile: nothing is left to regenerate")
	}
}

func TestRun_PendingChangeAtAttemptCapSavesAndMarksRegeneration(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	job.Attempts = generation.MaxAttempts
	f.agent.during = func() {
		f.clock.t = f.clock.t.Add(2 * time.Minute)
		_, _ = f.queue.MarkPendingChange(context.Background(), "user-1")
	}
	f.run.Handle(context.Background(), job)

	active, err := f.repo.FindActiveByUser(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("at the cap the roadmap is kept: %v", err)
	}
	due := active.Info().RegenerationDue
	if due == nil {
		t.Fatal("the change made while generating must wait on the new roadmap")
	}
	if !due.ChangedAt.After(active.Info().CreatedAt.Add(time.Second)) {
		t.Errorf("due at %v must come after planning at %v, or the regeneration is skipped", due.ChangedAt, active.Info().CreatedAt)
	}
}

func TestRun_QuotaRequeuesThenFails(t *testing.T) {
	f := newGenFixture()
	f.agent.err = errQuota
	job := f.claim(t)

	f.run.Handle(context.Background(), job)
	g, _ := f.queue.Get(context.Background(), job.ID)
	if g.Status != generation.StatusQueued || !g.NextRunAt.Equal(f.clock.t.Add(30*time.Second)) {
		t.Fatalf("after a 429: %s next %v, want QUEUED in 30s", g.Status, g.NextRunAt)
	}

	for attempt := 2; attempt <= generation.MaxAttempts; attempt++ {
		f.clock.t = f.clock.t.Add(time.Hour)
		next, _ := f.queue.ClaimNext(context.Background(), f.clock.t)
		f.run.Handle(context.Background(), *next)
	}
	if got := f.queue.status(job.ID); got != generation.StatusFailed {
		t.Fatalf("status after %d attempts = %s, want FAILED", generation.MaxAttempts, got)
	}
	if failedEvents(f.outbox.events) != 1 {
		t.Fatal("one RoadmapGenerationFailed when it finally fails")
	}
}

func TestRun_ProfileNoLongerReadyFails(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	f.profiles.missing = []string{"workout_times"}
	f.run.Handle(context.Background(), job)

	g, _ := f.queue.Get(context.Background(), job.ID)
	if g.Status != generation.StatusFailed || g.Error != generation.ReasonProfileIncomplete {
		t.Fatalf("got %s %q, want FAILED profile_incomplete", g.Status, g.Error)
	}
	if failedEvents(f.outbox.events) != 1 {
		t.Fatal("want a RoadmapGenerationFailed event")
	}
}

func TestRun_ActiveRoadmapCountsAsSuccess(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	rm, _ := f.agent.GenerateRoadmap(context.Background(), "user-1")
	_ = f.repo.Save(context.Background(), rm)

	f.run.Handle(context.Background(), job)
	g, _ := f.queue.Get(context.Background(), job.ID)
	if g.Status != generation.StatusSucceeded || g.RoadmapID != rm.ID() {
		t.Fatalf("got %s roadmap %q, want SUCCEEDED with the active one", g.Status, g.RoadmapID)
	}
}

func TestExpireStale_FailsAndAnnounces(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	f.clock.t = f.clock.t.Add(generation.StaleAfter + time.Minute)
	if err := f.run.ExpireStale(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.queue.status(job.ID); got != generation.StatusFailed {
		t.Fatalf("status = %s, want FAILED", got)
	}
	if failedEvents(f.outbox.events) != 1 {
		t.Fatal("a dead generation is announced once")
	}
}

func TestCancel_OwnedOnly(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	cancel := NewCancelRoadmapGenerationHandler(f.queue, f.clock)

	if _, err := cancel.Handle(context.Background(), "someone-else", job.ID); !errors.Is(err, generation.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound for another athlete", err)
	}
	g, err := cancel.Handle(context.Background(), "user-1", job.ID)
	if err != nil || g.Status != generation.StatusCancelled {
		t.Fatalf("cancel = %v %v, want CANCELLED", g.Status, err)
	}
}

func TestStart_MissingProfileIsIncomplete(t *testing.T) {
	f := newGenFixture()
	f.profiles.err = fmt.Errorf("gateway: %w", port.ErrProfileNotFound)
	_, err := f.start.Handle(context.Background(), StartRoadmapGenerationCommand{UserID: "user-1", Trigger: generation.TriggerUser})
	if !errors.Is(err, generation.ErrProfileIncomplete) {
		t.Fatalf("err = %v, want ErrProfileIncomplete for an athlete with no profile yet", err)
	}
}

func TestRun_MissingProfileFails(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	f.profiles.err = fmt.Errorf("gateway: %w", port.ErrProfileNotFound)
	f.run.Handle(context.Background(), job)
	g, _ := f.queue.Get(context.Background(), job.ID)
	if g.Status != generation.StatusFailed || g.Error != generation.ReasonProfileIncomplete {
		t.Fatalf("got %s %q, want FAILED profile_incomplete (not a retry)", g.Status, g.Error)
	}
}

func TestRun_CancelledContextWritesNothing(t *testing.T) {
	f := newGenFixture()
	job := f.claim(t)
	_, _ = f.queue.Cancel(context.Background(), job.ID, "user-1", f.clock.t)
	ctx, cancel := context.WithCancel(context.Background())
	f.agent.during = cancel
	f.agent.err = context.Canceled

	f.run.Handle(ctx, job)
	if got := f.queue.status(job.ID); got != generation.StatusCancelled {
		t.Fatalf("status = %s, want CANCELLED", got)
	}
	if len(f.outbox.events) != 0 {
		t.Fatalf("events = %v, want none", f.outbox.events)
	}
}
