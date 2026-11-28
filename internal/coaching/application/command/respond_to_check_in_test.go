package command

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	domainevent "github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/coaching/domain/taxonomy"
)

// countingRepo counts roadmap saves and can fail them.
type countingRepo struct {
	*listRepo
	saves   int
	saveErr error
}

func (c *countingRepo) Save(ctx context.Context, r *roadmap.Roadmap) error {
	if c.saveErr != nil {
		return c.saveErr
	}
	c.saves++
	return c.listRepo.Save(ctx, r)
}

type stepCatalog struct {
	fail     bool
	notFound bool
}

func (s stepCatalog) GetByID(_ context.Context, id string) (port.Exercise, error) {
	switch {
	case s.fail:
		return port.Exercise{}, errors.New("catalog down")
	case s.notFound:
		return port.Exercise{}, fmt.Errorf("%w: %s", port.ErrExerciseNotFound, id)
	}
	return port.Exercise{ExerciseID: id, Equipment: taxonomy.EquipmentBarbell}, nil
}

func (stepCatalog) SearchByFilter(context.Context, *port.ExerciseFilter) ([]port.Exercise, error) {
	return nil, nil
}

type respEnv struct {
	h      *RespondToCheckInHandler
	repo   *countingRepo
	stored *memCheckIns
	outbox *captureOutbox
}

func newRespEnv(t *testing.T, rms ...*roadmap.Roadmap) *respEnv {
	t.Helper()
	repo := &countingRepo{listRepo: &listRepo{memRepo: newMemRepo()}}
	for _, r := range rms {
		_ = repo.listRepo.Save(context.Background(), r)
	}
	stored := newMemCheckIns()
	c, err := checkin.NewMissedStreak("ci-1", ciUser, []time.Time{ciDay(9)}, ciDay(16))
	if err != nil {
		t.Fatal(err)
	}
	stored.byID["ci-1"] = c
	e := &respEnv{repo: repo, stored: stored, outbox: &captureOutbox{}}
	e.h = NewRespondToCheckInHandler(fakeTx{}, repo, stored, stepCatalog{}, slotProfiles{}, &recordingSlots{}, e.outbox, &fakeClock{t: ciNow()})
	return e
}

func (e *respEnv) respond(user string, choice checkin.Choice) (*RespondToCheckInResult, error) {
	return e.h.Handle(context.Background(), RespondToCheckInCommand{UserID: user, CheckInID: "ci-1", Choice: choice})
}

func (e *respEnv) status() checkin.Status {
	return e.stored.byID["ci-1"].Info().Status
}

func activeWithUpcoming(t *testing.T) *roadmap.Roadmap {
	return ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), append(threeMisses(), upcoming())...)
}

func mainSets(rm *roadmap.Roadmap, id string) int32 {
	s, _ := rm.FindSession(id)
	return s.Info().Prescription.MainExercises[0].TargetSets
}

func TestRespond_EaseLightensAndAccepts(t *testing.T) {
	e := newRespEnv(t, activeWithUpcoming(t))

	res, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.EasedSessionIDs) != 1 || res.EasedSessionIDs[0] != "up" {
		t.Errorf("eased %v", res.EasedSessionIDs)
	}
	if got := mainSets(e.repo.byID["rm"], "up"); got != 2 {
		t.Errorf("sets = %d, want 2", got)
	}
	if e.status() != checkin.StatusAccepted || res.CheckIn.Info().Status != checkin.StatusAccepted {
		t.Errorf("status %s", e.status())
	}
	if e.repo.saves != 1 {
		t.Errorf("roadmap saves = %d", e.repo.saves)
	}
	if len(e.outbox.events) != 1 {
		t.Fatalf("events %d", len(e.outbox.events))
	}
	ev, ok := e.outbox.events[0].(*domainevent.RoadmapAdjusted)
	if !ok || ev.RoadmapID != "rm" || ev.UserID != ciUser || ev.Reason != "comeback check-in (BR-AC-05)" || !ev.AdjustedAt.Equal(ciNow()) {
		t.Errorf("event %#v", e.outbox.events[0])
	}
}

