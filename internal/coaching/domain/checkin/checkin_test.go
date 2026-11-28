package checkin

import (
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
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

func TestNewMissedStreak_SetsPending(t *testing.T) {
	info := newCI(t).Info()
	if info.Status != StatusPending || info.Kind != KindMissedStreak || !info.CreatedAt.Equal(t0()) {
		t.Fatalf("got %+v", info)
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
	if err := c.Respond(ChoiceEaseNext7Days, nil, now); err != nil {
		t.Fatal(err)
	}
	i := c.Info()
	if i.Status != StatusAccepted || i.Choice != ChoiceEaseNext7Days || i.RespondedAt == nil || !i.RespondedAt.Equal(now) {
		t.Fatalf("got %+v", i)
	}
}

func TestRespond_KeepDeclines(t *testing.T) {
	c := newCI(t)
	if err := c.Respond(ChoiceKeep, nil, t0()); err != nil {
		t.Fatal(err)
	}
	if c.Info().Status != StatusDeclined {
		t.Fatalf("got %v", c.Info().Status)
	}
}

func TestRespond_Twice(t *testing.T) {
	c := newCI(t)
	_ = c.Respond(ChoiceKeep, nil, t0())
	if err := c.Respond(ChoiceKeep, nil, t0()); !errors.Is(err, ErrNotPending) {
		t.Fatalf("got %v", err)
	}
}

func TestRespond_NoDeadline(t *testing.T) {
	c := newCI(t)
	if err := c.Respond(ChoiceKeep, nil, t0().AddDate(0, 3, 0)); err != nil {
		t.Fatalf("a months-old proposal is still answerable: %v", err)
	}
}

func TestRespond_UnknownChoice(t *testing.T) {
	c := newCI(t)
	if err := c.Respond(Choice("NOPE"), nil, t0()); !errors.Is(err, ErrInvalidChoice) {
		t.Fatalf("got %v", err)
	}
	if c.Info().Status != StatusPending {
		t.Fatal("status changed")
	}
}

func TestWithdraw_OnlyWhenPending(t *testing.T) {
	c := newCI(t)
	if err := c.Withdraw(); err != nil {
		t.Fatal(err)
	}
	if c.Info().Status != StatusWithdrawn {
		t.Fatalf("got %v", c.Info().Status)
	}
	if err := c.Withdraw(); !errors.Is(err, ErrNotPending) {
		t.Fatalf("got %v", err)
	}
	answered := newCI(t)
	_ = answered.Respond(ChoiceKeep, nil, t0())
	if err := answered.Withdraw(); !errors.Is(err, ErrNotPending) {
		t.Fatalf("answered: got %v", err)
	}
}

func TestOutdated_MissedStreakEndsWithAnyLaterCompletedSession(t *testing.T) {
	c := newCI(t)
	before, after := t0().Add(-time.Hour), t0().Add(time.Hour)
	done := func(at *time.Time, status roadmap.SessionPlanStatus) SessionRecord {
		return SessionRecord{Status: status, Source: roadmap.SessionPlanSourceAdHoc, CompletedAt: at}
	}
	for name, tc := range map[string]struct {
		history []SessionRecord
		want    bool
	}{
		"nothing":            {nil, false},
		"completed before":   {[]SessionRecord{done(&before, roadmap.SessionPlanStatusCompleted)}, false},
		"completed after":    {[]SessionRecord{done(&after, roadmap.SessionPlanStatusCompleted)}, true},
		"skipped after":      {[]SessionRecord{done(&after, roadmap.SessionPlanStatusSkipped)}, false},
		"completed, no time": {[]SessionRecord{done(nil, roadmap.SessionPlanStatusCompleted)}, false},
	} {
		if got := c.Outdated(tc.history, t0()); got != tc.want {
			t.Errorf("%s: Outdated = %v, want %v", name, got, tc.want)
		}
	}
}

func TestRehydrateAndInfoCopyDefensively(t *testing.T) {
	c := newCI(t)
	i := c.Info()
	i.Evidence[0] = t0().AddDate(1, 0, 0)
	if c.Info().Evidence[0].Equal(i.Evidence[0]) {
		t.Fatal("Info leaked slice")
	}
	_ = c.Respond(ChoiceKeep, nil, t0())
	src := c.Info()
	r := Rehydrate(&src)
	src.Evidence[0] = t0().AddDate(2, 0, 0)
	*src.RespondedAt = t0().AddDate(2, 0, 0)
	if r.Info().Evidence[0].Equal(src.Evidence[0]) || r.Info().RespondedAt.Equal(*src.RespondedAt) {
		t.Fatal("Rehydrate aliased input")
	}
}

func newStuck(t *testing.T) *CheckIn {
	t.Helper()
	c, err := NewStuckSlot("c2", "u1", "wed:17:30-19:00", []time.Time{t0().AddDate(0, 0, -3)}, t0())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func weekday(d time.Weekday) *time.Weekday { return &d }

func TestNewStuckSlot(t *testing.T) {
	info := newStuck(t).Info()
	if info.Kind != KindStuckSlot || info.Status != StatusPending || info.Slot != "wed:17:30-19:00" {
		t.Fatalf("got %+v", info)
	}
	if _, err := NewStuckSlot("c", "u", "", []time.Time{t0()}, t0()); !errors.Is(err, ErrInvalidCheckIn) {
		t.Errorf("empty slot: got %v", err)
	}
}

func TestRespond_StuckSlotChoices(t *testing.T) {
	move := newStuck(t)
	if err := move.Respond(ChoiceMoveSlot, weekday(time.Friday), t0()); err != nil {
		t.Fatal(err)
	}
	if i := move.Info(); i.Status != StatusAccepted || i.MoveTo == nil || *i.MoveTo != time.Friday {
		t.Errorf("move: %+v", i)
	}

	remove := newStuck(t)
	if err := remove.Respond(ChoiceRemoveSlot, nil, t0()); err != nil || remove.Info().Status != StatusAccepted {
		t.Errorf("remove: %v %s", err, remove.Info().Status)
	}

	keep := newStuck(t)
	if err := keep.Respond(ChoiceKeep, nil, t0()); err != nil || keep.Info().Status != StatusDeclined {
		t.Errorf("keep: %v %s", err, keep.Info().Status)
	}
}

func TestRespond_ChoiceMustFitKind(t *testing.T) {
	bad := map[string]func() error{
		"move without day": func() error { return newStuck(t).Respond(ChoiceMoveSlot, nil, t0()) },
		"move bad day":     func() error { return newStuck(t).Respond(ChoiceMoveSlot, weekday(7), t0()) },
		"ease on B2":       func() error { return newStuck(t).Respond(ChoiceEaseNext7Days, nil, t0()) },
		"move on B1":       func() error { return newCI(t).Respond(ChoiceMoveSlot, weekday(time.Friday), t0()) },
		"remove on B1":     func() error { return newCI(t).Respond(ChoiceRemoveSlot, nil, t0()) },
	}
	for name, f := range bad {
		if err := f(); !errors.Is(err, ErrInvalidChoice) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestRehydrate_CopiesMoveTo(t *testing.T) {
	c := newStuck(t)
	_ = c.Respond(ChoiceMoveSlot, weekday(time.Friday), t0())
	src := c.Info()
	r := Rehydrate(&src)
	*src.MoveTo = time.Monday
	if *r.Info().MoveTo != time.Friday {
		t.Fatal("Rehydrate aliased MoveTo")
	}
}

func TestOutdated_StuckSlotEndsOnItsSlotOrABreak(t *testing.T) {
	c := newStuck(t) // wed:17:30-19:00, proposed Sat Nov 28
	wed := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	today := wed.AddDate(0, 0, 3)
	after, before := wed.Add(18*time.Hour), t0().Add(-time.Hour)
	done := func(date time.Time, slot string, at time.Time) SessionRecord {
		return SessionRecord{Date: date, SlotTime: slot, Status: roadmap.SessionPlanStatusCompleted,
			Source: roadmap.SessionPlanSourceScheduled, CompletedAt: &at}
	}
	missed := func(date time.Time) SessionRecord {
		return SessionRecord{Date: date, SlotTime: "09:00-10:00", Status: roadmap.SessionPlanStatusSkipped,
			Source: roadmap.SessionPlanSourceScheduled}
	}
	for name, tc := range map[string]struct {
		history []SessionRecord
		want    bool
	}{
		"nothing":                 {nil, false},
		"trained on the slot":     {[]SessionRecord{done(wed, "17:30-19:00", after)}, true},
		"slot with other end":     {[]SessionRecord{done(wed, "17:30-18:30", after)}, true},
		"same day, other time":    {[]SessionRecord{done(wed, "07:00-08:00", after)}, false},
		"other day, same time":    {[]SessionRecord{done(wed.AddDate(0, 0, 1), "17:30-19:00", after)}, false},
		"on the slot, before":     {[]SessionRecord{done(wed.AddDate(0, 0, -7), "17:30-19:00", before)}, false},
		"B1 streak takes over":    {[]SessionRecord{missed(wed), missed(wed.AddDate(0, 0, 1)), missed(wed.AddDate(0, 0, 2))}, true},
		"two misses, not a break": {[]SessionRecord{missed(wed), missed(wed.AddDate(0, 0, 1))}, false},
	} {
		if got := c.Outdated(tc.history, today); got != tc.want {
			t.Errorf("%s: Outdated = %v, want %v", name, got, tc.want)
		}
	}
}
