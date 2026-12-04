package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

// staleReadRepo returns an outdated copy from FindByID and the committed row from FindByIDForUpdate.
type staleReadRepo struct {
	abortMatchRepoMock
	stale  *aggregate.SoloMatch
	saved  int
	lockFn func(id string) (*aggregate.SoloMatch, error)
}

func (r *staleReadRepo) FindByID(context.Context, string) (*aggregate.SoloMatch, error) {
	return r.stale, nil
}

func (r *staleReadRepo) FindByIDForUpdate(_ context.Context, id string) (*aggregate.SoloMatch, error) {
	return r.lockFn(id)
}

func (r *staleReadRepo) Save(ctx context.Context, m *aggregate.SoloMatch) error {
	r.saved++
	return r.abortMatchRepoMock.Save(ctx, m)
}

type countingTx struct{ calls int }

func (t *countingTx) WithTransaction(ctx context.Context, fn func(context.Context) error) error {
	t.calls++
	return fn(ctx)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("setup failed: %v", err)
	}
}

func pendingMatch(t *testing.T, id string, now time.Time) *aggregate.SoloMatch {
	t.Helper()
	p1, err := entity.NewMatchParticipant("p1", id, "user_1")
	must(t, err)
	p2, err := entity.NewMatchParticipant("p2", id, "user_2")
	must(t, err)
	match, err := aggregate.NewSoloMatchWithSource(
		id, "ex_1", "Push Up", valueobject.ChallengeTypeReps,
		[]*entity.MatchParticipant{p1, p2}, valueobject.MatchSourceQueue, now,
	)
	if err != nil {
		t.Fatalf("NewSoloMatch err: %v", err)
	}
	return match
}

func TestActivateMatchRoomHandler(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	t.Run("activates the locked row inside a transaction", func(t *testing.T) {
		match := pendingMatch(t, "m1", now)
		repo := &staleReadRepo{abortMatchRepoMock: abortMatchRepoMock{matches: map[string]*aggregate.SoloMatch{}}}
		repo.lockFn = func(string) (*aggregate.SoloMatch, error) { return match, nil }
		tx := &countingTx{}

		err := command.NewActivateMatchRoomHandler(repo, tx).Handle(ctx, command.ActivateMatchRoomCommand{MatchID: "m1", StartedAt: now})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tx.calls != 1 || repo.saved != 1 {
			t.Fatalf("want 1 transaction and 1 save, got %d and %d", tx.calls, repo.saved)
		}
		if match.Status() != valueobject.MatchStatusInProgress {
			t.Errorf("expected IN_PROGRESS, got %s", match.Status())
		}
	})

	t.Run("never reactivates a match a player left after the event was read", func(t *testing.T) {
		left := pendingMatch(t, "m2", now)
		if err := left.LeaveBeforeStart("user_1", now); err != nil {
			t.Fatalf("leave: %v", err)
		}
		repo := &staleReadRepo{
			abortMatchRepoMock: abortMatchRepoMock{matches: map[string]*aggregate.SoloMatch{}},
			stale:              pendingMatch(t, "m2", now),
		}
		repo.lockFn = func(string) (*aggregate.SoloMatch, error) { return left, nil }

		err := command.NewActivateMatchRoomHandler(repo, &countingTx{}).Handle(ctx, command.ActivateMatchRoomCommand{MatchID: "m2", StartedAt: now})
		if err != nil {
			t.Fatalf("a late room-ready event is not an error, got %v", err)
		}
		if repo.saved != 0 || left.Status() != valueobject.MatchStatusCancelled {
			t.Fatalf("cancelled match was overwritten: saves=%d status=%s", repo.saved, left.Status())
		}
	})

	t.Run("skips a match that no longer exists", func(t *testing.T) {
		repo := &staleReadRepo{abortMatchRepoMock: abortMatchRepoMock{matches: map[string]*aggregate.SoloMatch{}}}
		repo.lockFn = func(string) (*aggregate.SoloMatch, error) { return nil, nil }
		if err := command.NewActivateMatchRoomHandler(repo, &countingTx{}).Handle(ctx, command.ActivateMatchRoomCommand{MatchID: "gone"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("returns storage failures so the event is retried", func(t *testing.T) {
		boom := errors.New("db down")
		repo := &staleReadRepo{abortMatchRepoMock: abortMatchRepoMock{matches: map[string]*aggregate.SoloMatch{}}}
		repo.lockFn = func(string) (*aggregate.SoloMatch, error) { return nil, boom }
		err := command.NewActivateMatchRoomHandler(repo, &countingTx{}).Handle(ctx, command.ActivateMatchRoomCommand{MatchID: "m3"})
		if !errors.Is(err, boom) {
			t.Fatalf("got %v, want wrapped db error", err)
		}
	})
}
