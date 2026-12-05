package query

import (
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
)

func TestTrainingStatsWindow(t *testing.T) {
	zone, err := time.LoadLocation(trainingStatsTimeZone)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		now       time.Time
		rangeDays int
		wantStart time.Time
		wantEnd   time.Time
	}{
		{
			name: "7 days before midnight",
			now:  time.Date(2026, 12, 3, 16, 59, 59, 0, time.UTC), rangeDays: 7,
			wantStart: time.Date(2026, 11, 26, 17, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 12, 3, 17, 0, 0, 0, time.UTC),
		},
		{
			name: "7 days at midnight",
			now:  time.Date(2026, 12, 3, 17, 0, 0, 0, time.UTC), rangeDays: 7,
			wantStart: time.Date(2026, 11, 27, 17, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 12, 4, 17, 0, 0, 0, time.UTC),
		},
		{
			name: "30 days include today",
			now:  time.Date(2026, 12, 3, 17, 0, 0, 0, time.UTC), rangeDays: 30,
			wantStart: time.Date(2026, 11, 4, 17, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 12, 4, 17, 0, 0, 0, time.UTC),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trainingStatsWindow(tt.now, tt.rangeDays, zone)
			if err != nil {
				t.Fatal(err)
			}
			if !got.Start.Equal(tt.wantStart) || !got.End.Equal(tt.wantEnd) {
				t.Fatalf("window = [%v, %v), want [%v, %v)", got.Start, got.End, tt.wantStart, tt.wantEnd)
			}
			if got.Start.Location() != zone || got.RangeDays != tt.rangeDays {
				t.Fatalf("window must carry Vietnam dates and the requested range: %+v", got)
			}
		})
	}

	for _, days := range []int{-7, 0, 1, 6, 8, 29, 31} {
		if _, err := trainingStatsWindow(time.Now(), days, zone); !errors.Is(err, apperror.ErrInvalidInput) {
			t.Errorf("range %d: error = %v, want %v", days, err, apperror.ErrInvalidInput)
		}
	}
}
