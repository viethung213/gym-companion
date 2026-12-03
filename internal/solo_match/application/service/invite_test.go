package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/application/service"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/matchmaker"
)

type unavailableStarter struct{}

func (unavailableStarter) StartInvite(context.Context, string, string, string) (*aggregate.SoloMatch, error) {
	return nil, errors.New("exercise service unavailable")
}

type testInviteSnapshots struct{}

func (testInviteSnapshots) FindByUserID(_ context.Context, id string) (*entity.UserSnapshot, error) {
	return entity.NewUserSnapshot(id, "Athlete", "", time.Now())
}

type testInviteNotifier struct{ recipients []string }

func (n *testInviteNotifier) QueueInviteNotification(_ context.Context, invite *entity.Invite, _ string) error {
	n.recipients = append(n.recipients, invite.InviteeID)
	return nil
}

type collidingInviteStore struct {
	port.InviteStore
	attempts int
}

func (s *collidingInviteStore) Create(ctx context.Context, invite *entity.Invite, force bool) (*entity.Invite, string, error) {
	s.attempts++
	if s.attempts == 1 {
		return nil, "", derror.ErrInviteCodeCollision
	}
	return s.InviteStore.Create(ctx, invite, force)
}

type unavailableInviteSubscription struct{ port.InviteStore }

func (unavailableInviteSubscription) SubscribeInvite(context.Context, string) (<-chan string, func(), error) {
	return nil, nil, errors.New("Pub/Sub unavailable")
}

type emptyQueue struct{}

func (emptyQueue) IsUserInQueue(context.Context, string) (bool, error) { return false, nil }

type inviteTestQueue map[string]bool

func (q inviteTestQueue) IsUserInQueue(_ context.Context, userID string) (bool, error) {
	return q[userID], nil
}

func TestInviteService_BusyInviterKeepsOpenLink(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	store := matchmaker.NewRedisInviteStore(rdb)
	queue := inviteTestQueue{"alice": true}
	svc := service.NewInviteService(&service.InviteDependencies{
		Store: store, Matches: newMemRepo(), Queue: queue,
		Players: &memLock{held: map[string]bool{}}, Snapshots: testInviteSnapshots{}, Now: time.Now,
	})
	ctx := t.Context()
	if _, err := svc.Create(ctx, "alice", "", false); !errors.Is(err, derror.ErrUserAlreadyInQueue) {
		t.Fatalf("create while queued: %v", err)
	}
	delete(queue, "alice")
	invite, err := svc.Create(ctx, "alice", "", false)
	if err != nil {
		t.Fatal(err)
	}
	queue["alice"] = true
	if _, err := svc.Accept(ctx, invite.Code, "bob"); !errors.Is(err, derror.ErrInviterBusy) {
		t.Fatalf("accept while inviter is queued: %v", err)
	}
	view, err := store.Get(ctx, invite.Code)
	if err != nil || view == nil {
		t.Fatalf("busy inviter lost the open link: %v", err)
	}
	public, err := svc.Get(ctx, invite.Code)
	if err != nil || public == nil || public.DisplayName != "Athlete" || !public.ExpiresAt.Equal(invite.ExpiresAt) {
		t.Fatalf("public invite details: %+v, %v", public, err)
	}
	if err := svc.Cancel(ctx, invite.Code, "bob"); !errors.Is(err, derror.ErrInviteNotFound) {
		t.Fatalf("cancel by a non-owner: %v", err)
	}
	if missing, err := svc.Get(ctx, "ZZZZZZZZ"); err != nil || missing != nil {
		t.Fatalf("unknown invite details: %+v, %v", missing, err)
	}
}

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

