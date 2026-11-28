package checkin

import (
	"errors"
	"testing"
	"time"
)

func t0() time.Time { return time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC) }

func newCI(t *testing.T) *CheckIn {
	t.Helper()
	c, err := NewMissedStreak("c1", "u1", []time.Time{t0().AddDate(0, 0, -3)}, t0())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewMissedStreak_SetsPendingAndExpiry(t *testing.T) {
	info := newCI(t).Info()
	if info.Status != StatusPending || info.Kind != KindMissedStreak {
		t.Fatalf("got %+v", info)
	}
	if !info.ExpiresAt.Equal(t0().Add(ProposalLifetime)) || !info.CreatedAt.Equal(t0()) {
		t.Fatalf("expiry %v", info.ExpiresAt)
	}
}

func TestNewMissedStreak_RejectsEmptyIDsOrEvidence(t *testing.T) {
	ev := []time.Time{t0()}
	for name, f := range map[string]func() (*CheckIn, error){
		"id":       func() (*CheckIn, error) { return NewMissedStreak("", "u", ev, t0()) },
		"user":     func() (*CheckIn, error) { return NewMissedStreak("c", "", ev, t0()) },
		"evidence": func() (*CheckIn, error) { return NewMissedStreak("c", "u", nil, t0()) },
	} {
		if _, err := f(); !errors.Is(err, ErrInvalidCheckIn) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestRespond_EaseAccepts(t *testing.T) {
	c := newCI(t)
	now := t0().Add(time.Hour)
	if err := c.Respond(ChoiceEaseNext7Days, now); err != nil {
		t.Fatal(err)
	}
	i := c.Info()
	if i.Status != StatusAccepted || i.Choice != ChoiceEaseNext7Days || i.RespondedAt == nil || !i.RespondedAt.Equal(now) {
		t.Fatalf("got %+v", i)
	}
}

func TestRespond_KeepDeclines(t *testing.T) {
	c := newCI(t)
	if err := c.Respond(ChoiceKeep, t0()); err != nil {
		t.Fatal(err)
	}
	if c.Info().Status != StatusDeclined {
		t.Fatalf("got %v", c.Info().Status)
	}
}

func TestRespond_Twice(t *testing.T) {
	c := newCI(t)
	_ = c.Respond(ChoiceKeep, t0())
	if err := c.Respond(ChoiceKeep, t0()); !errors.Is(err, ErrNotPending) {
		t.Fatalf("got %v", err)
	}
}

func TestRespond_AfterExpiry(t *testing.T) {
	c := newCI(t)
	if err := c.Respond(ChoiceKeep, t0().Add(ProposalLifetime)); !errors.Is(err, ErrExpired) {
		t.Fatalf("got %v", err)
	}
	if c.Info().Status != StatusPending {
		t.Fatal("status changed")
	}
}

func TestRespond_UnknownChoice(t *testing.T) {
	c := newCI(t)
	if err := c.Respond(Choice("NOPE"), t0()); !errors.Is(err, ErrInvalidChoice) {
		t.Fatalf("got %v", err)
	}
	if c.Info().Status != StatusPending {
		t.Fatal("status changed")
	}
}

func TestExpire_OnlyWhenPendingAndDue(t *testing.T) {
	c := newCI(t)
	if err := c.Expire(t0().Add(time.Hour)); err == nil {
		t.Fatal("expected error before expiry")
	}
	if err := c.Expire(t0().Add(ProposalLifetime)); err != nil {
		t.Fatal(err)
	}
	if c.Info().Status != StatusExpired {
		t.Fatal("not expired")
	}
	if err := c.Expire(t0().Add(ProposalLifetime)); !errors.Is(err, ErrNotPending) {
		t.Fatalf("got %v", err)
	}
}

func TestIsOpen(t *testing.T) {
	c := newCI(t)
	if !c.IsOpen(t0()) || c.IsOpen(t0().Add(ProposalLifetime)) {
		t.Fatal("IsOpen wrong")
	}
}

func TestRehydrateAndInfoCopyDefensively(t *testing.T) {
	c := newCI(t)
	i := c.Info()
	i.Evidence[0] = t0().AddDate(1, 0, 0)
	if c.Info().Evidence[0].Equal(i.Evidence[0]) {
		t.Fatal("Info leaked slice")
	}
	_ = c.Respond(ChoiceKeep, t0())
	src := c.Info()
	r := Rehydrate(&src)
	src.Evidence[0] = t0().AddDate(2, 0, 0)
	*src.RespondedAt = t0().AddDate(2, 0, 0)
	if r.Info().Evidence[0].Equal(src.Evidence[0]) || r.Info().RespondedAt.Equal(*src.RespondedAt) {
		t.Fatal("Rehydrate aliased input")
	}
}
