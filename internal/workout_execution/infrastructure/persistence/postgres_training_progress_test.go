//go:build integration

package persistence_test

import (
	"cmp"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/persistence"
)

func TestReadTrainingProgress(t *testing.T) {
	db := getTestDB(t)
	repo := persistence.NewPostgresWorkoutSessionRepository(db)
	zone, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	// Monday 1 January 2001 to Monday 15 January 2001, in Vietnam.
	start := time.Date(2001, 1, 1, 0, 0, 0, 0, zone)
	window := query.TrainingProgressWindow{UserID: "training-progress-user", Start: start, End: start.AddDate(0, 0, 14)}

	const prefix = "training-progress-fixture-"
	t.Cleanup(func() {
		if err := db.Where("id LIKE ?", prefix+"%").Delete(&persistence.WorkoutSessionModel{}).Error; err != nil {
			t.Errorf("clean up training sessions: %v", err)
		}
	})
	saveSession := func(name, userID string, status aggregate.SessionStatus, startedAt *time.Time, minutes time.Duration, volume float32) string {
		t.Helper()
		id := prefix + name
		session := persistence.WorkoutSessionModel{
			ID: id, UserID: userID, PlanID: "training-progress-plan", Status: status.String(),
			StartedAt: startedAt, TotalVolume: volume,
		}
		if startedAt != nil {
			endedAt := startedAt.Add(minutes)
			session.EndedAt = &endedAt
		}
		if err := db.Create(&session).Error; err != nil {
			t.Fatalf("create session %s: %v", name, err)
		}
		return id
	}
	type set struct {
		exercise string
		weight   float32
		reps     int
	}
	saveSets := func(sessionID string, sets ...set) {
		t.Helper()
		for i, s := range sets {
			model := persistence.WorkoutSetLogModel{
				ID: fmt.Sprintf("%s-set-%d", sessionID, i), SessionID: sessionID, SetNumber: i + 1,
				ExerciseID: s.exercise, Weight: s.weight, ActualReps: s.reps, Version: 1,
			}
			if err := db.Omit("Reps").Create(&model).Error; err != nil {
				t.Fatalf("create set %s: %v", model.ID, err)
			}
		}
	}
	at := func(t time.Time) *time.Time { return &t }

	// Sunday 23:59 and Monday 00:01 in Vietnam fall in different weeks, though
	// both are on Sunday in UTC.
	sundayLate := saveSession("sunday-late", window.UserID, aggregate.StatusCompleted,
		at(time.Date(2001, 1, 7, 23, 59, 0, 0, zone)), 45*time.Minute, 1640)
	mondayEarly := saveSession("monday-early", window.UserID, aggregate.StatusCompleted,
		at(time.Date(2001, 1, 8, 0, 1, 0, 0, zone)), 30*time.Minute+30*time.Second, 525)
	aborted := saveSession("aborted", window.UserID, aggregate.StatusAborted,
		at(time.Date(2001, 1, 9, 7, 0, 0, 0, zone)), time.Minute, 0)
	saveSession("scheduled", window.UserID, aggregate.StatusScheduled, nil, 0, 0)
	stranger := saveSession("stranger", "someone-else", aggregate.StatusCompleted,
		at(time.Date(2001, 1, 9, 7, 0, 0, 0, zone)), time.Hour, 5000)
	before := saveSession("before", window.UserID, aggregate.StatusCompleted,
		at(start.Add(-time.Minute)), time.Hour, 100)
	// More completed sessions than one history page holds, all before the window.
	for i := range 99 {
		saveSession(fmt.Sprintf("old-%02d", i), window.UserID, aggregate.StatusCompleted,
			at(time.Date(2000, 1, 1+i, 7, 0, 0, 0, zone)), time.Hour, 10)
	}

	saveSets(sundayLate, set{"squat", 100, 5}, set{"squat", 100, 5}, set{"squat", 80, 8}, set{"plank", 10, 60})
	saveSets(mondayEarly, set{"squat", 105, 5})
	saveSets(aborted, set{"excluded-aborted", 50, 5})
	saveSets(stranger, set{"excluded-stranger", 50, 5})
	saveSets(before, set{"excluded-before", 50, 5})

	got, err := repo.ReadTrainingProgress(t.Context(), window)
	if err != nil {
		t.Fatal(err)
	}

	slices.SortFunc(got.Weeks, func(a, b query.TrainingWeekRecord) int { return cmp.Compare(a.WeekStart, b.WeekStart) })
	wantWeeks := []query.TrainingWeekRecord{
		{WeekStart: "2001-01-01", Sessions: 1, Minutes: 45},
		{WeekStart: "2001-01-08", Sessions: 1, Minutes: 30},
	}
	if !slices.Equal(got.Weeks, wantWeeks) {
		t.Errorf("weeks = %+v, want %+v", got.Weeks, wantWeeks)
	}

	slices.SortFunc(got.SetGroups, func(a, b query.TrainingSetGroup) int {
		return cmp.Or(cmp.Compare(a.WeekStart, b.WeekStart), cmp.Compare(a.ExerciseID, b.ExerciseID), cmp.Compare(a.Weight, b.Weight))
	})
	wantGroups := []query.TrainingSetGroup{
		{WeekStart: "2001-01-01", ExerciseID: "plank", Weight: 10, Reps: 60, Sets: 1},
		{WeekStart: "2001-01-01", ExerciseID: "squat", Weight: 80, Reps: 8, Sets: 1},
		{WeekStart: "2001-01-01", ExerciseID: "squat", Weight: 100, Reps: 5, Sets: 2},
		{WeekStart: "2001-01-08", ExerciseID: "squat", Weight: 105, Reps: 5, Sets: 1},
	}
	if !slices.Equal(got.SetGroups, wantGroups) {
		t.Errorf("set groups = %+v, want %+v", got.SetGroups, wantGroups)
	}

	slices.SortFunc(got.ExerciseSessions, func(a, b query.TrainingExerciseSessions) int { return cmp.Compare(a.ExerciseID, b.ExerciseID) })
	wantExercises := []query.TrainingExerciseSessions{{ExerciseID: "plank", Sessions: 1}, {ExerciseID: "squat", Sessions: 2}}
	if !slices.Equal(got.ExerciseSessions, wantExercises) {
		t.Errorf("exercise sessions = %+v, want %+v", got.ExerciseSessions, wantExercises)
	}

	// Lifetime totals cover every completed session of the user, past one history page.
	if got.LifetimeSessions != 102 || got.LifetimeVolumeKg != 3255 {
		t.Errorf("lifetime = %d sessions, %v kg; want 102 sessions, 3255 kg", got.LifetimeSessions, got.LifetimeVolumeKg)
	}

	t.Run("user without sessions", func(t *testing.T) {
		empty, err := repo.ReadTrainingProgress(t.Context(), query.TrainingProgressWindow{
			UserID: "training-progress-nobody", Start: window.Start, End: window.End,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(empty.Weeks)+len(empty.SetGroups)+len(empty.ExerciseSessions) != 0 || empty.LifetimeSessions != 0 || empty.LifetimeVolumeKg != 0 {
			t.Errorf("records = %+v, want none", empty)
		}
	})
}
