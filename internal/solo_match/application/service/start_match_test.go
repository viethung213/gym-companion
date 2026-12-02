package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/application/service"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

type memRepo struct {
	mu     sync.Mutex
	active map[string]*aggregate.SoloMatch
	saved  []*aggregate.SoloMatch
}

func newMemRepo() *memRepo { return &memRepo{active: map[string]*aggregate.SoloMatch{}} }

func (r *memRepo) Save(_ context.Context, m *aggregate.SoloMatch) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saved = append(r.saved, m)
	for _, p := range m.Participants() {
		r.active[p.UserID()] = m
	}
	return nil
}

func (r *memRepo) FindActiveByUserID(_ context.Context, userID string) (*aggregate.SoloMatch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active[userID], nil
}

type fixedExercise struct{}

func (fixedExercise) GetRandomChallenge(context.Context) (*port.ExerciseChallenge, error) {
	return &port.ExerciseChallenge{ExerciseID: "ex", ExerciseName: "Squat", ChallengeType: valueobject.ChallengeTypeReps}, nil
}

type recorder struct {
	mu     sync.Mutex
	events []any
}

func (r *recorder) RecordEvents(_ context.Context, evs []any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, evs...)
	return nil
}

type memLock struct {
	mu   sync.Mutex
	held map[string]bool
}

func (l *memLock) WithPlayers(ctx context.Context, ids []string, fn func(context.Context) error) error {
	release, err := l.Acquire(ctx, ids...)
	if err != nil {
		return err
	}
	defer release()
	return fn(ctx)
}

func (l *memLock) Acquire(_ context.Context, ids ...string) (func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, id := range ids {
		if l.held[id] {
			return nil, derror.ErrUserBusy
		}
	}
	for _, id := range ids {
		l.held[id] = true
	}
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, id := range ids {
			delete(l.held, id)
		}
	}, nil
}

func newService(repo *memRepo, rec *recorder) *service.StartMatchService {
	now := func() time.Time { return time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC) }
	return service.NewStartMatchService(repo, fixedExercise{}, rec, &memLock{held: map[string]bool{}}, now)
}

func TestStartPvP_CreatesMatchAndEvent(t *testing.T) {
	repo, rec := newMemRepo(), &recorder{}
	m, err := newService(repo, rec).StartPvP(context.Background(), "a", "b", valueobject.MatchSourceInvite)
	if err != nil {
		t.Fatal(err)
	}
	if m.Source() != valueobject.MatchSourceInvite || len(repo.saved) != 1 {
		t.Fatalf("source=%s saved=%d", m.Source(), len(repo.saved))
	}
	started, ok := rec.events[0].(*event.SoloMatchStarted)
	if !ok || started.Player1ID != "a" || started.Player2ID != "b" || started.Source != "INVITE" || started.BotUserID != "" {
		t.Fatalf("event = %+v", rec.events[0])
	}
}

func TestStartInvite_UsesClaimedMatchID(t *testing.T) {
	repo, rec := newMemRepo(), &recorder{}
	match, err := newService(repo, rec).StartInvite(context.Background(), "reserved-id", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	if match.ID() != "reserved-id" || match.Source() != valueobject.MatchSourceInvite {
		t.Fatalf("created match: got %s/%s, want reserved-id/INVITE", match.ID(), match.Source())
	}
	started, ok := rec.events[0].(*event.SoloMatchStarted)
	if !ok || started.MatchID != "reserved-id" {
		t.Fatalf("event: got %+v, want reserved-id", rec.events[0])
	}
}

func TestStartPvP_RejectsUserWithActiveMatch(t *testing.T) {
	repo, rec := newMemRepo(), &recorder{}
	svc := newService(repo, rec)
	if _, err := svc.StartPvP(context.Background(), "a", "b", valueobject.MatchSourceQueue); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartPvP(context.Background(), "c", "b", valueobject.MatchSourceInvite); !errors.Is(err, derror.ErrActiveMatchAlreadyExists) {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.StartPvP(context.Background(), "x", "x", valueobject.MatchSourceInvite); err == nil {
		t.Fatal("expected error when both players are the same user")
	}
}

func TestStartPvP_LockPreventsSecondMatch(t *testing.T) {
	repo, rec := newMemRepo(), &recorder{}
	svc := newService(repo, rec)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, other := range []string{"b", "c"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = svc.StartPvP(context.Background(), "a", other, valueobject.MatchSourceInvite)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, derror.ErrUserBusy), errors.Is(err, derror.ErrActiveMatchAlreadyExists):
		default:
			t.Fatalf("unexpected err %v", err)
		}
	}
	if ok != 1 || len(repo.saved) != 1 {
		t.Fatalf("successes=%d saved=%d, want exactly one match for user a", ok, len(repo.saved))
	}
}

func TestStartWithBot_SourceQueue(t *testing.T) {
	repo, rec := newMemRepo(), &recorder{}
	m, err := newService(repo, rec).StartWithBot(context.Background(), "a", "bot-1")
	if err != nil {
		t.Fatal(err)
	}
	started, ok := rec.events[0].(*event.SoloMatchStarted)
	if !ok {
		t.Fatalf("event = %T", rec.events[0])
	}
	if m.Source() != valueobject.MatchSourceQueue || started.BotUserID != "bot-1" || started.Player2ID != "bot-1" {
		t.Fatalf("source=%s event=%+v", m.Source(), started)
	}
}
