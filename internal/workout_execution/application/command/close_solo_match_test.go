package command

import (
	"context"
	"errors"
	"testing"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	domainEvent "github.com/viethung213/gym-companion/internal/workout_execution/domain/event"
)

type recordingBotCanceler struct{ cancelled []string }

func (b *recordingBotCanceler) CancelBot(matchID string) { b.cancelled = append(b.cancelled, matchID) }

type recordingTx struct{ calls int }

func (tx *recordingTx) WithTransaction(ctx context.Context, fn func(context.Context) error) error {
	tx.calls++
	return fn(ctx)
}

// orderCheckingRepo records whether the match was already marked closed when its sessions were listed.
type orderCheckingRepo struct {
	*mockSoloSessionRepo
	live              *mockLiveSyncPort
	closedWhenListing []bool
}

func (r *orderCheckingRepo) FindInProgressBySoloMatchID(ctx context.Context, matchID string) ([]*aggregate.WorkoutSession, error) {
	r.closedWhenListing = append(r.closedWhenListing, r.live.closed[matchID])
	return r.mockSoloSessionRepo.FindInProgressBySoloMatchID(ctx, matchID)
}

type failingMarkLiveSync struct{ *mockLiveSyncPort }

func (f failingMarkLiveSync) MarkMatchClosed(context.Context, string) error {
	return errors.New("redis down")
}

func seedSoloSession(t *testing.T, repo *mockSoloSessionRepo, id, userID, matchID string) *aggregate.WorkoutSession {
	t.Helper()
	sess, err := aggregate.NewWorkoutSession(id, userID, "plan-1")
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	sess.WithSoloMatchID(matchID)
	sess.PopEvents()
	repo.sessions[id] = sess
	return sess
}

func countEvents[T any](events []any) int {
	n := 0
	for _, ev := range events {
		if _, ok := ev.(T); ok {
			n++
		}
	}
	return n
}

func TestCloseSoloMatch_AbortsInProgressSessionsAndMarksClosed(t *testing.T) {
	live := &mockLiveSyncPort{participants: map[string]bool{"u1": true}}
	repo := &orderCheckingRepo{mockSoloSessionRepo: newMockSoloSessionRepo(), live: live}
	a := seedSoloSession(t, repo.mockSoloSessionRepo, "s1", "u1", "m1")
	b := seedSoloSession(t, repo.mockSoloSessionRepo, "s2", "u2", "m1")
	other := seedSoloSession(t, repo.mockSoloSessionRepo, "s3", "u3", "m2")
	recorder := &mockOutboxWriter{}
	bots := &recordingBotCanceler{}
	tx := &recordingTx{}
	h := NewCloseSoloMatchHandler(live, bots, repo, recorder, tx)
	h.settle = 0

	if err := h.Handle(context.Background(), CloseSoloMatchCommand{MatchID: "m1", Reason: "PARTICIPANT_LEFT"}); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if len(repo.closedWhenListing) != 1 || !repo.closedWhenListing[0] {
		t.Fatalf("sessions must be listed after the match is marked closed, got %v", repo.closedWhenListing)
	}
	for _, sess := range []*aggregate.WorkoutSession{a, b} {
		if sess.Status() != aggregate.StatusAborted {
			t.Fatalf("session %s status = %s; want ABORTED", sess.ID(), sess.Status())
		}
	}
	if other.Status() != aggregate.StatusInProgress {
		t.Fatalf("session of another match must stay IN_PROGRESS, got %s", other.Status())
	}
	if tx.calls != 2 {
		t.Fatalf("each session must be aborted in its own transaction, got %d", tx.calls)
	}
	if got := countEvents[*domainEvent.WorkoutSessionAborted](recorder.events); got != 2 {
		t.Fatalf("WorkoutSessionAborted events = %d; want 2", got)
	}
	for _, ev := range recorder.events {
		if aborted, ok := ev.(*domainEvent.WorkoutSessionAborted); ok && aborted.Reason != soloMatchCancelledReason {
			t.Fatalf("abort reason = %q; want %q", aborted.Reason, soloMatchCancelledReason)
		}
	}
	if got := countEvents[*domainEvent.SoloTrackingAborted](recorder.events); got != 0 {
		t.Fatalf("a cancelled match must not report SoloTrackingAborted back to solo, got %d", got)
	}
	if live.myProgress.Status != "CANCELLED" {
		t.Fatalf("broadcast status = %q; want CANCELLED", live.myProgress.Status)
	}
	if len(bots.cancelled) != 1 || bots.cancelled[0] != "m1" {
		t.Fatalf("cancelled bots = %v; want [m1]", bots.cancelled)
	}
	if live.participants != nil {
		t.Fatal("room must be deleted")
	}
}