func TestInviteService_RecipientChangeAndNotification(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	store := &collidingInviteStore{InviteStore: matchmaker.NewRedisInviteStore(rdb)}
	notifier := &testInviteNotifier{}
	repo := newMemRepo()
	svc := service.NewInviteService(&service.InviteDependencies{
		Store: store, Matches: repo, Queue: emptyQueue{},
		Players: &memLock{held: map[string]bool{}}, Snapshots: testInviteSnapshots{}, Notifier: notifier, Now: time.Now,
	})
	ctx := t.Context()
	inviter, oldRecipient, newRecipient := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := svc.Create(ctx, inviter, inviter, false); !errors.Is(err, derror.ErrInvalidInvitee) {
		t.Fatalf("self as recipient: %v", err)
	}
	oldLink, err := svc.Create(ctx, inviter, oldRecipient, false)
	if err != nil || store.attempts != 2 {
		t.Fatalf("create after collision: %v, attempts %d", err, store.attempts)
	}
	if queued, err := svc.Notify(ctx, oldLink, newRecipient); err != nil || queued {
		t.Fatalf("notification requested for other recipient: queued=%v, err=%v", queued, err)
	}
	if _, err := svc.Create(ctx, inviter, newRecipient, false); !errors.Is(err, derror.ErrInviteRecipientChanged) {
		t.Fatalf("unconfirmed replacement: %v", err)
	}
	newLink, err := svc.Create(ctx, inviter, newRecipient, true)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		queued, err := svc.Notify(ctx, newLink, newRecipient)
		if err != nil || !queued {
			t.Fatalf("notification: queued=%v, err=%v", queued, err)
		}
	}
	if len(notifier.recipients) != 2 || notifier.recipients[0] != newRecipient || notifier.recipients[1] != newRecipient {
		t.Fatalf("unexpected notifications: %v", notifier.recipients)
	}
	if err := svc.Cancel(ctx, newLink.Code, inviter); err != nil {
		t.Fatal(err)
	}
	if err := svc.Cancel(ctx, newLink.Code, inviter); err != nil {
		t.Fatalf("repeat cancellation: %v", err)
	}
	if queued, err := svc.Notify(ctx, newLink, newRecipient); queued || !errors.Is(err, derror.ErrInviteNotFound) {
		t.Fatalf("notification for a cancelled invitation: queued=%v, err=%v", queued, err)
	}
	result, err := store.Result(ctx, newLink.Code)
	if err != nil || result == nil || result.Status != entity.InviteCancelled {
		t.Fatalf("cancel: %+v, %v", result, err)
	}
}

func TestInviteService_PostClaimFailureClosesInvite(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	store := matchmaker.NewRedisInviteStore(rdb)
	svc := service.NewInviteService(&service.InviteDependencies{
		Store: store, Matches: newMemRepo(), Queue: emptyQueue{},
		Players: &memLock{held: map[string]bool{}}, Starter: unavailableStarter{}, Now: time.Now,
	})
	ctx := t.Context()
	invite, err := svc.Create(ctx, "alice", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Accept(ctx, invite.Code, "bob"); !errors.Is(err, derror.ErrInviteNotFound) {
		t.Fatalf("terminal accept failure: %v", err)
	}
	result, err := store.Result(ctx, invite.Code)
	if err != nil || result == nil || result.Status != entity.InviteFailed {
		t.Fatalf("terminal invite: %+v, %v", result, err)
	}
	if _, err := svc.Create(ctx, "alice", "", false); err != nil {
		t.Fatalf("create another invite: %v", err)
	}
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

func TestInviteService_WatchCanPollWhenPubSubIsUnavailable(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() {
		if err := rdb.Close(); err != nil {
			t.Error(err)
		}
	})
	repo := newMemRepo()
	svc := service.NewInviteService(&service.InviteDependencies{
		Store: unavailableInviteSubscription{matchmaker.NewRedisInviteStore(rdb)}, Matches: repo, Queue: emptyQueue{},
		Players: &memLock{held: map[string]bool{}}, Starter: newService(repo, &recorder{}), Now: time.Now,
	})
	ctx := context.Background()
	invite, err := svc.Create(ctx, "alice", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Subscribe(ctx, invite.Code, "other"); !errors.Is(err, derror.ErrInviteNotFound) {
		t.Fatalf("subscribe as another user: got %v, want not found", err)
	}
	if _, err := svc.Accept(ctx, invite.Code, "bob"); err != nil {
		t.Fatal(err)
	}
	updates, unsubscribe, err := svc.Subscribe(ctx, invite.Code, "alice")
	if err != nil || updates != nil || unsubscribe == nil {
		t.Fatalf("watch without Pub/Sub: updates=%v, unsubscribe=%t, err=%v", updates, unsubscribe != nil, err)
	}
	defer unsubscribe()
	if _, match, err := svc.Observe(ctx, invite.Code, "alice"); match == nil || err != nil {
		t.Fatalf("poll accepted invite: match=%v, err=%v", match, err)
	}
}
