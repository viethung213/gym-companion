package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/service"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

// sweepRaceRepo lists an outdated copy while the locked row already moved on.
type sweepRaceRepo struct {
	timeoutMatchRepoMock
	unready    []*aggregate.SoloMatch
	unreadyErr error
	inProgress []*aggregate.SoloMatch
	saved      int
}

func (r *sweepRaceRepo) FindUnreadyExpiredMatches(context.Context, time.Time, int) ([]*aggregate.SoloMatch, error) {
	return r.unready, r.unreadyErr
}

func (r *sweepRaceRepo) FindExpiredInProgressMatches(context.Context, time.Time, int) ([]*aggregate.SoloMatch, error) {
	return r.inProgress, nil
}

func (r *sweepRaceRepo) Save(ctx context.Context, m *aggregate.SoloMatch) error {
	r.saved++
	return r.timeoutMatchRepoMock.Save(ctx, m)
}

func TestHandleMatchTimeout_DoesNotOverwriteConcurrentChanges(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	t.Run("a match activated after the sweep listed it is not cancelled", func(t *testing.T) {
		activated := pendingMatch(t, "m_race", now)
		must(t, activated.ActivateRoom(now.Add(59*time.Second)))
		repo := &sweepRaceRepo{
			timeoutMatchRepoMock: timeoutMatchRepoMock{matches: map[string]*aggregate.SoloMatch{"m_race": activated}},
			unready:              []*aggregate.SoloMatch{pendingMatch(t, "m_race", now)},
		}
		pub := &timeoutEventPubMock{}

		err := command.NewHandleMatchTimeoutHandler(repo, pub, &timeoutTxManagerMock{}).
			Handle(ctx, command.HandleMatchTimeoutCommand{Now: now.Add(70 * time.Second), Limit: 10})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if repo.saved != 0 || len(pub.events) != 0 {
			t.Fatalf("sweep overwrote an activated match: saves=%d events=%d", repo.saved, len(pub.events))
		}
		if repo.matches["m_race"].Status() != valueobject.MatchStatusInProgress {
			t.Errorf("expected IN_PROGRESS, got %s", repo.matches["m_race"].Status())
		}
	})

	t.Run("a match finished after the sweep listed it keeps its result", func(t *testing.T) {
		resolver := service.NewMatchResolver()
		finished := pendingMatch(t, "m_done", now)
		must(t, finished.ActivateRoom(now))
		must(t, finished.RecordParticipantResult("user_1", 10, now.Add(time.Minute), resolver))
		must(t, finished.RecordParticipantResult("user_2", 5, now.Add(time.Minute), resolver))
		stale := pendingMatch(t, "m_done", now)
		must(t, stale.ActivateRoom(now))
		repo := &sweepRaceRepo{
			timeoutMatchRepoMock: timeoutMatchRepoMock{matches: map[string]*aggregate.SoloMatch{"m_done": finished}},
			inProgress:           []*aggregate.SoloMatch{stale},
		}
		pub := &timeoutEventPubMock{}

		err := command.NewHandleMatchTimeoutHandler(repo, pub, &timeoutTxManagerMock{}).
			Handle(ctx, command.HandleMatchTimeoutCommand{Now: now.Add(40 * time.Minute), Limit: 10})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if repo.saved != 0 || len(pub.events) != 0 {
			t.Fatalf("sweep overwrote a finished match: saves=%d events=%d", repo.saved, len(pub.events))
		}
	})
}

type failingBotRepo struct{ err error }

func (r failingBotRepo) IsBot(context.Context, string) (bool, error) { return false, r.err }

func (r failingBotRepo) GetRandomBotUserID(context.Context) (string, error) { return "", r.err }

func TestHandleMatchTimeout_BotLookupFailureRecordsNothing(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	resolver := service.NewMatchResolver()
	match := pendingMatch(t, "m_bot", now)
	must(t, match.ActivateRoom(now))
	must(t, match.RecordParticipantResult("user_1", 10, now.Add(time.Minute), resolver))
	repo := &timeoutMatchRepoMock{matches: map[string]*aggregate.SoloMatch{"m_bot": match}}
	pub := &timeoutEventPubMock{}

	err := command.NewHandleMatchTimeoutHandler(repo, pub, &timeoutTxManagerMock{}, failingBotRepo{err: errors.New("db down")}).
		Handle(ctx, command.HandleMatchTimeoutCommand{Now: now.Add(40 * time.Minute), Limit: 10})
	if err != nil {
		t.Fatalf("a sweep logs per-match failures, got %v", err)
	}
	if len(pub.events) != 0 {
		t.Fatalf("events recorded without knowing whether the loser is a bot: %d", len(pub.events))
	}
}

type botSet map[string]bool

func (b botSet) IsBot(_ context.Context, userID string) (bool, error) { return b[userID], nil }

func (b botSet) GetRandomBotUserID(context.Context) (string, error) { return "", nil }

func TestHandleMatchTimeout_ReportsTheBotWhenTheBotWon(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	match := pendingMatch(t, "m_botwin", now)
	must(t, match.ActivateRoom(now))
	must(t, match.RecordParticipantResult("user_1", 10, now.Add(time.Minute), service.NewMatchResolver()))
	repo := &timeoutMatchRepoMock{matches: map[string]*aggregate.SoloMatch{"m_botwin": match}}
	pub := &timeoutEventPubMock{}

	err := command.NewHandleMatchTimeoutHandler(repo, pub, &timeoutTxManagerMock{}, botSet{"user_1": true}).
		Handle(ctx, command.HandleMatchTimeoutCommand{Now: now.Add(40 * time.Minute), Limit: 10})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pub.events) != 2 {
		t.Fatalf("expected Forfeited + Completed, got %d events", len(pub.events))
	}
	forfeited, ok1 := pub.events[0].(*event.SoloMatchForfeited)
	completed, ok2 := pub.events[1].(*event.SoloMatchCompleted)
	if !ok1 || !ok2 || forfeited.BotUserID != "user_1" || completed.BotUserID != "user_1" {
		t.Fatalf("bot winner not reported: %+v %+v", pub.events[0], pub.events[1])
	}
	if forfeited.ForfeitedByID != "user_2" || forfeited.WinnerID != "user_1" {
		t.Errorf("unexpected forfeit roles: %+v", forfeited)
	}
}

func TestHandleMatchTimeout_OneLookupFailureDoesNotSkipTheOtherSweep(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	stuck := pendingMatch(t, "m_stuck", now)
	must(t, stuck.ActivateRoom(now))
	lookupErr := errors.New("db down")
	repo := &sweepRaceRepo{
		timeoutMatchRepoMock: timeoutMatchRepoMock{matches: map[string]*aggregate.SoloMatch{"m_stuck": stuck}},
		unreadyErr:           lookupErr,
		inProgress:           []*aggregate.SoloMatch{stuck},
	}

	err := command.NewHandleMatchTimeoutHandler(repo, &timeoutEventPubMock{}, &timeoutTxManagerMock{}).
		Handle(ctx, command.HandleMatchTimeoutCommand{Now: now.Add(40 * time.Minute), Limit: 10})
	if !errors.Is(err, lookupErr) {
		t.Fatalf("lookup failure must reach the worker, got %v", err)
	}
	if stuck.Status() != valueobject.MatchStatusCancelled {
		t.Errorf("in-progress sweep was skipped: status %s", stuck.Status())
	}
}
