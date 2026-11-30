package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

type fakeLifecycleQueue struct {
	ended, toReview, toPlan, toRegenerate, active []string
}

func (q *fakeLifecycleQueue) ActiveRoadmapUserIDs(context.Context) ([]string, error) {
	return q.active, nil
}

func (q *fakeLifecycleQueue) UsersWithRegenerationDue(context.Context) ([]string, error) {
	return q.toRegenerate, nil
}

func (q *fakeLifecycleQueue) RoadmapIDsWithOpenWeekEndingBy(context.Context, time.Time) ([]string, error) {
	return q.toReview, nil
}

// ActiveRoadmapsEndingBy answers the roll-over query (about a day ahead) with
// the ended users and the planning query (a week further) with toPlan.
func (q *fakeLifecycleQueue) ActiveRoadmapsEndingBy(_ context.Context, date time.Time) ([]port.RoadmapRef, error) {
	refs := make([]port.RoadmapRef, 0, len(q.ended)+len(q.toPlan))
	if date.After(time.Now().AddDate(0, 0, 3)) {
		for _, id := range q.toPlan {
			refs = append(refs, port.RoadmapRef{RoadmapID: id})
		}
		return refs, nil
	}
	for _, u := range q.ended {
		refs = append(refs, port.RoadmapRef{UserID: u})
	}
	return refs, nil
}

func (q *fakeLifecycleQueue) FindPlannedByUser(context.Context, string) (*roadmap.Roadmap, error) {
	return nil, roadmap.ErrRoadmapNotFound
}

func (q *fakeLifecycleQueue) DeletePlannedRoadmap(context.Context, string) error { return nil }

// recorder logs the order of steps and tracks how many jobs run at once.
type recorder struct {
	mu       sync.Mutex
	steps    []string
	running  atomic.Int32
	peak     atomic.Int32
	full     chan struct{} // closed once maxConcurrentGenerations jobs run at once
	fullOnce sync.Once
}

func newRecorder() *recorder { return &recorder{full: make(chan struct{})} }

func (r *recorder) log(step string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steps = append(r.steps, step)
}

// slowJob holds every job until the limit of jobs runs at once (a barrier, so
// the test does not depend on timing), then records the peak. The timeout only
// stops a worker that never reaches the limit from hanging the test.
func (r *recorder) slowJob(step string) {
	n := r.running.Add(1)
	for {
		p := r.peak.Load()
		if n <= p || r.peak.CompareAndSwap(p, n) {
			break
		}
	}
	if n >= maxConcurrentGenerations {
		r.fullOnce.Do(func() { close(r.full) })
	}
	select {
	case <-r.full:
	case <-time.After(2 * time.Second):
	}
	r.running.Add(-1)
	r.log(step)
}

type (
	recRollOver struct{ r *recorder }
	recReviewer struct{ r *recorder }
	recPlanner  struct{ r *recorder }
)

func (f recRollOver) Handle(context.Context, string) (*command.RollOverResult, error) {
	f.r.log("rollover")
	return &command.RollOverResult{}, nil
}

func (f recReviewer) Handle(context.Context, string) (*command.ReviewWeeksResult, error) {
	f.r.slowJob("review")
	return &command.ReviewWeeksResult{}, nil
}

func (f recPlanner) Handle(context.Context, string) (*roadmap.Roadmap, error) {
	f.r.slowJob("plan")
	return nil, nil
}

// Roll-overs come first, then every review, then every plan; model-backed
// jobs run in parallel but never more than maxConcurrentGenerations at once.
func TestRoadmapLifecycleWorker_RunOnce(t *testing.T) {
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = string(rune('a' + i))
		}
		return out
	}
	q := &fakeLifecycleQueue{ended: ids(2), toReview: ids(7), toPlan: ids(5)}
	rec := newRecorder()
	w := NewRoadmapLifecycleWorker(q, recRollOver{rec}, recReviewer{rec}, recPlanner{rec}, time.Hour)

	w.RunOnce(context.Background(), time.Now())

	if len(rec.steps) != 14 {
		t.Fatalf("ran %d jobs, want 14: %v", len(rec.steps), rec.steps)
	}
	phase := map[string]int{"rollover": 0, "review": 1, "plan": 2}
	for i := 1; i < len(rec.steps); i++ {
		if phase[rec.steps[i]] < phase[rec.steps[i-1]] {
			t.Fatalf("steps out of order: %v", rec.steps)
		}
	}
	if p := rec.peak.Load(); p != maxConcurrentGenerations {
		t.Errorf("peak concurrency = %d, want exactly %d (parallel, capped)", p, maxConcurrentGenerations)
	}
}

