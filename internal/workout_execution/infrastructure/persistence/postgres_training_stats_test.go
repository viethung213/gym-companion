//go:build integration

package persistence_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/persistence"
)

func TestReadTrainingStats(t *testing.T) {
	db := getTestDB(t)
	repo := persistence.NewPostgresWorkoutSessionRepository(db)
	zone, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2001, 1, 7, 0, 0, 0, 0, zone)
	end := start.AddDate(0, 0, 7)
	window := query.TrainingStatsWindow{Start: start, End: end, RangeDays: 7}

	const prefix = "training-stats-fixture-"
	t.Cleanup(func() {
		if err := db.Where("id LIKE ?", prefix+"%").Delete(&persistence.WorkoutSessionModel{}).Error; err != nil {
			t.Errorf("clean up training sessions: %v", err)
		}
	})
	saveSession := func(name string, status aggregate.SessionStatus, startedAt, endedAt *time.Time, soloMatchID *string) string {
		t.Helper()
		id := prefix + name
		session := persistence.WorkoutSessionModel{
			ID: id, UserID: id, PlanID: "training-stats-plan", Status: status.String(),
			StartedAt: startedAt, EndedAt: endedAt, SoloMatchID: soloMatchID,
		}
		if err := db.Create(&session).Error; err != nil {
			t.Fatalf("create session %s: %v", name, err)
		}
		return id
	}
	saveSets := func(sessionID string, exerciseIDs ...string) {
		t.Helper()
		for i, exerciseID := range exerciseIDs {
			set := persistence.WorkoutSetLogModel{
				ID: fmt.Sprintf("%s-set-%d", sessionID, i), SessionID: sessionID,
				ExerciseID: exerciseID, SetNumber: i + 1, Version: 1,
			}
			if err := db.Omit("Reps").Create(&set).Error; err != nil {
				t.Fatalf("create set %s: %v", set.ID, err)
			}
		}
	}

	afterMidnight := start.AddDate(0, 0, 1).Add(time.Minute)
	lastInstant := end.Add(-time.Second)
	beforeStart := start.Add(-time.Second)
	matchID := "training-stats-arena"
	completedID := saveSession("completed", aggregate.StatusCompleted, &start, &afterMidnight, nil)
	arenaID := saveSession("arena", aggregate.StatusAborted, &afterMidnight, &afterMidnight, &matchID)
	anomalousID := saveSession("anomalous", aggregate.StatusAnomalous, &lastInstant, &lastInstant, nil)
	saveSession("open", aggregate.StatusInProgress, &lastInstant, nil, nil)
	saveSession("scheduled", aggregate.StatusScheduled, nil, nil, nil)
	beforeID := saveSession("before", aggregate.StatusCompleted, &beforeStart, &start, nil)
	afterID := saveSession("after", aggregate.StatusCompleted, &end, &end, nil)

	saveSets(completedID, "squat", "squat", "0-old-exercise", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j")
	saveSets(arenaID, "squat")
	saveSets(anomalousID, "squat")
	saveSets(beforeID, "excluded-before")
	saveSets(afterID, "excluded-after")
	if err := db.Model(&persistence.WorkoutSetLogModel{}).
		Where("id = ?", completedID+"-set-2").
		Updates(map[string]any{"exercise_id": "squat", "version": 2}).Error; err != nil {
		t.Fatal(err)
	}

	t.Run("distinct sessions per exercise and ordered days", func(t *testing.T) {
		got, err := repo.ReadTrainingStats(t.Context(), window)
		if err != nil {
			t.Fatal(err)
		}
		wantTop := []query.TrainingExerciseStats{{ExerciseID: "squat", WorkoutCount: 3}}
		for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
			wantTop = append(wantTop, query.TrainingExerciseStats{ExerciseID: id, WorkoutCount: 1})
		}
		if !slices.Equal(got.TopExercises, wantTop) {
			t.Errorf("top exercises = %+v, want %+v", got.TopExercises, wantTop)
		}
		wantDays := []query.TrainingDayStats{
			{Date: "2001-01-07", Completed: 1},
			{Date: "2001-01-08", Aborted: 1},
			{Date: "2001-01-09"}, {Date: "2001-01-10"}, {Date: "2001-01-11"}, {Date: "2001-01-12"},
			{Date: "2001-01-13", Anomalous: 1, InProgress: 1},
		}
		if !slices.Equal(got.Days, wantDays) {
			t.Errorf("days = %+v, want %+v", got.Days, wantDays)
		}
	})
	t.Run("empty period", func(t *testing.T) {
		empty := query.TrainingStatsWindow{
			Start: start.AddDate(-1, 0, 0), End: start.AddDate(-1, 0, 30), RangeDays: 30,
		}
		got, err := repo.ReadTrainingStats(t.Context(), empty)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.TopExercises) != 0 || len(got.Days) != 30 {
			t.Fatalf("empty statistics = %+v, want no exercises and 30 days", got)
		}
		for i, day := range got.Days {
			want := query.TrainingDayStats{Date: empty.Start.AddDate(0, 0, i).Format(time.DateOnly)}
			if day != want {
				t.Errorf("day %d = %+v, want %+v", i, day, want)
			}
		}
	})
}
