package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/solo_match/application/service"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/matchmaker"
)

type emptyQueue struct{}

func (emptyQueue) IsUserInQueue(context.Context, string) (bool, error) { return false, nil }

func (r *memRepo) FindByID(_ context.Context, id string) (*aggregate.SoloMatch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, match := range r.saved {
		if match.ID() == id {
			return match, nil
		}
	}
	return nil, nil
}

func TestInviteService_AcceptReplayReturnsOnlyClaimantsMatch(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() {
		if err := rdb.Close(); err != nil {
			t.Error(err)
		}
	})
	repo, events := newMemRepo(), &recorder{}
	svc := service.NewInviteService(&service.InviteDependencies{
		Store: matchmaker.NewRedisInviteStore(rdb), Matches: repo, Queue: emptyQueue{},
		Players: &memLock{held: map[string]bool{}}, Starter: newService(repo, events), Now: time.Now,
	})
	ctx := context.Background()
	invite, err := svc.Create(ctx, "alice", "", false)
	if err != nil {
		t.Fatal(err)
	}
	match, err := svc.Accept(ctx, invite.Code, "bob")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := svc.Accept(ctx, invite.Code, "bob")
	if err != nil || replay == nil || replay.ID() != match.ID() {
		t.Fatalf("replay: got %+v, %v, want match %s", replay, err, match.ID())
	}
	if _, err := svc.Accept(ctx, invite.Code, "other"); !errors.Is(err, derror.ErrInviteNotFound) {
		t.Fatalf("replay by another user: got %v, want ErrInviteNotFound", err)
	}
	if len(events.events) != 1 {
		t.Fatalf("match events: got %d, want one", len(events.events))
	}
}
