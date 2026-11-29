package query

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

type pendingCheckIns struct {
	port.CheckInRepository
	c *checkin.CheckIn
}

func (p pendingCheckIns) FindPendingByUser(context.Context, string) (*checkin.CheckIn, error) {
	return p.c, nil
}

type activeRoadmap struct {
	port.RoadmapRepository
	rm *roadmap.Roadmap
}

func (a activeRoadmap) FindActiveByUser(context.Context, string) (*roadmap.Roadmap, error) {
	if a.rm == nil {
		return nil, roadmap.ErrRoadmapNotFound
	}
	return a.rm, nil
}

func day(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

func pendingCI(t *testing.T) *checkin.CheckIn {
	c, err := checkin.NewMissedStreak("ci", "u", []time.Time{day(9)}, day(16))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func roadmapWithUpcoming(t *testing.T) *roadmap.Roadmap { return roadmapWithSession(t, day(19)) }

// roadmapWithSession is an active roadmap holding one pending 17:30 session on date.
func roadmapWithSession(t *testing.T, date time.Time) *roadmap.Roadmap {
	sp, err := roadmap.NewSessionPlan(&roadmap.SessionPlanInfo{
		SessionPlanID: "up", DayPlanID: "d", WeekPlanID: "w", RoadmapID: "rm", UserID: "u",
		ScheduledDate: date, SlotTime: "17:30-19:00", EstimatedDurationMinutes: 60,
		Prescription: roadmap.WorkoutPrescription{MainExercises: []roadmap.PrescribedExercise{{
			ExerciseID: "ex", ExerciseName: "Squat", TargetSets: 3, TargetReps: 8, TargetRPE: 6,
		}}},
	}, date)
	if err != nil {
		t.Fatal(err)
	}
	d, err := roadmap.RehydrateDayPlan(&roadmap.DayPlanInfo{
		DayPlanID: "d", WeekPlanID: "w", RoadmapID: "rm", UserID: "u", ScheduledDate: date,
	}, []*roadmap.SessionPlan{sp})
	if err != nil {
		t.Fatal(err)
	}
	w, err := roadmap.RehydrateWeekPlan(&roadmap.WeekPlanInfo{
		WeekPlanID: "w", RoadmapID: "rm", UserID: "u", WeekNumber: 1, Phase: roadmap.PhaseAccumulation,
		TargetRPE: 6.5, StartDate: day(2), EndDate: day(30),
	}, []*roadmap.DayPlan{d})
	if err != nil {
		t.Fatal(err)
	}
	rm, err := roadmap.RehydrateRoadmap(&roadmap.Info{
		RoadmapID: "rm", UserID: "u", Status: roadmap.StatusActive, StartDate: day(2), EndDate: day(30), CreatedAt: day(2),
	}, []*roadmap.WeekPlan{w})
	if err != nil {
		t.Fatal(err)
	}
	return rm
}

func TestGetActiveCheckIn_ReturnsOpenWithCount(t *testing.T) {
	h := NewGetActiveCheckInHandler(pendingCheckIns{c: pendingCI(t)}, activeRoadmap{rm: roadmapWithUpcoming(t)}, profileSlots{},
		&fakeClock{t: day(18).Add(12 * time.Hour)})

	v, err := h.Handle(context.Background(), "u")
	if err != nil || v == nil {
		t.Fatalf("view %v err %v", v, err)
	}
	if v.CheckIn.Info().ID != "ci" || v.SessionsToEase != 1 {
		t.Errorf("view %+v", v)
	}
}

func TestGetActiveCheckIn_NoActiveRoadmap_CountZero(t *testing.T) {
	h := NewGetActiveCheckInHandler(pendingCheckIns{c: pendingCI(t)}, activeRoadmap{}, profileSlots{}, &fakeClock{t: day(18)})

	v, err := h.Handle(context.Background(), "u")
	if err != nil || v == nil || v.SessionsToEase != 0 {
		t.Errorf("view %+v err %v", v, err)
	}
}

func TestGetActiveCheckIn_None_ReturnsNil(t *testing.T) {
	h := NewGetActiveCheckInHandler(pendingCheckIns{}, activeRoadmap{rm: roadmapWithUpcoming(t)}, profileSlots{}, &fakeClock{t: day(18)})
	if v, err := h.Handle(context.Background(), "u"); err != nil || v != nil {
		t.Errorf("view %+v err %v", v, err)
	}
}

func TestGetActiveCheckIn_MonthsOld_StillShown(t *testing.T) {
	h := NewGetActiveCheckInHandler(pendingCheckIns{c: pendingCI(t)}, activeRoadmap{rm: roadmapWithUpcoming(t)},
		profileSlots{}, &fakeClock{t: day(16).AddDate(0, 3, 0)})
	if v, err := h.Handle(context.Background(), "u"); err != nil || v == nil {
		t.Errorf("view %+v err %v, want the card", v, err)
	}
}

func TestGetActiveCheckIn_TrainedSinceProposal_Hidden(t *testing.T) {
	rm := roadmapWithUpcoming(t)
	if err := rm.Weeks()[0].Days()[0].Sessions()[0].MarkCompleted(100, 0, day(17)); err != nil {
		t.Fatal(err)
	}
	h := NewGetActiveCheckInHandler(pendingCheckIns{c: pendingCI(t)}, activeRoadmap{rm: rm}, profileSlots{}, &fakeClock{t: day(18)})
	if v, err := h.Handle(context.Background(), "u"); err != nil || v != nil {
		t.Errorf("view %+v err %v, want hidden once the athlete trained", v, err)
	}
}

// profileSlots reports a profile holding the given slots, or fails with err.
type profileSlots struct {
	slots []port.Slot
	err   error
}

func (p profileSlots) GetProfile(_ context.Context, userID string) (port.Profile, error) {
	return port.Profile{UserID: userID, AvailableSlots: p.slots}, p.err
}

func stuckCI(t *testing.T) *checkin.CheckIn {
	c, err := checkin.NewStuckSlot("ci2", "u", "wed:17:30-19:00", []time.Time{day(4), day(11), day(18)}, day(19))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestGetActiveCheckIn_StuckSlotOptionsFromProfile(t *testing.T) {
	profile := profileSlots{slots: []port.Slot{
		{DayOfWeek: time.Wednesday, StartTime: "17:30", EndTime: "19:00"},
		{DayOfWeek: time.Friday, StartTime: "17:30", EndTime: "18:30"},
	}}
	h := NewGetActiveCheckInHandler(pendingCheckIns{c: stuckCI(t)}, activeRoadmap{}, profile, &fakeClock{t: day(20)})

	v, err := h.Handle(context.Background(), "u")
	if err != nil || v == nil {
		t.Fatalf("view %v err %v", v, err)
	}
	want := []time.Weekday{time.Monday, time.Tuesday, time.Thursday, time.Saturday, time.Sunday}
	if v.Slot != "wed:17:30-19:00" || !slices.Equal(v.MoveOptions, want) || !v.CanRemove {
		t.Errorf("view %+v", v)
	}

	one := profileSlots{slots: profile.slots[:1]}
	h = NewGetActiveCheckInHandler(pendingCheckIns{c: stuckCI(t)}, activeRoadmap{}, one, &fakeClock{t: day(20)})
	if v, _ = h.Handle(context.Background(), "u"); v.CanRemove {
		t.Error("the only slot cannot be removed")
	}
}

func TestGetActiveCheckIn_StuckSlotGoneFromProfile_NoOptions(t *testing.T) {
	profile := profileSlots{slots: []port.Slot{{DayOfWeek: time.Friday, StartTime: "17:30", EndTime: "18:30"}}}
	h := NewGetActiveCheckInHandler(pendingCheckIns{c: stuckCI(t)}, activeRoadmap{}, profile, &fakeClock{t: day(20)})

	v, err := h.Handle(context.Background(), "u")
	if err != nil || v == nil || len(v.MoveOptions) != 0 || v.CanRemove {
		t.Errorf("view %+v err %v", v, err)
	}
}

func TestGetActiveCheckIn_StuckSlotProfileError(t *testing.T) {
	h := NewGetActiveCheckInHandler(pendingCheckIns{c: stuckCI(t)}, activeRoadmap{},
		profileSlots{err: errors.New("down")}, &fakeClock{t: day(20)})
	v, err := h.Handle(context.Background(), "u")
	if err != nil || v == nil {
		t.Fatalf("a profile error must not fail the card: view %v err %v", v, err)
	}
	if v.Slot != "wed:17:30-19:00" || len(v.MoveOptions) != 0 || v.CanRemove {
		t.Errorf("view %+v, want the slot with no options", v)
	}
}

func TestGetActiveCheckIn_StuckSlotHiddenOnceItsSlotIsTrained(t *testing.T) {
	profile := profileSlots{slots: []port.Slot{{DayOfWeek: time.Wednesday, StartTime: "17:30", EndTime: "19:00"}}}
	completedOn := func(date time.Time) *roadmap.Roadmap {
		rm := roadmapWithSession(t, date)
		if err := rm.Weeks()[0].Days()[0].Sessions()[0].MarkCompleted(100, 0, date.Add(18*time.Hour)); err != nil {
			t.Fatal(err)
		}
		return rm
	}

	h := NewGetActiveCheckInHandler(pendingCheckIns{c: stuckCI(t)}, activeRoadmap{rm: completedOn(day(25))}, profile,
		&fakeClock{t: day(26)})
	if v, err := h.Handle(context.Background(), "u"); err != nil || v != nil {
		t.Errorf("Wed Nov 25 trained after the proposal: view %+v err %v, want hidden", v, err)
	}

	h = NewGetActiveCheckInHandler(pendingCheckIns{c: stuckCI(t)}, activeRoadmap{rm: completedOn(day(26))}, profile,
		&fakeClock{t: day(27)})
	if v, err := h.Handle(context.Background(), "u"); err != nil || v == nil {
		t.Errorf("a Thursday session is not the slot: view %+v err %v, want the card", v, err)
	}
}
