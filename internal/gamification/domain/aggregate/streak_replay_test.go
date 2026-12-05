package aggregate_test

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
)

func TestReplayResolvedDaysPreservesHistoryAcrossRealBreak(t *testing.T) {
	now := time.Now().UTC()
	streak := aggregate.ReconstituteUserStreak("user", 1, 7, "2026-12-08", now)
	days := []aggregate.StreakDay{
		{Date: "2026-12-04", Activity: "NUTRITION"},
		{Date: "2026-12-05", Activity: aggregate.ProtectedStreakDay},
		{Date: "2026-12-06", Activity: "WORKOUT"},
		{Date: "2026-12-08", Activity: "WORKOUT"},
	}
	counts, err := streak.ReplayResolvedDays(days, 6, now)
	if err != nil {
		t.Fatal(err)
	}
	if counts[0].After != 7 || counts[1].After != 7 || counts[2].After != 8 || counts[3].Before != 0 {
		t.Fatalf("counts got %+v, want 7, 7, 8, then 1 after missing December 7", counts)
	}
	if streak.CurrentStreak() != 1 || streak.LongestStreak() != 8 {
		t.Fatalf("got current %d and longest %d, want 1 and 8", streak.CurrentStreak(), streak.LongestStreak())
	}
}
