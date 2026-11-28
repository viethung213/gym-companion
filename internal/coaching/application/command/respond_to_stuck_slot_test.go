package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
)

// recordingSlots records profile slot writes and fails them with err.
type recordingSlots struct {
	calls [][3]string // user, from, to
	err   error
}

func (r *recordingSlots) ReplaceSlot(_ context.Context, userID, from, to string) error {
	r.calls = append(r.calls, [3]string{userID, from, to})
	return r.err
}

func friSlot() port.Slot {
	return port.Slot{DayOfWeek: time.Friday, StartTime: "17:30", EndTime: "18:30"}
}

type stuckEnv struct {
	h      *RespondToCheckInHandler
	stored *memCheckIns
	slots  *recordingSlots
}

// newStuckEnv stores a pending B2 check-in "ci-2" about wedKey.
func newStuckEnv(t *testing.T, profiles slotProfiles) *stuckEnv {
	t.Helper()
	stored := newMemCheckIns()
	c, err := checkin.NewStuckSlot("ci-2", ciUser, wedKey, []time.Time{ciDay(4), ciDay(11), ciDay(18)}, ciDay(16))
	if err != nil {
		t.Fatal(err)
	}
	stored.byID["ci-2"] = c
	e := &stuckEnv{stored: stored, slots: &recordingSlots{}}
	repo := &countingRepo{listRepo: &listRepo{memRepo: newMemRepo()}}
	e.h = NewRespondToCheckInHandler(fakeTx{}, repo, stored, stepCatalog{}, profiles, e.slots,
		&captureOutbox{}, &fakeClock{t: ciNow()})
	return e
}

func (e *stuckEnv) respond(choice checkin.Choice, moveTo *time.Weekday) error {
	_, err := e.h.Handle(context.Background(), RespondToCheckInCommand{
		UserID: ciUser, CheckInID: "ci-2", Choice: choice, MoveTo: moveTo,
	})
	return err
}

func (e *stuckEnv) status() checkin.Status { return e.stored.byID["ci-2"].Info().Status }

func day(d time.Weekday) *time.Weekday { return &d }

func twoSlots() slotProfiles { return slotProfiles{slots: []port.Slot{wedSlot(), friSlot()}} }

func TestRespond_MoveSlotWritesProfileThenAccepts(t *testing.T) {
	e := newStuckEnv(t, twoSlots())

	if err := e.respond(checkin.ChoiceMoveSlot, day(time.Thursday)); err != nil {
		t.Fatal(err)
	}
	if len(e.slots.calls) != 1 || e.slots.calls[0] != [3]string{ciUser, wedKey, "thu:17:30-19:00"} {
		t.Errorf("writer calls %v", e.slots.calls)
	}
	info := e.stored.byID["ci-2"].Info()
	if info.Status != checkin.StatusAccepted || info.MoveTo == nil || *info.MoveTo != time.Thursday {
		t.Errorf("stored %+v", info)
	}
}

func TestRespond_RemoveSlotWritesEmptyTarget(t *testing.T) {
	e := newStuckEnv(t, twoSlots())

	if err := e.respond(checkin.ChoiceRemoveSlot, nil); err != nil {
		t.Fatal(err)
	}
	if len(e.slots.calls) != 1 || e.slots.calls[0] != [3]string{ciUser, wedKey, ""} {
		t.Errorf("writer calls %v", e.slots.calls)
	}
	if e.status() != checkin.StatusAccepted {
		t.Errorf("status %s", e.status())
	}
}

func TestRespond_RemoveLastSlotIsInvalid(t *testing.T) {
	e := newStuckEnv(t, slotProfiles{slots: []port.Slot{wedSlot()}})

	if err := e.respond(checkin.ChoiceRemoveSlot, nil); !errors.Is(err, checkin.ErrInvalidChoice) {
		t.Errorf("err = %v", err)
	}
	if len(e.slots.calls) != 0 || e.status() != checkin.StatusPending {
		t.Errorf("calls %v status %s", e.slots.calls, e.status())
	}
}

