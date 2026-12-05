package query

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

type progressReader struct {
	records TrainingProgressRecords
	err     error
	windows []TrainingProgressWindow
}

func (r *progressReader) ReadTrainingProgress(_ context.Context, window TrainingProgressWindow) (TrainingProgressRecords, error) {
	r.windows = append(r.windows, window)
	return r.records, r.err
}

type progressCatalog struct {
	exercises vo.CatalogExercises
	err       error
	calls     [][]string
}

func (c *progressCatalog) LookupExercises(_ context.Context, ids []string) (vo.CatalogExercises, error) {
	c.calls = append(c.calls, ids)
	if c.err != nil {
		return nil, c.err
	}
	found := make(vo.CatalogExercises)
	for _, id := range ids {
		if exercise, ok := c.exercises[id]; ok {
			found[id] = exercise
		}
	}
	return found, nil
}

type progressZones struct {
	zone *time.Location
	err  error
}

func (z progressZones) UserTimeZone(context.Context, string) (*time.Location, error) {
	return z.zone, z.err
}

func vietnam(t *testing.T) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	return zone
}

func newProgressHandler(t *testing.T, reader *progressReader, catalog *progressCatalog, now time.Time) *GetTrainingProgressQueryHandler {
	t.Helper()
	h := NewGetTrainingProgressQueryHandler(reader, catalog, progressZones{zone: vietnam(t)})
	h.now = func() time.Time { return now }
	return h
}

func TestTrainingProgressWindow(t *testing.T) {
	zone := vietnam(t)
	tests := []struct {
		name      string
		now       time.Time
		weeks     int
		wantStart time.Time
		wantEnd   time.Time
	}{
		{
			// Sunday 23:59 in Vietnam still belongs to the week that began on Monday 30 November.
			name: "last minute of Sunday", now: time.Date(2026, 12, 6, 16, 59, 0, 0, time.UTC), weeks: 1,
			wantStart: time.Date(2026, 11, 30, 0, 0, 0, 0, zone), wantEnd: time.Date(2026, 12, 7, 0, 0, 0, 0, zone),
		},
		{
			// Monday 00:01 in Vietnam is Sunday 17:01 in UTC, yet starts a new week.
			name: "first minute of Monday", now: time.Date(2026, 12, 6, 17, 1, 0, 0, time.UTC), weeks: 1,
			wantStart: time.Date(2026, 12, 7, 0, 0, 0, 0, zone), wantEnd: time.Date(2026, 12, 14, 0, 0, 0, 0, zone),
		},
		{
			name: "twelve weeks include the current one", now: time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC), weeks: 12,
			wantStart: time.Date(2026, 9, 14, 0, 0, 0, 0, zone), wantEnd: time.Date(2026, 12, 7, 0, 0, 0, 0, zone),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := trainingProgressWindow(tt.now, "u1", tt.weeks, zone)
			if !got.Start.Equal(tt.wantStart) || !got.End.Equal(tt.wantEnd) || got.UserID != "u1" {
				t.Errorf("window = %v .. %v for %q, want %v .. %v", got.Start, got.End, got.UserID, tt.wantStart, tt.wantEnd)
			}
		})
	}
}

func TestGetTrainingProgress_Validation(t *testing.T) {
	now := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		userID string
		weeks  int
	}{
		{"no user", "", 12},
		{"no weeks", "u1", 0},
		{"too many weeks", "u1", MaxTrainingProgressWeeks + 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &progressReader{}
			_, err := newProgressHandler(t, reader, &progressCatalog{}, now).Handle(t.Context(), tt.userID, tt.weeks)
			if !errors.Is(err, apperror.ErrInvalidInput) {
				t.Fatalf("got %v, want invalid input", err)
			}
			if len(reader.windows) != 0 {
				t.Fatal("read storage for an invalid request")
			}
		})
	}
}

