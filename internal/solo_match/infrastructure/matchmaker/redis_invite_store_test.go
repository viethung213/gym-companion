package matchmaker_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/matchmaker"
)

func newInviteStore(t *testing.T) (*matchmaker.RedisInviteStore, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	return matchmaker.NewRedisInviteStore(redis.NewClient(&redis.Options{Addr: mr.Addr()})), mr
}

func createOpenInvite(t *testing.T, store *matchmaker.RedisInviteStore, ctx context.Context, invite *entity.Invite) {
	t.Helper()
	if _, _, err := store.Create(ctx, invite, false); err != nil {
		t.Fatal(err)
	}
}

func openInvite(code, inviter string) *entity.Invite {
	now := time.Now().UTC()
	return &entity.Invite{Code: code, InviterID: inviter, CreatedAt: now, ExpiresAt: now.Add(10 * time.Minute)}
}

func TestInviteStore_SaveGetAndOpenByInviter(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	inv := openInvite("K7Q2M9XA", "alice")
	inv.InviteeID = "bob"
	createOpenInvite(t, store, ctx, inv)
	got, err := store.Get(ctx, "K7Q2M9XA")
	if err != nil || got == nil || got.InviterID != "alice" || got.InviteeID != "bob" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	open, err := store.OpenByInviter(ctx, "alice")
	if err != nil || open == nil || open.Code != "K7Q2M9XA" {
		t.Fatalf("OpenByInviter = %+v, %v", open, err)
	}
	missing, err := store.Get(ctx, "ZZZZZZZZ")
	if err != nil || missing != nil {
		t.Fatalf("missing = %+v, %v", missing, err)
	}
}

func TestInviteStore_SaveExpiresAfterTTL(t *testing.T) {
	store, mr := newInviteStore(t)
	ctx := context.Background()
	createOpenInvite(t, store, ctx, openInvite("K7Q2M9XA", "alice"))
	mr.FastForward(11 * time.Minute)
	if got, _ := store.Get(ctx, "K7Q2M9XA"); got != nil {
		t.Fatal("invite should have expired")
	}
	if open, _ := store.OpenByInviter(ctx, "alice"); open != nil {
		t.Fatal("inviter pointer should have expired")
	}
}

func TestInviteStore_CreateReusesAndReplacesOpenLink(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	first := openInvite("K7Q2M9XA", "alice")
	second := openInvite("NZ8AC7XP", "alice")
	got, replaced, err := store.Create(ctx, first, false)
	if err != nil || got == nil || got.Code != first.Code || replaced != "" {
		t.Fatalf("initial create: got %+v, %q, %v", got, replaced, err)
	}
	got, replaced, err = store.Create(ctx, second, false)
	if err != nil || got == nil || got.Code != first.Code ||
		!got.ExpiresAt.Equal(first.ExpiresAt) || replaced != "" {
		t.Fatalf("repeat create: got %+v, %q, %v", got, replaced, err)
	}
	got, replaced, err = store.Create(ctx, second, true)
	if err != nil || got == nil || got.Code != second.Code || replaced != first.Code {
		t.Fatalf("replace link: got %+v, %q, %v", got, replaced, err)
	}
	result, err := store.Result(ctx, first.Code)
	if err != nil || result == nil || result.Status != entity.InviteReplaced {
		t.Fatalf("superseded link: got %+v, %v, want REPLACED", result, err)
	}
	if _, err := store.ClaimForMatch(ctx, first.Code, "alice", "bob", "match-1"); !errors.Is(err, derror.ErrInviteNotFound) {
		t.Fatalf("claim replaced link: got %v, want ErrInviteNotFound", err)
	}
}

