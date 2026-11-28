package checkin

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

func today() time.Time { return time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC) }

func rec(id string, daysAgo int, status roadmap.SessionPlanStatus) SessionRecord {
	return SessionRecord{
		SessionPlanID: id,
		Date:          today().AddDate(0, 0, -daysAgo),
		SlotTime:      "18:00-19:00",
		Status:        status,
		Source:        roadmap.SessionPlanSourceScheduled,
	}
}

func TestIsMissed_Skipped(t *testing.T) {
	if !IsMissed(ptr(rec("a", 1, roadmap.SessionPlanStatusSkipped)), today()) {
		t.Fatal("skipped should be missed")
	}
}

func TestIsMissed_AbortedNotForPain(t *testing.T) {
	if !IsMissed(ptr(rec("a", 1, roadmap.SessionPlanStatusAborted)), today()) {
		t.Fatal("aborted (not pain) should be missed")
	}
}

func TestIsMissed_AbortedForPainIsNotMissed(t *testing.T) {
	r := rec("a", 1, roadmap.SessionPlanStatusAborted)
	r.StoppedForPain = true
	if IsMissed(&r, today()) {
		t.Fatal("pain abort should not be missed")
	}
}

func TestIsMissed_PastPending(t *testing.T) {
	if !IsMissed(ptr(rec("a", 1, roadmap.SessionPlanStatusPending)), today()) {
		t.Fatal("past pending should be missed")
	}
}

func TestIsMissed_TodayPendingIsNotMissed(t *testing.T) {
	if IsMissed(ptr(rec("a", 0, roadmap.SessionPlanStatusPending)), today()) {
		t.Fatal("today pending should not be missed")
	}
}

func TestIsMissed_Completed(t *testing.T) {
	if IsMissed(ptr(rec("a", 1, roadmap.SessionPlanStatusCompleted)), today()) {
		t.Fatal("completed should not be missed")
	}
}

func TestMissedStreak_ThreeMissed(t *testing.T) {
	history := []SessionRecord{
		rec("c", 3, roadmap.SessionPlanStatusSkipped),
		rec("a", 6, roadmap.SessionPlanStatusCompleted),
		rec("d", 1, roadmap.SessionPlanStatusPending),
		rec("b", 5, roadmap.SessionPlanStatusSkipped),
	}
	got, ok := MissedStreak(history, today())
	if !ok || len(got) != StreakLength {
		t.Fatalf("want streak of %d, got ok=%v len=%d", StreakLength, ok, len(got))
	}
	for i, id := range []string{"b", "c", "d"} {
		if got[i].SessionPlanID != id {
			t.Fatalf("pos %d: want %s got %s", i, id, got[i].SessionPlanID)
		}
	}
}

func TestMissedStreak_CompletedBreaks(t *testing.T) {
	history := []SessionRecord{
		rec("a", 4, roadmap.SessionPlanStatusSkipped),
		rec("b", 3, roadmap.SessionPlanStatusCompleted),
		rec("c", 2, roadmap.SessionPlanStatusSkipped),
		rec("d", 1, roadmap.SessionPlanStatusSkipped),
	}
	if _, ok := MissedStreak(history, today()); ok {
		t.Fatal("completed should break the streak")
	}
}

func TestMissedStreak_PainStopIgnored(t *testing.T) {
	pain := rec("p", 2, roadmap.SessionPlanStatusAborted)
	pain.StoppedForPain = true
	history := []SessionRecord{
		rec("a", 4, roadmap.SessionPlanStatusSkipped),
		rec("b", 3, roadmap.SessionPlanStatusSkipped),
		pain,
		rec("d", 1, roadmap.SessionPlanStatusSkipped),
	}
	got, ok := MissedStreak(history, today())
	if !ok {
		t.Fatal("expected streak")
	}
	for _, r := range got {
		if r.SessionPlanID == "p" {
			t.Fatal("pain session must not be in result")
		}
	}
}

func TestMissedStreak_IgnoresNonScheduled(t *testing.T) {
	adhoc := rec("x", 2, roadmap.SessionPlanStatusCompleted)
	adhoc.Source = roadmap.SessionPlanSourceAdHoc
	history := []SessionRecord{
		rec("a", 4, roadmap.SessionPlanStatusSkipped),
		rec("b", 3, roadmap.SessionPlanStatusSkipped),
		adhoc,
		rec("d", 1, roadmap.SessionPlanStatusSkipped),
	}
	if _, ok := MissedStreak(history, today()); !ok {
		t.Fatal("ad hoc session must not break the streak")
	}
}

func TestMissedStreak_FutureIgnored(t *testing.T) {
	history := []SessionRecord{
		rec("a", 3, roadmap.SessionPlanStatusSkipped),
		rec("b", 2, roadmap.SessionPlanStatusSkipped),
		rec("t", 0, roadmap.SessionPlanStatusPending),
		rec("f", -2, roadmap.SessionPlanStatusPending),
	}
	if _, ok := MissedStreak(history, today()); ok {
		t.Fatal("today/future sessions must not count")
	}
}

func TestMissedStreak_FewerThanThree(t *testing.T) {
	history := []SessionRecord{
		rec("a", 2, roadmap.SessionPlanStatusSkipped),
		rec("b", 1, roadmap.SessionPlanStatusSkipped),
	}
	if _, ok := MissedStreak(history, today()); ok {
		t.Fatal("fewer than three must not be a streak")
	}
}

func ptr(r SessionRecord) *SessionRecord { return &r }