func TestRespond_MoveOntoSameStartIsInvalid(t *testing.T) {
	e := newStuckEnv(t, twoSlots())

	if err := e.respond(checkin.ChoiceMoveSlot, day(time.Friday)); !errors.Is(err, checkin.ErrInvalidChoice) {
		t.Errorf("err = %v", err)
	}
	if len(e.slots.calls) != 0 || e.status() != checkin.StatusPending {
		t.Errorf("calls %v status %s", e.slots.calls, e.status())
	}
}

func TestRespond_SlotWriterError_StaysPending(t *testing.T) {
	e := newStuckEnv(t, twoSlots())
	e.slots.err = errors.New("profile down")

	if err := e.respond(checkin.ChoiceRemoveSlot, nil); err == nil || errors.Is(err, checkin.ErrSlotGone) {
		t.Errorf("err = %v, want the writer error", err)
	}
	if e.status() != checkin.StatusPending {
		t.Errorf("status %s, want PENDING", e.status())
	}
}

func TestRespond_SlotNotReplaceable_WithdrawnAsGone(t *testing.T) {
	e := newStuckEnv(t, twoSlots())
	e.slots.err = port.ErrSlotNotReplaceable

	if err := e.respond(checkin.ChoiceMoveSlot, day(time.Thursday)); !errors.Is(err, checkin.ErrSlotGone) {
		t.Errorf("err = %v, want ErrSlotGone", err)
	}
	if e.status() != checkin.StatusWithdrawn {
		t.Errorf("status %s, want WITHDRAWN", e.status())
	}
}

// A move whose slot left the profile, with nothing on the target day, is withdrawn.
func TestRespond_SlotMissingFromProfile_WithdrawnAsGone(t *testing.T) {
	e := newStuckEnv(t, slotProfiles{slots: []port.Slot{friSlot(), monSlot()}})

	if err := e.respond(checkin.ChoiceMoveSlot, day(time.Thursday)); !errors.Is(err, checkin.ErrSlotGone) {
		t.Errorf("err = %v, want ErrSlotGone", err)
	}
	if len(e.slots.calls) != 0 || e.status() != checkin.StatusWithdrawn {
		t.Errorf("calls %v status %s", e.slots.calls, e.status())
	}
}

func TestRespond_ProfileReadError_StaysPending(t *testing.T) {
	e := newStuckEnv(t, slotProfiles{err: errors.New("profile down")})

	if err := e.respond(checkin.ChoiceRemoveSlot, nil); err == nil {
		t.Fatal("want the profile error")
	}
	if len(e.slots.calls) != 0 || e.status() != checkin.StatusPending {
		t.Errorf("calls %v status %s", e.slots.calls, e.status())
	}
}

func TestRespond_KeepStuckSlotDeclinesAndRemembers(t *testing.T) {
	e := newStuckEnv(t, twoSlots())

	if err := e.respond(checkin.ChoiceKeep, nil); err != nil {
		t.Fatal(err)
	}
	if e.status() != checkin.StatusDeclined || len(e.slots.calls) != 0 {
		t.Errorf("status %s calls %v", e.status(), e.slots.calls)
	}
	declined, _ := e.stored.DeclinedSlots(context.Background(), ciUser)
	if want := "wed:17:30"; len(declined) != 1 || !declined[want] {
		t.Errorf("declined %v, want the key %s", declined, want)
	}
}

func TestRespond_KeepMissedStreakDoesNotDeclineASlot(t *testing.T) {
	e := newRespEnv(t, activeWithUpcoming(t))
	if _, err := e.respond(ciUser, checkin.ChoiceKeep); err != nil {
		t.Fatal(err)
	}
	if len(e.stored.declined) != 0 {
		t.Errorf("declined %v", e.stored.declined)
	}
}

// liveProfile is a profile the slot writer really changes, failing writes with err.
type liveProfile struct {
	slots []port.Slot
	err   error
}