func TestInviteStore_ChangeRecipientRequiresReplacement(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	first := openInvite("K7Q2M9XA", "alice")
	first.InviteeID = "bob"
	createOpenInvite(t, store, ctx, first)
	second := openInvite("NZ8AC7XP", "alice")
	second.InviteeID = "chris"
	if _, _, err := store.Create(ctx, second, false); !errors.Is(err, derror.ErrInviteRecipientChanged) {
		t.Fatalf("changing the recipient without confirmation: %v", err)
	}
	current, err := store.OpenByInviter(ctx, "alice")
	if err != nil || current == nil || current.Code != first.Code || current.InviteeID != "bob" {
		t.Fatalf("unconfirmed replacement changed the open invite: %+v, %v", current, err)
	}
	got, replaced, err := store.Create(ctx, second, true)
	if err != nil || got == nil || got.InviteeID != "chris" || replaced != first.Code {
		t.Fatalf("confirmed replacement = %+v, %q, %v", got, replaced, err)
	}
}

func TestInviteStore_ConcurrentCreateReturnsOneOpenLink(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	first := openInvite("K7Q2M9XA", "alice")
	second := openInvite("NZ8AC7XP", "alice")
	type response struct {
		invite *entity.Invite
		err    error
	}
	responses := make(chan response, 2)
	start := make(chan struct{})
	for _, candidate := range []*entity.Invite{first, second} {
		go func() {
			<-start
			invite, _, err := store.Create(ctx, candidate, false)
			responses <- response{invite: invite, err: err}
		}()
	}
	close(start)
	a, b := <-responses, <-responses
	if a.err != nil || b.err != nil || a.invite == nil || b.invite == nil ||
		a.invite.Code != b.invite.Code || !a.invite.ExpiresAt.Equal(b.invite.ExpiresAt) {
		t.Fatalf("concurrent create: got %+v, %+v, want the same open link", a, b)
	}
	other := second.Code
	if a.invite.Code == second.Code {
		other = first.Code
	}
	losingInvite, err := store.Get(ctx, other)
	if err != nil || losingInvite != nil {
		t.Fatalf("losing code: got %+v, %v, want no invite", losingInvite, err)
	}
}

func TestInviteStore_RetainsOwnerAfterExpiry(t *testing.T) {
	store, mr := newInviteStore(t)
	ctx := context.Background()
	invite := openInvite("K7Q2M9XA", "alice")
	createOpenInvite(t, store, ctx, invite)

	mr.FastForward(11 * time.Minute)
	result, err := store.Result(ctx, invite.Code)
	if err != nil || result == nil || result.InviterID != "alice" ||
		!result.ExpiresAt.Equal(invite.ExpiresAt) {
		t.Fatalf("expired result: got %+v, %v, want owner and original expiration", result, err)
	}
	mr.FastForward(10 * time.Minute)
	result, err = store.Result(ctx, invite.Code)
	if err != nil || result != nil {
		t.Fatalf("result after retention: got %+v, %v, want no result", result, err)
	}
}

func TestInviteStore_ClaimRetainsExactMatch(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	invite := openInvite("K7Q2M9XA", "alice")
	createOpenInvite(t, store, ctx, invite)
	if _, err := store.ClaimForMatch(ctx, invite.Code, "alice", "bob", "match-1"); err != nil {
		t.Fatal(err)
	}
	result, err := store.Result(ctx, invite.Code)
	if err != nil || result == nil || result.AcceptorID != "bob" || result.MatchID != "match-1" {
		t.Fatalf("claimed result: got %+v, %v, want bob and match-1", result, err)
	}
	if ok, err := store.Finish(ctx, invite.Code, "wrong-match", entity.InviteMatched); err != nil || ok {
		t.Fatalf("finish wrong match: got %t, %v, want false, nil", ok, err)
	}
	if ok, err := store.Finish(ctx, invite.Code, "match-1", entity.InviteMatched); err != nil || !ok {
		t.Fatalf("finish claimed match: got %t, %v, want true, nil", ok, err)
	}
	if ok, err := store.Cancel(ctx, invite.Code, "alice"); err != nil || ok {
		t.Fatalf("cancel committed invite: got %t, %v, want false, nil", ok, err)
	}
	result, err = store.Result(ctx, invite.Code)
	if err != nil || result == nil || result.Status != entity.InviteMatched || result.MatchID != "match-1" {
		t.Fatalf("matched result: got %+v, %v, want MATCHED for match-1", result, err)
	}
}

