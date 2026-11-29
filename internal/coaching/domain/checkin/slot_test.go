package checkin

import (
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// Nov 28 2026 is a Saturday; Nov 25 a Wednesday.
func wed1730() SlotDef { return SlotDef{Day: time.Wednesday, Start: "17:30", End: "19:00"} }

func mon0600() SlotDef { return SlotDef{Day: time.Monday, Start: "06:00", End: "07:30"} }

func slotRec(id string, date time.Time, slotTime string, status roadmap.SessionPlanStatus) SessionRecord {
	return SessionRecord{
		SessionPlanID: id, Date: date, SlotTime: slotTime, Status: status,
		Source: roadmap.SessionPlanSourceScheduled,
	}
}

func nov(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

// wedMisses are skipped Wednesday 17:30 sessions on the given November days.
func wedMisses(days ...int) []SessionRecord {
	out := make([]SessionRecord, 0, len(days))
	for _, d := range days {
		out = append(out, slotRec("w"+nov(d).Format("02"), nov(d), "17:30-19:00", roadmap.SessionPlanStatusSkipped))
	}
	return out
}

func TestCanonicalSlot(t *testing.T) {
	if got := CanonicalSlot(wed1730()); got != "wed:17:30-19:00" {
		t.Errorf("got %q", got)
	}
	if got := CanonicalSlot(SlotDef{Day: time.Sunday, Start: "08:00"}); got != "sun:08:00" {
		t.Errorf("got %q", got)
	}
}

func TestStuckSlots_ThreeMissesSevenDaysApart(t *testing.T) {
	got := StuckSlots(wedMisses(11, 18, 25), []SlotDef{wed1730(), mon0600()}, today())
	if len(got) != 1 || got[0].Slot != "wed:17:30-19:00" {
		t.Fatalf("got %+v", got)
	}
	want := []time.Time{nov(11), nov(18), nov(25)}
	if !slices.EqualFunc(got[0].Evidence, want, time.Time.Equal) {
		t.Errorf("evidence %v", got[0].Evidence)
	}
}

func TestStuckSlots_FourteenDayGapResets(t *testing.T) {
	if got := StuckSlots(wedMisses(4, 11, 25), []SlotDef{wed1730()}, today()); len(got) != 0 {
		t.Errorf("a 14-day gap must reset the run, got %+v", got)
	}
}

func TestStuckSlots_CompletedBreaks(t *testing.T) {
	h := append(wedMisses(4, 11, 25), slotRec("done", nov(18), "17:30-19:00", roadmap.SessionPlanStatusCompleted))
	if got := StuckSlots(h, []SlotDef{wed1730()}, today()); len(got) != 0 {
		t.Errorf("a completed session must break the run, got %+v", got)
	}
}

func TestStuckSlots_PainStopIgnored(t *testing.T) {
	pain := slotRec("pain", nov(25), "17:30-19:00", roadmap.SessionPlanStatusAborted)
	pain.StoppedForPain = true
	h := append(wedMisses(4, 11, 18), pain)
	got := StuckSlots(h, []SlotDef{wed1730()}, today())
	if len(got) != 1 {
		t.Fatalf("a pain stop must not break the run like a completion, got %+v", got)
	}
	want := []time.Time{nov(4), nov(11), nov(18)}
	if !slices.EqualFunc(got[0].Evidence, want, time.Time.Equal) {
		t.Errorf("evidence %v", got[0].Evidence)
	}
}

func TestStuckSlots_PainStopKeepsChain(t *testing.T) {
	pain := slotRec("pain", nov(11), "17:30-19:00", roadmap.SessionPlanStatusAborted)
	pain.StoppedForPain = true
	h := append(wedMisses(4, 18, 25), pain) // miss, pain, miss, miss
	got := StuckSlots(h, []SlotDef{wed1730()}, today())
	if len(got) != 1 || got[0].Run != 3 {
		t.Fatalf("a pain stop must neither count nor break the chain, got %+v", got)
	}
	want := []time.Time{nov(4), nov(18), nov(25)}
	if !slices.EqualFunc(got[0].Evidence, want, time.Time.Equal) {
		t.Errorf("evidence %v", got[0].Evidence)
	}
}

func TestStuckSlots_MissingOccurrenceBreaksChain(t *testing.T) {
	// miss, no occurrence for 14 days, miss, miss.
	if got := StuckSlots(wedMisses(4, 18, 25), []SlotDef{wed1730()}, today()); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestStuckSlots_PainStopsAloneDoNotFire(t *testing.T) {
	h := make([]SessionRecord, 0, 4)
	for _, d := range []int{4, 11, 18, 25} {
		r := slotRec("p", nov(d), "17:30-19:00", roadmap.SessionPlanStatusAborted)
		r.StoppedForPain = true
		h = append(h, r)
	}
	if got := StuckSlots(h, []SlotDef{wed1730()}, today()); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestStuckSlots_OtherSlotTimeAndSourceIgnored(t *testing.T) {
	adhoc := slotRec("adhoc", nov(18), "17:30-19:00", roadmap.SessionPlanStatusCompleted)
	adhoc.Source = roadmap.SessionPlanSourceAdHoc
	other := slotRec("other", nov(18), "06:00-07:00", roadmap.SessionPlanStatusCompleted)
	h := append(wedMisses(11, 18, 25), adhoc, other)
	if got := StuckSlots(h, []SlotDef{wed1730()}, today()); len(got) != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestStuckSlots_TodayNotCounted(t *testing.T) {
	sat := SlotDef{Day: time.Saturday, Start: "09:00", End: "10:00"}
	h := []SessionRecord{
		slotRec("a", nov(14), "09:00-10:00", roadmap.SessionPlanStatusSkipped),
		slotRec("b", nov(21), "09:00-10:00", roadmap.SessionPlanStatusSkipped),
		slotRec("c", nov(28), "09:00-10:00", roadmap.SessionPlanStatusPending),
	}
	if got := StuckSlots(h, []SlotDef{sat}, today()); len(got) != 0 {
		t.Errorf("today's session is not past, got %+v", got)
	}
}

func TestStuckSlots_NotInProfileIgnored(t *testing.T) {
	if got := StuckSlots(wedMisses(11, 18, 25), []SlotDef{mon0600()}, today()); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestStuckSlots_LongestRunFirstThenEarliestInWeek(t *testing.T) {
	mon := func(d int) SessionRecord {
		return slotRec("m", nov(d), "06:00-07:30", roadmap.SessionPlanStatusSkipped)
	}
	fri := SlotDef{Day: time.Friday, Start: "06:00", End: "07:30"}
	friRec := func(d int) SessionRecord {
		return slotRec("f", nov(d), "06:00-07:30", roadmap.SessionPlanStatusSkipped)
	}

	// Wednesday has 4 in a row, Monday 3: Wednesday first.
	h := append(wedMisses(4, 11, 18, 25), mon(9), mon(16), mon(23))
	got := StuckSlots(h, []SlotDef{mon0600(), wed1730()}, today())
	if len(got) != 2 || got[0].Slot != "wed:17:30-19:00" || got[1].Slot != "mon:06:00-07:30" {
		t.Fatalf("longest first: got %+v", got)
	}
	if got[0].Run != 4 || len(got[0].Evidence) != StreakLength || !got[0].Evidence[0].Equal(nov(11)) {
		t.Errorf("run %d evidence %v", got[0].Run, got[0].Evidence)
	}

	// A tie goes to the earliest in the week: Monday before Friday.
	h = []SessionRecord{friRec(6), friRec(13), friRec(20), mon(9), mon(16), mon(23)}
	got = StuckSlots(h, []SlotDef{fri, mon0600()}, today())
	if len(got) != 2 || got[0].Slot != "mon:06:00-07:30" {
		t.Fatalf("tie: got %+v", got)
	}

	// Same day, earlier start first.
	wedEarly := SlotDef{Day: time.Wednesday, Start: "06:00", End: "07:00"}
	h = append(wedMisses(11, 18, 25),
		slotRec("e", nov(11), "06:00-07:00", roadmap.SessionPlanStatusSkipped),
		slotRec("e", nov(18), "06:00-07:00", roadmap.SessionPlanStatusSkipped),
		slotRec("e", nov(25), "06:00-07:00", roadmap.SessionPlanStatusSkipped))
	got = StuckSlots(h, []SlotDef{wed1730(), wedEarly}, today())
	if len(got) != 2 || got[0].Slot != "wed:06:00-07:00" {
		t.Fatalf("same day: got %+v", got)
	}
}

func TestMoveOptions_SkipsDaysWithSameStart(t *testing.T) {
	profile := []SlotDef{
		wed1730(),
		{Day: time.Friday, Start: "17:30", End: "18:30"},
		{Day: time.Monday, Start: "06:00", End: "07:00"},
	}
	got := MoveOptions(wed1730(), profile)
	want := []time.Weekday{time.Monday, time.Tuesday, time.Thursday, time.Saturday, time.Sunday}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCanRemove(t *testing.T) {
	if CanRemove([]SlotDef{wed1730()}) || CanRemove([]SlotDef{wed1730(), wed1730()}) {
		t.Error("one distinct slot cannot be removed")
	}
	if !CanRemove([]SlotDef{wed1730(), mon0600()}) {
		t.Error("two slots: removable")
	}
}

func TestSlotKey(t *testing.T) {
	if got := SlotKey(wed1730()); got != "wed:17:30" {
		t.Errorf("got %q", got)
	}
	for _, s := range []string{"wed:17:30-19:00", "wed:17:30", "wed:17:30-18:00"} {
		if got := SlotKeyOf(s); got != "wed:17:30" {
			t.Errorf("SlotKeyOf(%q) = %q", s, got)
		}
	}
}

func TestStuckSlots_KeyIgnoresEnd(t *testing.T) {
	got := StuckSlots(wedMisses(11, 18, 25), []SlotDef{{Day: time.Wednesday, Start: "17:30", End: "18:30"}}, today())
	if len(got) != 1 || got[0].Slot != "wed:17:30-18:30" || got[0].Key != "wed:17:30" {
		t.Fatalf("got %+v", got)
	}
}

func TestFindSlot_MatchesByKey(t *testing.T) {
	profile := []SlotDef{mon0600(), {Day: time.Wednesday, Start: "17:30", End: "18:30"}}
	got, ok := FindSlot(profile, "wed:17:30-19:00")
	if !ok || got.End != "18:30" {
		t.Errorf("got %+v %v", got, ok)
	}
	if _, ok := FindSlot(profile, "wed:06:00-07:30"); ok {
		t.Error("other start matched")
	}
}

func TestSlotDef_Holds(t *testing.T) {
	cases := []struct {
		name     string
		date     time.Time
		slotTime string
		want     bool
	}{
		{"same day and start", nov(25), "17:30-19:00", true},
		{"start only", nov(25), " 17:30 ", true},
		{"other end", nov(25), "17:30-18:00", true},
		{"other weekday", nov(26), "17:30-19:00", false},
		{"other start", nov(25), "06:00-07:00", false},
	}
	for _, c := range cases {
		if got := wed1730().Holds(c.date, c.slotTime); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestChangeApplied(t *testing.T) {
	thu := time.Thursday
	moved := []SlotDef{mon0600(), {Day: time.Thursday, Start: "17:30", End: "19:00"}}
	if !ChangeApplied(moved, "wed:17:30-19:00", &thu) {
		t.Error("move: from gone and target present")
	}
	if !ChangeApplied([]SlotDef{mon0600()}, "wed:17:30-19:00", nil) {
		t.Error("remove: from gone")
	}
	if ChangeApplied([]SlotDef{mon0600()}, "wed:17:30-19:00", &thu) {
		t.Error("move: target missing")
	}
	if ChangeApplied([]SlotDef{wed1730(), mon0600()}, "wed:17:30-19:00", nil) {
		t.Error("remove: from still there")
	}
}