// weighted is an active roadmap whose upcoming session lifts 100 kg.
func weighted(t *testing.T) *roadmap.Roadmap {
	rm := activeWithUpcoming(t)
	s, _ := rm.FindSession("up")
	info := s.Info()
	info.Prescription.MainExercises[0].TargetWeight = 100
	if err := s.RewritePrescription(info.Prescription, info.TargetMuscleGroups, info.Reasoning, ciNow()); err != nil {
		t.Fatal(err)
	}
	return rm
}

func mainWeight(rm *roadmap.Roadmap, id string) float32 {
	s, _ := rm.FindSession(id)
	return s.Info().Prescription.MainExercises[0].TargetWeight
}

func TestRespond_EaseCutsWeightByLoadStep(t *testing.T) {
	e := newRespEnv(t, weighted(t))
	if _, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days); err != nil {
		t.Fatal(err)
	}
	if got := mainWeight(e.repo.byID["rm"], "up"); got != 90 {
		t.Errorf("weight = %v, want 90", got)
	}
}

func TestRespond_CatalogOutage_FailsClosed(t *testing.T) {
	e := newRespEnv(t, weighted(t))
	e.h = NewRespondToCheckInHandler(fakeTx{}, e.repo, e.stored, stepCatalog{fail: true}, slotProfiles{}, &recordingSlots{}, e.outbox, &fakeClock{t: ciNow()})

	if _, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days); err == nil {
		t.Fatal("want the catalog error")
	}
	if e.status() != checkin.StatusPending {
		t.Errorf("status %s, want PENDING", e.status())
	}
	rm := e.repo.byID["rm"]
	if e.repo.saves != 0 || len(e.outbox.events) != 0 || mainSets(rm, "up") != 3 || mainWeight(rm, "up") != 100 {
		t.Error("an outage must change nothing")
	}
}

func TestRespond_ExerciseNotInCatalog_KeepsWeight(t *testing.T) {
	e := newRespEnv(t, weighted(t))
	e.h = NewRespondToCheckInHandler(fakeTx{}, e.repo, e.stored, stepCatalog{notFound: true}, slotProfiles{}, &recordingSlots{}, e.outbox, &fakeClock{t: ciNow()})

	if _, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days); err != nil {
		t.Fatal(err)
	}
	rm := e.repo.byID["rm"]
	if e.status() != checkin.StatusAccepted || mainSets(rm, "up") != 2 {
		t.Errorf("status %s sets %d, want ACCEPTED and eased", e.status(), mainSets(rm, "up"))
	}
	if got := mainWeight(rm, "up"); got != 100 {
		t.Errorf("weight = %v, want 100 (step 0)", got)
	}
}

func TestRespond_NothingEasable_StillAccepts(t *testing.T) {
	e := newRespEnv(t, ciRoadmap(t, "rm", roadmap.StatusActive, ciDay(2), threeMisses()...))

	res, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.EasedSessionIDs) != 0 || e.status() != checkin.StatusAccepted {
		t.Errorf("res %+v status %s", res, e.status())
	}
	if e.repo.saves != 0 || len(e.outbox.events) != 0 {
		t.Errorf("saves %d events %d", e.repo.saves, len(e.outbox.events))
	}
}

func TestRespond_NoActiveRoadmap_AcceptsWithNothingEased(t *testing.T) {
	e := newRespEnv(t)
	res, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.EasedSessionIDs) != 0 || e.status() != checkin.StatusAccepted {
		t.Errorf("res %+v status %s", res, e.status())
	}
	if len(e.outbox.events) != 0 {
		t.Errorf("events %d", len(e.outbox.events))
	}
}

// racedCheckIns loads a PENDING row whose conditional transition then loses.
type racedCheckIns struct{ *memCheckIns }

func (racedCheckIns) Transition(context.Context, *checkin.CheckIn) error {
	return checkin.ErrNotPending
}

// recordingTx records the error fn returned, which a real manager rolls back on.
type recordingTx struct{ err error }

