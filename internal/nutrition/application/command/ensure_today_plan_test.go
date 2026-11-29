package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/viethung213/gym-companion/internal/nutrition/application/command"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/entity"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/vo"
)

type stubProfiles struct {
	metrics *repository.UserBiologicalMetrics
	err     error
}

func (s stubProfiles) GetBiologicalMetrics(context.Context, string) (*repository.UserBiologicalMetrics, error) {
	return s.metrics, s.err
}

type captureGenerator struct {
	got   *command.GenerateDailyPlanCommand
	calls int
}

func (c *captureGenerator) Handle(_ context.Context, cmd command.GenerateDailyPlanCommand) (*aggregate.NutritionPlan, error) {
	c.calls++
	c.got = &cmd
	return nil, nil
}

type noAllergies struct{}

func (noAllergies) FindAllergiesByUserID(context.Context, string) ([]*entity.UserAllergy, error) {
	return nil, nil
}

func readyMetrics() *repository.UserBiologicalMetrics {
	return &repository.UserBiologicalMetrics{
		WeightKg: 60, HeightCm: 165, Age: 31, Gender: "FEMALE", Goals: []string{"FAT_LOSS"}, WorkoutSlots: 4,
	}
}

func TestEnsureTodayPlan_NotReadySkips(t *testing.T) {
	for name, profiles := range map[string]stubProfiles{
		"missing fields": {metrics: &repository.UserBiologicalMetrics{WeightKg: 60, MissingForMenu: []string{"height"}}},
		"no profile":     {},
	} {
		gen := &captureGenerator{}
		h := command.NewEnsureTodayPlanHandler(profiles, noAllergies{}, gen)
		_, err := h.Handle(context.Background(), "u-1")
		if !errors.Is(err, command.ErrProfileNotReadyForMenu) {
			t.Errorf("%s: err = %v, want ErrProfileNotReadyForMenu", name, err)
		}
		if gen.calls != 0 {
			t.Errorf("%s: a menu was generated from an incomplete profile", name)
		}
	}
}

func TestEnsureTodayPlan_ProfileReadErrorIsReturned(t *testing.T) {
	boom := errors.New("profile down")
	h := command.NewEnsureTodayPlanHandler(stubProfiles{err: boom}, noAllergies{}, &captureGenerator{})
	if _, err := h.Handle(context.Background(), "u-1"); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the read error", err)
	}
}

func TestEnsureTodayPlan_UsesRealAgeGoalAndSlotActivity(t *testing.T) {
	gen := &captureGenerator{}
	h := command.NewEnsureTodayPlanHandler(stubProfiles{metrics: readyMetrics()}, noAllergies{}, gen)
	if _, err := h.Handle(context.Background(), "u-1"); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	m := gen.got.BiologicalMetrics
	if m.Age != 31 || m.WeightKg != 60 || m.HeightCm != 165 || m.Gender != "FEMALE" {
		t.Errorf("metrics = %+v, want the profile's own values", m)
	}
	if m.ActivityLevel != "MODERATELY_ACTIVE" {
		t.Errorf("activity = %s, want MODERATELY_ACTIVE for 4 weekly slots", m.ActivityLevel)
	}
	if gen.got.NutritionGoal != vo.GoalWeightLoss {
		t.Errorf("goal = %s, want WEIGHT_LOSS for FAT_LOSS", gen.got.NutritionGoal)
	}
}

func TestActivityLevelForSlots(t *testing.T) {
	for slots, want := range map[int]string{
		0: "SEDENTARY", 1: "LIGHTLY_ACTIVE", 2: "LIGHTLY_ACTIVE", 3: "MODERATELY_ACTIVE",
		4: "MODERATELY_ACTIVE", 5: "VERY_ACTIVE", 10: "VERY_ACTIVE",
	} {
		if got := command.ActivityLevelForSlots(slots); got != want {
			t.Errorf("ActivityLevelForSlots(%d) = %s, want %s", slots, got, want)
		}
	}
}

func TestNutritionGoalForProfile(t *testing.T) {
	for goals, want := range map[string]vo.NutritionGoal{
		"FAT_LOSS": vo.GoalWeightLoss, "BUILD_MUSCLE": vo.GoalMuscleGain, "STRENGTH": vo.GoalMuscleGain,
		"ENDURANCE": vo.GoalMaintenance, "": vo.GoalMaintenance,
	} {
		if got := command.NutritionGoalForProfile([]string{goals}); got != want {
			t.Errorf("NutritionGoalForProfile(%q) = %s, want %s", goals, got, want)
		}
	}
}

type failingAllergies struct{}

func (failingAllergies) FindAllergiesByUserID(context.Context, string) ([]*entity.UserAllergy, error) {
	return nil, errors.New("allergy store down")
}

func TestEnsureTodayPlan_AllergyReadFailureBuildsNothing(t *testing.T) {
	gen := &captureGenerator{}
	h := command.NewEnsureTodayPlanHandler(stubProfiles{metrics: readyMetrics()}, failingAllergies{}, gen)
	if _, err := h.Handle(context.Background(), "u-1"); err == nil {
		t.Fatal("want an error when allergies cannot be read")
	}
	if gen.calls != 0 {
		t.Fatal("a menu was built without the allergy filter")
	}
}