func (l *liveProfile) GetProfile(_ context.Context, userID string) (port.Profile, error) {
	return port.Profile{UserID: userID, AvailableSlots: append([]port.Slot(nil), l.slots...)}, nil
}

func (l *liveProfile) ReplaceSlot(_ context.Context, _, from, to string) error {
	if l.err != nil {
		return l.err
	}
	for i, s := range l.slots {
		def := checkin.SlotDef{Day: s.DayOfWeek, Start: s.StartTime, End: s.EndTime}
		if checkin.CanonicalSlot(def) != from {
			continue
		}
		if to == "" {
			l.slots = append(l.slots[:i], l.slots[i+1:]...)
			return nil
		}
		l.slots[i] = port.Slot{DayOfWeek: time.Thursday, StartTime: "17:30", EndTime: "19:00"} // tests move to thu
		return nil
	}
	return port.ErrSlotNotReplaceable
}

// flakyCheckIns fails the next Transition with a connection error.
type flakyCheckIns struct {
	*memCheckIns
	fail bool
}

func (f *flakyCheckIns) Transition(ctx context.Context, c *checkin.CheckIn) error {
	if f.fail {
		f.fail = false
		return errors.New("connection reset")
	}
	return f.memCheckIns.Transition(ctx, c)
}

func TestRespond_TransitionFailsAfterSlotWrite_RetryAccepts(t *testing.T) {
	e := newStuckEnv(t, twoSlots())
	live := &liveProfile{slots: []port.Slot{wedSlot(), friSlot()}}
	flaky := &flakyCheckIns{memCheckIns: e.stored, fail: true}
	e.h = NewRespondToCheckInHandler(fakeTx{}, &countingRepo{listRepo: &listRepo{memRepo: newMemRepo()}},
		flaky, stepCatalog{}, live, live, &captureOutbox{}, &fakeClock{t: ciNow()})

	if err := e.respond(checkin.ChoiceMoveSlot, day(time.Thursday)); err == nil {
		t.Fatal("first attempt: want the transition error")
	}
	if err := e.respond(checkin.ChoiceMoveSlot, day(time.Thursday)); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if e.status() != checkin.StatusAccepted {
		t.Errorf("status %s, want ACCEPTED: the profile already shows the move", e.status())
	}
}

func TestRespond_SlotNotReplaceableButAlreadyRemoved_Accepts(t *testing.T) {
	e := newStuckEnv(t, twoSlots())
	live := &liveProfile{slots: []port.Slot{wedSlot(), friSlot()}}
	e.h = NewRespondToCheckInHandler(fakeTx{}, &countingRepo{listRepo: &listRepo{memRepo: newMemRepo()}},
		e.stored, stepCatalog{}, live, removedMeanwhile{live}, &captureOutbox{}, &fakeClock{t: ciNow()})

	if err := e.respond(checkin.ChoiceRemoveSlot, nil); err != nil {
		t.Fatal(err)
	}
	if e.status() != checkin.StatusAccepted {
		t.Errorf("status %s, want ACCEPTED", e.status())
	}
}

// removedMeanwhile removes the slot as a concurrent writer would, then refuses the write.
type removedMeanwhile struct{ live *liveProfile }

func (r removedMeanwhile) ReplaceSlot(ctx context.Context, userID, from, _ string) error {
	_ = r.live.ReplaceSlot(ctx, userID, from, "")
	return port.ErrSlotNotReplaceable
}

func TestRespond_EndTimeEdited_WritesTheProfileSlot(t *testing.T) {
	e := newStuckEnv(t, slotProfiles{slots: []port.Slot{wedShort(), friSlot()}})

	if err := e.respond(checkin.ChoiceRemoveSlot, nil); err != nil {
		t.Fatal(err)
	}
	if len(e.slots.calls) != 1 || e.slots.calls[0] != [3]string{ciUser, "wed:17:30-18:30", ""} {
		t.Errorf("writer calls %v", e.slots.calls)
	}
}