func TestGetTrainingProgress(t *testing.T) {
	// Saturday 5 December 2026 in Vietnam: the current week began on 30 November.
	now := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	records := TrainingProgressRecords{
		Weeks: []TrainingWeekRecord{
			{WeekStart: "2026-11-23", Sessions: 2, Minutes: 95},
			{WeekStart: "2026-11-30", Sessions: 1, Minutes: 50},
		},
		SetGroups: []TrainingSetGroup{
			{WeekStart: "2026-11-23", ExerciseID: "bench", Weight: 60, Reps: 10, Sets: 3},
			{WeekStart: "2026-11-23", ExerciseID: "bench", Weight: 70, Reps: 5, Sets: 1},
			{WeekStart: "2026-11-23", ExerciseID: "plank", Weight: 10, Reps: 60, Sets: 2},
			{WeekStart: "2026-11-23", ExerciseID: "removed", Weight: 0, Reps: 12, Sets: 2},
			{WeekStart: "2026-11-30", ExerciseID: "bench", Weight: 65, Reps: 10, Sets: 3},
			{WeekStart: "2026-11-30", ExerciseID: "fly", Weight: 15, Reps: 12, Sets: 3},
		},
		ExerciseSessions: []TrainingExerciseSessions{
			{ExerciseID: "fly", Sessions: 1},
			{ExerciseID: "plank", Sessions: 2},
			{ExerciseID: "bench", Sessions: 3},
			{ExerciseID: "removed", Sessions: 1},
		},
		LifetimeSessions: 108,
		LifetimeVolumeKg: 438_120.5,
	}
	catalog := &progressCatalog{exercises: vo.CatalogExercises{
		"bench": {PrimaryMuscle: "CHEST"},
		"fly":   {PrimaryMuscle: "CHEST"},
		"plank": {PrimaryMuscle: "ABDOMINALS", Timed: true},
	}}
	reader := &progressReader{records: records}

	got, err := newProgressHandler(t, reader, catalog, now).Handle(t.Context(), "u1", 3)
	if err != nil {
		t.Fatal(err)
	}

	if len(reader.windows) != 1 || reader.windows[0].UserID != "u1" {
		t.Fatalf("windows = %v, want one read for the caller", reader.windows)
	}
	if len(catalog.calls) != 1 || len(catalog.calls[0]) != 4 {
		t.Fatalf("catalog calls = %v, want one lookup of the four trained exercises", catalog.calls)
	}
	wantWeeks := "[" +
		"{2026-11-16 0 0 0 []} " +
		"{2026-11-23 2 8 95 [{CHEST 4} {ABDOMINALS 2} {UNSPECIFIED 2}]} " +
		"{2026-11-30 1 6 50 [{CHEST 6}]}]"
	if fmt.Sprint(got.Weeks) != wantWeeks {
		t.Errorf("weeks = %v\nwant %v", got.Weeks, wantWeeks)
	}
	// Bench leads with the most sessions, and 70 kg x 5 beats 60 kg x 10 in its
	// first week. The timed plank and the unweighted removed exercise have no one-rep max.
	wantStrength := "[{bench [{2026-11-23 81.666664} {2026-11-30 86.66667}]} {fly [{2026-11-30 21}]}]"
	if fmt.Sprint(got.Strength) != wantStrength {
		t.Errorf("strength = %v\nwant %v", got.Strength, wantStrength)
	}
	if got.LifetimeSessions != 108 || got.LifetimeVolumeKg != 438_120.5 || got.ExerciseDetailsUnavailable {
		t.Errorf("lifetime = %d, %v, unavailable = %v", got.LifetimeSessions, got.LifetimeVolumeKg, got.ExerciseDetailsUnavailable)
	}
}

func TestGetTrainingProgress_StrengthKeepsFiveExercises(t *testing.T) {
	var records TrainingProgressRecords
	for i := range 7 {
		id := fmt.Sprintf("ex-%d", i)
		records.SetGroups = append(records.SetGroups, TrainingSetGroup{WeekStart: "2026-11-30", ExerciseID: id, Weight: 10, Reps: 1, Sets: 1})
		records.ExerciseSessions = append(records.ExerciseSessions, TrainingExerciseSessions{ExerciseID: id, Sessions: int64(i % 3)})
	}
	got, err := newProgressHandler(t, &progressReader{records: records}, &progressCatalog{}, time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)).
		Handle(t.Context(), "u1", 1)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, exercise := range got.Strength {
		ids = append(ids, exercise.ExerciseID)
	}
	// Most sessions first, ties by exercise id.
	if fmt.Sprint(ids) != "[ex-2 ex-5 ex-1 ex-4 ex-0]" {
		t.Errorf("strength exercises = %v", ids)
	}
}

