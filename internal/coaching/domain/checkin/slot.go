package checkin

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// SlotDef is one weekly profile slot: a weekday and an HH:MM start, with an optional end.
type SlotDef struct {
	Day   time.Weekday
	Start string
	End   string
}

// CanonicalSlot renders a slot as the profile stores it: "wed:17:30-19:00", or "wed:17:30".
func CanonicalSlot(s SlotDef) string {
	out := SlotKey(s)
	if s.End != "" {
		out += "-" + s.End
	}
	return out
}

// SlotKey identifies a slot by weekday and start, "wed:17:30": an end-time edit keeps it.
func SlotKey(s SlotDef) string {
	return strings.ToLower(s.Day.String()[:3]) + ":" + s.Start
}

// SlotKeyOf returns the key of a canonical slot string.
func SlotKeyOf(slot string) string {
	key, _, _ := strings.Cut(slot, "-")
	return key
}

// Holds reports whether a session on date at slotTime ("17:30-19:00") sits on the slot.
func (s SlotDef) Holds(date time.Time, slotTime string) bool {
	start, _, _ := strings.Cut(slotTime, "-")
	return date.Weekday() == s.Day && strings.TrimSpace(start) == s.Start
}

// StuckSlot is a profile slot whose recent sessions were all missed, one week apart.
type StuckSlot struct {
	Slot     string      // canonical slot
	Key      string      // SlotKey of the slot
	Evidence []time.Time // dates of the last StreakLength missed sessions
	Run      int         // consecutive weekly misses ending at the latest session
}

// StuckSlots returns the slots whose last StreakLength past sessions were all missed, each
// 7 days after the previous; longest run first, then earliest in the week.
func StuckSlots(history []SessionRecord, slots []SlotDef, today time.Time) []StuckSlot {
	type found struct {
		def   SlotDef
		stuck StuckSlot
	}
	hits := make([]found, 0, len(slots))
	seen := make(map[string]bool, len(slots))
	for _, s := range slots {
		key := SlotKey(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		missed := weeklyMisses(slotHistory(history, s, today), today)
		if len(missed) < StreakLength {
			continue
		}
		evidence := append([]time.Time(nil), missed[len(missed)-StreakLength:]...)
		hits = append(hits, found{def: s, stuck: StuckSlot{Slot: CanonicalSlot(s), Key: key, Evidence: evidence, Run: len(missed)}})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].stuck.Run != hits[j].stuck.Run {
			return hits[i].stuck.Run > hits[j].stuck.Run
		}
		return weekOrder(hits[i].def) < weekOrder(hits[j].def)
	})
	out := make([]StuckSlot, len(hits))
	for i, h := range hits {
		out[i] = h.stuck
	}
	return out
}

// slotHistory lists the past scheduled sessions of the slot, pain stops included, by date.
func slotHistory(history []SessionRecord, s SlotDef, today time.Time) []SessionRecord {
	out := make([]SessionRecord, 0, len(history))
	for _, r := range history {
		if r.Source != roadmap.SessionPlanSourceScheduled || !dateBefore(r.Date, today) {
			continue
		}
		if !s.Holds(r.Date, r.SlotTime) {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out
}

// weeklyMisses walks back from the latest occurrence while each is 7 days before the next and
// none completed; pain stops keep the chain uncounted. Returns missed dates, oldest first.
func weeklyMisses(past []SessionRecord, today time.Time) []time.Time {
	var missed []time.Time
	for i := len(past) - 1; i >= 0; i-- {
		if i < len(past)-1 && !sameDate(past[i].Date.AddDate(0, 0, 7), past[i+1].Date) {
			break
		}
		if past[i].StoppedForPain {
			continue
		}
		if !IsMissed(&past[i], today) {
			break
		}
		missed = append(missed, past[i].Date)
	}
	slices.Reverse(missed)
	return missed
}

// weekOrder sorts Monday first, then by start time.
func weekOrder(s SlotDef) string {
	return string(rune('0'+(int(s.Day)+6)%7)) + s.Start
}

// MoveOptions lists, Monday first, the weekdays the slot can move to: those with no
// profile slot starting at the same time.
func MoveOptions(slot SlotDef, profile []SlotDef) []time.Weekday {
	taken := make(map[time.Weekday]bool, len(profile))
	for _, p := range profile {
		if p.Start == slot.Start {
			taken[p.Day] = true
		}
	}
	var out []time.Weekday
	for i := range 7 {
		d := time.Weekday((i + 1) % 7)
		if !taken[d] {
			out = append(out, d)
		}
	}
	return out
}

// CanRemove reports whether the profile keeps a slot after one is removed.
func CanRemove(profile []SlotDef) bool {
	distinct := make(map[string]bool, len(profile))
	for _, p := range profile {
		distinct[SlotKey(p)] = true
	}
	return len(distinct) >= 2
}

// FindSlot returns the profile slot with the same key as the canonical slot.
func FindSlot(profile []SlotDef, slot string) (SlotDef, bool) {
	key := SlotKeyOf(slot)
	for _, p := range profile {
		if SlotKey(p) == key {
			return p, true
		}
	}
	return SlotDef{}, false
}

// ChangeApplied reports whether the profile already shows slot removed or, with moveTo,
// moved: its key is gone and, for a move, a slot with the same start sits on moveTo.
func ChangeApplied(profile []SlotDef, slot string, moveTo *time.Weekday) bool {
	if _, ok := FindSlot(profile, slot); ok {
		return false
	}
	if moveTo == nil {
		return true
	}
	_, start, _ := strings.Cut(SlotKeyOf(slot), ":")
	_, ok := FindSlot(profile, SlotKey(SlotDef{Day: *moveTo, Start: start}))
	return ok
}

func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
