package port

import (
	"testing"
	"time"
)

func TestProfile_HasSlotFor(t *testing.T) {
	wed := time.Date(2026, time.November, 25, 0, 0, 0, 0, time.UTC)
	thu := wed.AddDate(0, 0, 1)
	p := Profile{AvailableSlots: []Slot{{DayOfWeek: time.Wednesday, StartTime: "17:30", EndTime: "19:00"}}}

	cases := []struct {
		name     string
		date     time.Time
		slotTime string
		want     bool
	}{
		{"same day and start", wed, "17:30-19:00", true},
		{"start only", wed, " 17:30 ", true},
		{"other end", wed, "17:30-18:00", true},
		{"other weekday", thu, "17:30-19:00", false},
		{"other start", wed, "06:00-07:00", false},
	}
	for _, c := range cases {
		if got := p.HasSlotFor(c.date, c.slotTime); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if !(&Profile{}).HasSlotFor(thu, "06:00-07:00") {
		t.Error("a profile without slots matches everything")
	}
}
