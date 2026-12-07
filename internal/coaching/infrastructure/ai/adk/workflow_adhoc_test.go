package adk

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/taxonomy"
)

type stubProfileReader struct {
	profile port.Profile
}

func (s *stubProfileReader) GetProfile(_ context.Context, _ string) (port.Profile, error) {
	return s.profile, nil
}

type stubSessionReader struct{}

func (s *stubSessionReader) GetRecentSessions(_ context.Context, _ string, _ time.Time) ([]port.WorkoutSession, error) {
	return nil, nil
}

func (s *stubSessionReader) GetPersonalRecords(_ context.Context, _ string) ([]port.PersonalRecordSummary, error) {
	return nil, nil
}

type countingCatalogReader struct {
	exercises   []port.Exercise
	searchCalls int
}

func (c *countingCatalogReader) SearchByFilter(_ context.Context, _ *port.ExerciseFilter) ([]port.Exercise, error) {
	c.searchCalls++
	return c.exercises, nil
}

func (c *countingCatalogReader) GetByID(_ context.Context, exerciseID string) (port.Exercise, error) {
	for _, ex := range c.exercises {
		if ex.ExerciseID == exerciseID {
			return ex, nil
		}
	}
	return port.Exercise{}, nil
}

func TestAdHocIntent_ReusesCatalogFromFetchContextWithoutSecondRPC(t *testing.T) {
	catalog := &countingCatalogReader{
		exercises: []port.Exercise{
			{
				ExerciseID:    "ex-bb-bench",
				Name:          "Barbell Bench Press",
				PrimaryMuscle: taxonomy.MuscleGroupChest,
				Equipment:     taxonomy.EquipmentBarbell,
				Category:      taxonomy.CategoryStrength,
				Level:         taxonomy.LevelIntermediate,
				Mechanic:      taxonomy.MechanicCompound,
			},
			{
				ExerciseID:    "ex-db-bench",
				Name:          "Dumbbell Bench Press",
				PrimaryMuscle: taxonomy.MuscleGroupChest,
				Equipment:     taxonomy.EquipmentDumbbell,
				Category:      taxonomy.CategoryStrength,
				Level:         taxonomy.LevelBeginner,
				Mechanic:      taxonomy.MechanicCompound,
			},
		},
	}

	cca := &CoachingContextAgent{
		profileReader: &stubProfileReader{
			profile: port.Profile{
				UserID:             "user-1",
				ExperienceLevel:    string(taxonomy.LevelIntermediate),
				PrimaryGoal:        "HYPERTROPHY",
				AvailableEquipment: []taxonomy.Equipment{taxonomy.EquipmentBarbell, taxonomy.EquipmentDumbbell},
			},
		},
		sessionReader: &stubSessionReader{},
		catalog:       catalog,
	}

	in, prefetched, err := cca.fetchAthleteContext(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("fetchAthleteContext: %v", err)
	}
	intent := &adHocIntent{
		MuscleGroups: []taxonomy.MuscleGroup{taxonomy.MuscleGroupChest},
		Equipment:    []taxonomy.Equipment{taxonomy.EquipmentDumbbell},
	}
	if err := cca.applyAdHocIntent(context.Background(), &in, intent, prefetched); err != nil {
		t.Fatalf("applyAdHocIntent: %v", err)
	}

	if catalog.searchCalls != 1 {
		t.Fatalf("SearchByFilter called %d times, want 1 (reused from fetchAthleteContext)", catalog.searchCalls)
	}

	chest := in.AvailableExercises[string(taxonomy.MuscleGroupChest)]
	if len(chest) != 1 || chest[0][0] != "ex-db-bench" {
		t.Fatalf("expected only dumbbell exercise after intent filter, got %v", chest)
	}
}

func TestApplyAdHocIntent_FallsBackToCatalogWhenPrefetchMissing(t *testing.T) {
	catalog := &countingCatalogReader{
		exercises: []port.Exercise{
			{
				ExerciseID:    "ex-bw-pushup",
				Name:          "Push Up",
				PrimaryMuscle: taxonomy.MuscleGroupChest,
				Equipment:     taxonomy.EquipmentBodyOnly,
				Category:      taxonomy.CategoryStrength,
				Level:         taxonomy.LevelBeginner,
				Mechanic:      taxonomy.MechanicCompound,
			},
		},
	}

	cca := &CoachingContextAgent{catalog: catalog}
	in := &CoachInput{
		Profile: UserProfile{
			ExperienceLevel: string(taxonomy.LevelBeginner),
		},
	}
	intent := &adHocIntent{
		MuscleGroups: []taxonomy.MuscleGroup{taxonomy.MuscleGroupChest},
	}

	if err := cca.applyAdHocIntent(context.Background(), in, intent, nil); err != nil {
		t.Fatalf("applyAdHocIntent: %v", err)
	}
	if catalog.searchCalls != 1 {
		t.Fatalf("SearchByFilter called %d times, want 1 fallback call", catalog.searchCalls)
	}
	chest := in.AvailableExercises[string(taxonomy.MuscleGroupChest)]
	if len(chest) != 1 || chest[0][0] != "ex-bw-pushup" {
		t.Fatalf("expected fallback exercise, got %v", chest)
	}
}