func TestCloseSoloMatch_IsIdempotent(t *testing.T) {
	live := &mockLiveSyncPort{}
	repo := newMockSoloSessionRepo()
	seedSoloSession(t, repo, "s1", "u1", "m1")
	recorder := &mockOutboxWriter{}
	h := NewCloseSoloMatchHandler(live, &recordingBotCanceler{}, repo, recorder, &recordingTx{})
	h.settle = 0
	cmd := CloseSoloMatchCommand{MatchID: "m1"}

	if err := h.Handle(context.Background(), cmd); err != nil {
		t.Fatalf("first Handle: %v", err)
	}
	firstEvents := len(recorder.events)
	if err := h.Handle(context.Background(), cmd); err != nil {
		t.Fatalf("redelivered Handle: %v", err)
	}
	if len(recorder.events) != firstEvents {
		t.Fatalf("redelivery recorded %d new events; want none", len(recorder.events)-firstEvents)
	}
}

// staleListRepo lists a session that another actor ends before it is locked.
type staleListRepo struct {
	*mockSoloSessionRepo
	listed *aggregate.WorkoutSession
}

func (r *staleListRepo) FindInProgressBySoloMatchID(context.Context, string) ([]*aggregate.WorkoutSession, error) {
	return []*aggregate.WorkoutSession{r.listed}, nil
}

func TestCloseSoloMatch_SkipsSessionEndedBeforeLock(t *testing.T) {
	inner := newMockSoloSessionRepo()
	sess := seedSoloSession(t, inner, "s1", "u1", "m1")
	if err := sess.Abort("finished elsewhere"); err != nil {
		t.Fatalf("abort: %v", err)
	}
	sess.PopEvents()
	recorder := &mockOutboxWriter{}
	h := NewCloseSoloMatchHandler(&mockLiveSyncPort{}, &recordingBotCanceler{}, &staleListRepo{inner, sess}, recorder, &recordingTx{})
	h.settle = 0

	if err := h.Handle(context.Background(), CloseSoloMatchCommand{MatchID: "m1"}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(recorder.events) != 0 {
		t.Fatalf("an already ended session must not be aborted again, got events %v", recorder.events)
	}
}

func TestCloseSoloMatch_BotMatchWithoutSessions(t *testing.T) {
	live := &mockLiveSyncPort{participants: map[string]bool{"u1": true}}
	bots := &recordingBotCanceler{}
	h := NewCloseSoloMatchHandler(live, bots, newMockSoloSessionRepo(), &mockOutboxWriter{}, &recordingTx{})
	h.settle = 0

	if err := h.Handle(context.Background(), CloseSoloMatchCommand{MatchID: "m1"}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(bots.cancelled) != 1 || live.participants != nil {
		t.Fatalf("bot and room must still be cleaned up: bots=%v participants=%v", bots.cancelled, live.participants)
	}
}

func TestCloseSoloMatch_PropagatesMarkError(t *testing.T) {
	repo := newMockSoloSessionRepo()
	sess := seedSoloSession(t, repo, "s1", "u1", "m1")
	h := NewCloseSoloMatchHandler(failingMarkLiveSync{&mockLiveSyncPort{}}, &recordingBotCanceler{}, repo, &mockOutboxWriter{}, &recordingTx{})
	h.settle = 0

	if err := h.Handle(context.Background(), CloseSoloMatchCommand{MatchID: "m1"}); err == nil {
		t.Fatal("Handle must fail when the match cannot be marked closed")
	}
	if sess.Status() != aggregate.StatusInProgress {
		t.Fatalf("no session may be aborted before the match is marked closed, got %s", sess.Status())
	}
}