func (r *recordingTx) WithTransaction(ctx context.Context, fn func(context.Context) error) error {
	r.err = fn(ctx)
	return r.err
}

func TestRespond_LostRace_RollsBackTheEase(t *testing.T) {
	e := newRespEnv(t, activeWithUpcoming(t))
	tx := &recordingTx{}
	e.h = NewRespondToCheckInHandler(tx, e.repo, racedCheckIns{e.stored}, stepCatalog{}, slotProfiles{}, &recordingSlots{}, e.outbox, &fakeClock{t: ciNow()})

	if _, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days); !errors.Is(err, checkin.ErrNotPending) {
		t.Errorf("err = %v, want ErrNotPending", err)
	}
	if e.repo.saves != 1 || !errors.Is(tx.err, checkin.ErrNotPending) {
		t.Errorf("saves %d tx err %v: the ease must share the failing transaction", e.repo.saves, tx.err)
	}
}

func TestRespond_KeepChangesNothing(t *testing.T) {
	e := newRespEnv(t, activeWithUpcoming(t))

	res, err := e.respond(ciUser, checkin.ChoiceKeep)
	if err != nil {
		t.Fatal(err)
	}
	if e.status() != checkin.StatusDeclined || len(res.EasedSessionIDs) != 0 {
		t.Errorf("status %s eased %v", e.status(), res.EasedSessionIDs)
	}
	if e.repo.saves != 0 || len(e.outbox.events) != 0 || mainSets(e.repo.byID["rm"], "up") != 3 {
		t.Error("keep must not touch the roadmap")
	}
}

func TestRespond_OtherUsersCheckIn(t *testing.T) {
	e := newRespEnv(t, activeWithUpcoming(t))
	if _, err := e.respond("someone-else", checkin.ChoiceEaseNext7Days); !errors.Is(err, checkin.ErrNotFound) {
		t.Errorf("err = %v", err)
	}
	if e.status() != checkin.StatusPending || e.repo.saves != 0 {
		t.Error("another user's call must change nothing")
	}
}

func TestRespond_Twice(t *testing.T) {
	e := newRespEnv(t, activeWithUpcoming(t))
	if _, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days); err != nil {
		t.Fatal(err)
	}
	if _, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days); !errors.Is(err, checkin.ErrNotPending) {
		t.Errorf("err = %v", err)
	}
	if e.repo.saves != 1 || len(e.outbox.events) != 1 || mainSets(e.repo.byID["rm"], "up") != 2 {
		t.Error("second call must not ease again")
	}
}

func TestRespond_WeeksLater_StillAnswerable(t *testing.T) {
	e := newRespEnv(t, activeWithUpcoming(t))
	e.h = NewRespondToCheckInHandler(fakeTx{}, e.repo, e.stored, stepCatalog{}, slotProfiles{}, &recordingSlots{}, e.outbox, &fakeClock{t: ciDay(30)})

	if _, err := e.respond(ciUser, checkin.ChoiceKeep); err != nil {
		t.Errorf("err = %v, want a late answer accepted", err)
	}
	if got := e.status(); got != checkin.StatusDeclined {
		t.Errorf("status %s, want DECLINED", got)
	}
}

func TestRespond_RoadmapSaveFails_CheckInStaysPending(t *testing.T) {
	e := newRespEnv(t, activeWithUpcoming(t))
	e.repo.saveErr = roadmap.ErrRoadmapChanged

	if _, err := e.respond(ciUser, checkin.ChoiceEaseNext7Days); !errors.Is(err, roadmap.ErrRoadmapChanged) {
		t.Errorf("err = %v", err)
	}
	if e.status() != checkin.StatusPending {
		t.Errorf("stored status %s, want PENDING", e.status())
	}
	if len(e.outbox.events) != 0 {
		t.Error("no event on failure")
	}
}

func cloneCheckIn(c *checkin.CheckIn) *checkin.CheckIn {
	info := c.Info()
	return checkin.Rehydrate(&info)
}