func TestGetTrainingProgress_CatalogUnavailable(t *testing.T) {
	reader := &progressReader{records: TrainingProgressRecords{
		Weeks:            []TrainingWeekRecord{{WeekStart: "2026-11-30", Sessions: 1, Minutes: 40}},
		SetGroups:        []TrainingSetGroup{{WeekStart: "2026-11-30", ExerciseID: "plank", Weight: 10, Reps: 60, Sets: 2}},
		ExerciseSessions: []TrainingExerciseSessions{{ExerciseID: "plank", Sessions: 1}},
	}}
	got, err := newProgressHandler(t, reader, &progressCatalog{err: errors.New("catalog down")}, time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)).
		Handle(t.Context(), "u1", 1)
	if err != nil {
		t.Fatalf("got %v, want the counts without the catalog", err)
	}
	if !got.ExerciseDetailsUnavailable || fmt.Sprint(got.Weeks) != "[{2026-11-30 1 2 40 [{UNSPECIFIED 2}]}]" {
		t.Errorf("weeks = %v, unavailable = %v", got.Weeks, got.ExerciseDetailsUnavailable)
	}
	// Without the unit a 60-second hold would read as a 30 kg one-rep max.
	if len(got.Strength) != 0 {
		t.Errorf("strength = %v, want none without the catalog", got.Strength)
	}
}

func TestGetTrainingProgress_StorageFailure(t *testing.T) {
	storageErr := errors.New("database unavailable")
	_, err := newProgressHandler(t, &progressReader{err: storageErr}, &progressCatalog{}, time.Now()).Handle(t.Context(), "u1", 12)
	if !errors.Is(err, storageErr) {
		t.Fatalf("got %v, want the storage error", err)
	}
}

func TestGetTrainingProgress_NoTrainingSkipsCatalog(t *testing.T) {
	catalog := &progressCatalog{}
	got, err := newProgressHandler(t, &progressReader{}, catalog, time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)).Handle(t.Context(), "u1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.calls) != 0 || len(got.Weeks) != 2 || got.Weeks[1].WeekStart != "2026-11-30" {
		t.Errorf("weeks = %v after %d catalog calls", got.Weeks, len(catalog.calls))
	}
}

func TestGetTrainingProgressQuery_WeeksFollowTheUserTimeZone(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	reader := &progressReader{}
	h := NewGetTrainingProgressQueryHandler(reader, &progressCatalog{}, progressZones{zone: newYork})
	// Monday 03:00 UTC is still Sunday evening in New York.
	h.now = func() time.Time { return time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC) }

	got, err := h.Handle(t.Context(), "u1", 1)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := time.Date(2026, 11, 30, 0, 0, 0, 0, newYork)
	if len(reader.windows) != 1 || !reader.windows[0].Start.Equal(wantStart) || reader.windows[0].Start.Location() != newYork {
		t.Fatalf("windows = %v, want one starting %v in New York", reader.windows, wantStart)
	}
	if len(got.Weeks) != 1 || got.Weeks[0].WeekStart != "2026-11-30" {
		t.Fatalf("weeks = %+v, want the New York week of 2026-11-30", got.Weeks)
	}
}

func TestGetTrainingProgressQuery_ProfileUnavailable(t *testing.T) {
	reader := &progressReader{}
	h := NewGetTrainingProgressQueryHandler(reader, &progressCatalog{}, progressZones{err: errors.New("profile down")})

	_, err := h.Handle(t.Context(), "u1", 1)
	if !errors.Is(err, apperror.ErrUserProfileUnavailable) {
		t.Fatalf("err = %v, want ErrUserProfileUnavailable", err)
	}
	if len(reader.windows) != 0 {
		t.Fatalf("read %v, want no read without the user's time zone", reader.windows)
	}
}