// unplannedRollOver ends every roadmap; users in "planned" get a successor,
// users in "absent" are judged not worth a fresh roadmap.
type unplannedRollOver struct{ planned, absent map[string]bool }

func (f unplannedRollOver) Handle(_ context.Context, userID string) (*command.RollOverResult, error) {
	if f.planned[userID] {
		return &command.RollOverResult{RolledOver: true, Active: &roadmap.Roadmap{}}, nil
	}
	return &command.RollOverResult{RolledOver: true, StartFresh: !f.absent[userID]}, nil
}

type recInitiator struct {
	mu    sync.Mutex
	users []string
}

func (r *recInitiator) Handle(_ context.Context, cmd command.StartRoadmapGenerationCommand) (generation.Generation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cmd.Trigger != generation.TriggerBlockEnded {
		return generation.Generation{}, fmt.Errorf("trigger %s, want BLOCK_ENDED", cmd.Trigger)
	}
	r.users = append(r.users, cmd.UserID)
	return generation.Generation{ID: "gen-" + cmd.UserID, UserID: cmd.UserID, Status: generation.StatusQueued}, nil
}

// An athlete whose block ended with no successor gets a fresh roadmap in the
// same tick when the roll-over says so (StartFresh); one rolled over to a
// planned block, or one the roll-over judged absent, does not.
func TestRoadmapLifecycleWorker_StartsFreshWhenNothingWasPlanned(t *testing.T) {
	q := &fakeLifecycleQueue{ended: []string{"left-empty", "has-plan", "gone"}}
	rec := newRecorder()
	init := &recInitiator{}
	w := NewRoadmapLifecycleWorker(q, unplannedRollOver{planned: map[string]bool{"has-plan": true}, absent: map[string]bool{"gone": true}},
		recReviewer{rec}, recPlanner{rec}, time.Hour).WithInitiator(init)

	w.RunOnce(context.Background(), time.Now())

	if len(init.users) != 1 || init.users[0] != "left-empty" {
		t.Errorf("fresh roadmaps started for %v, want only left-empty", init.users)
	}
}

// failingPlanner fails every call and counts them.
type failingPlanner struct{ calls *atomic.Int32 }

func (f failingPlanner) Handle(context.Context, string) (*roadmap.Roadmap, error) {
	f.calls.Add(1)
	return nil, errors.New("guardrail rejected")
}

// A block that failed to plan is not generated again every tick: the next
// attempt waits planRetryDelay. Success or the roadmap leaving the list
// clears the wait.
func TestRoadmapLifecycleWorker_SpacesOutFailedPlanning(t *testing.T) {
	q := &fakeLifecycleQueue{toPlan: []string{"rm-1"}}
	rec := newRecorder()
	var calls atomic.Int32
	w := NewRoadmapLifecycleWorker(q, recRollOver{rec}, recReviewer{rec}, failingPlanner{&calls}, time.Hour)

	t0 := time.Now()
	w.RunOnce(context.Background(), t0)
	w.RunOnce(context.Background(), t0.Add(30*time.Minute))
	if got := calls.Load(); got != 1 {
		t.Fatalf("planner called %d times within the retry delay, want 1", got)
	}
	w.RunOnce(context.Background(), t0.Add(planRetryDelay))
	if got := calls.Load(); got != 2 {
		t.Fatalf("planner called %d times after the retry delay, want 2", got)
	}

	q.toPlan = nil
	w.RunOnce(context.Background(), t0.Add(planRetryDelay+time.Minute))
	if n := len(w.planGate.next); n != 0 {
		t.Errorf("retry gate remembers %d roadmaps no longer listed, want 0", n)
	}
}