func TestClaim_Self(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	createOpenInvite(t, store, ctx, openInvite("K7Q2M9XA", "alice"))
	if _, err := store.ClaimForMatch(ctx, "K7Q2M9XA", "alice", "alice", "match-1"); !errors.Is(err, derror.ErrInviteSelf) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := store.Get(ctx, "K7Q2M9XA"); got == nil {
		t.Fatal("a self claim must not consume the invite")
	}
}

func TestClaim_OnlyOneOfTenConcurrent(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	createOpenInvite(t, store, ctx, openInvite("K7Q2M9XA", "alice"))

	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			suffix := string(rune('a' + i))
			inv, err := store.ClaimForMatch(ctx, "K7Q2M9XA", "alice", "friend"+suffix, "match-"+suffix)
			if err == nil && inv != nil && inv.InviterID == "alice" {
				mu.Lock()
				won++
				mu.Unlock()
			} else if !errors.Is(err, derror.ErrInviteNotFound) {
				t.Errorf("unexpected err %v", err)
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("winners = %d, want 1", won)
	}
	if open, _ := store.OpenByInviter(ctx, "alice"); open != nil {
		t.Fatal("claimed invite must leave no open pointer")
	}
}

func TestCancel_RaceWithClaim(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	createOpenInvite(t, store, ctx, openInvite("K7Q2M9XA", "alice"))

	var wg sync.WaitGroup
	var cancelled bool
	var claimErr error
	wg.Add(2)
	go func() { defer wg.Done(); cancelled, _ = store.Cancel(ctx, "K7Q2M9XA", "alice") }()
	go func() {
		defer wg.Done()
		_, claimErr = store.ClaimForMatch(ctx, "K7Q2M9XA", "alice", "bob", "match-1")
	}()
	wg.Wait()
	if cancelled == (claimErr == nil) {
		t.Fatalf("exactly one must win: cancelled=%v claimErr=%v", cancelled, claimErr)
	}
}

func TestCancel_OnlyCurrentInviteOfInviter(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	createOpenInvite(t, store, ctx, openInvite("K7Q2M9XA", "alice"))
	if ok, _ := store.Cancel(ctx, "K7Q2M9XA", "mallory"); ok {
		t.Fatal("someone else must not cancel alice's invite")
	}
	if ok, _ := store.Cancel(ctx, "K7Q2M9XA", "alice"); !ok {
		t.Fatal("owner cancel failed")
	}
}

func TestInviteStore_CreateQuotaOnlyCountsNewLinks(t *testing.T) {
	store, mr := newInviteStore(t)
	ctx := context.Background()
	for i := range 10 {
		invite := openInvite("K7Q2M9X"+string(rune('A'+i)), "alice")
		if _, _, err := store.Create(ctx, invite, true); err != nil {
			t.Fatalf("create %d: %v", i+1, err)
		}
	}
	candidate := openInvite("NZ8AC7XP", "alice")
	if _, _, err := store.Create(ctx, candidate, true); !errors.Is(err, derror.ErrInviteRateLimited) {
		t.Fatalf("create 11th: got %v, want ErrInviteRateLimited", err)
	}
	if current, _, err := store.Create(ctx, candidate, false); err != nil || current == nil || current.Code != "K7Q2M9XJ" {
		t.Fatalf("reuse at quota: got %+v, %v, want the last open link", current, err)
	}
	mr.FastForward(time.Hour)
	if _, _, err := store.Create(ctx, candidate, true); err != nil {
		t.Fatalf("create after rate window: %v", err)
	}
}

func TestInviteEvents_PublishSubscribe(t *testing.T) {
	store, _ := newInviteStore(t)
	ctx := context.Background()
	ch, closeSub, err := store.SubscribeInvite(ctx, "K7Q2M9XA")
	if err != nil {
		t.Fatal(err)
	}
	defer closeSub()
	if err := store.PublishInviteEvent(ctx, "K7Q2M9XA", "MATCHED:m1"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-ch:
		if msg != "MATCHED:m1" {
			t.Fatalf("msg = %q", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no message")
	}
}