// regenStub fails while down, reporting the change as deferred again.
type regenStub struct {
	rec   *recorder
	down  bool
	calls atomic.Int32
}

func (s *regenStub) RetryDue(context.Context, string) (*command.RegenerateScheduleResult, error) {
	s.calls.Add(1)
	s.rec.log("regenerate")
	return &command.RegenerateScheduleResult{Deferred: s.down}, nil
}

// A profile change the schedule could not absorb is retried before the week
// reviews (an injury comes first), and a retry that fails again waits for
// regenerationRetryDelay instead of costing a generation every tick.
func TestRoadmapLifecycleWorker_RetriesDeferredRegenerations(t *testing.T) {
	q := &fakeLifecycleQueue{toRegenerate: []string{"u-1"}, toReview: []string{"rm-1"}}
	rec := newRecorder()
	regen := &regenStub{rec: rec, down: true}
	w := NewRoadmapLifecycleWorker(q, recRollOver{rec}, recReviewer{rec}, recPlanner{rec}, time.Hour).
		WithRegenerator(regen)

	t0 := time.Now()
	w.RunOnce(context.Background(), t0)
	if len(rec.steps) < 2 || rec.steps[0] != "regenerate" || rec.steps[1] != "review" {
		t.Fatalf("steps = %v, want regenerate before review", rec.steps)
	}
	w.RunOnce(context.Background(), t0.Add(30*time.Minute))
	if got := regen.calls.Load(); got != 1 {
		t.Fatalf("retried %d times within the delay, want 1", got)
	}
	regen.down = false
	w.RunOnce(context.Background(), t0.Add(regenerationRetryDelay))
	if got := regen.calls.Load(); got != 2 {
		t.Fatalf("retried %d times after the delay, want 2", got)
	}
}

// checkInStub records the users it was asked about; failFor makes one fail.
type checkInStub struct {
	mu      sync.Mutex
	calls   map[string]int
	failFor string
}

func (c *checkInStub) Handle(_ context.Context, userID string) (*command.DetectCheckInsResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls == nil {
		c.calls = map[string]int{}
	}
	c.calls[userID]++
	if userID == c.failFor {
		return nil, errors.New("boom")
	}
	return &command.DetectCheckInsResult{}, nil
}

func TestRunOnce_DetectsCheckInsOncePerDay(t *testing.T) {
	q := &fakeLifecycleQueue{active: []string{"u-1", "u-2"}}
	rec := newRecorder()
	det := &checkInStub{}
	w := NewRoadmapLifecycleWorker(q, recRollOver{rec}, recReviewer{rec}, recPlanner{rec}, time.Hour).WithCheckIns(det)

	day := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	w.RunOnce(context.Background(), day)
	w.RunOnce(context.Background(), day.Add(6*time.Hour))
	for _, u := range q.active {
		if det.calls[u] != 1 {
			t.Fatalf("%s detected %d times the same day, want 1", u, det.calls[u])
		}
	}
	w.RunOnce(context.Background(), day.Add(24*time.Hour))
	for _, u := range q.active {
		if det.calls[u] != 2 {
			t.Fatalf("%s detected %d times after a day, want 2", u, det.calls[u])
		}
	}
}

func TestRunOnce_CheckInErrorDoesNotStopTick(t *testing.T) {
	q := &fakeLifecycleQueue{active: []string{"bad", "good"}}
	rec := newRecorder()
	det := &checkInStub{failFor: "bad"}
	w := NewRoadmapLifecycleWorker(q, recRollOver{rec}, recReviewer{rec}, recPlanner{rec}, time.Hour).WithCheckIns(det)

	now := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	w.RunOnce(context.Background(), now)
	w.RunOnce(context.Background(), now.Add(time.Hour))
	if det.calls["good"] != 1 {
		t.Errorf("good detected %d times, want 1", det.calls["good"])
	}
	if det.calls["bad"] != 2 {
		t.Errorf("failing user detected %d times, want retried (2)", det.calls["bad"])
	}
}
