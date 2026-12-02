package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/entity"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/service"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/vo"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

// ErrProfileNotReadyForMenu means the profile is not complete yet: no menu is
// built from guessed values.
var ErrProfileNotReadyForMenu = errors.New("profile not ready for a menu")

type allergyReader interface {
	FindAllergiesByUserID(ctx context.Context, userID string) ([]*entity.UserAllergy, error)
}

type dailyPlanGenerator interface {
	Handle(ctx context.Context, cmd GenerateDailyPlanCommand) (*aggregate.NutritionPlan, error)
}

// EnsureTodayPlanHandler builds today's menu from the athlete's own profile,
// or returns the menu already built for today.
type EnsureTodayPlanHandler struct {
	profiles  repository.ProfileClient
	allergies allergyReader
	generate  dailyPlanGenerator
}

// NewEnsureTodayPlanHandler wires the handler; allergies may be nil.
func NewEnsureTodayPlanHandler(
	profiles repository.ProfileClient, allergies allergyReader, generate dailyPlanGenerator,
) *EnsureTodayPlanHandler {
	return &EnsureTodayPlanHandler{profiles: profiles, allergies: allergies, generate: generate}
}

// Handle returns ErrProfileNotReadyForMenu when the profile is absent or incomplete.
func (h *EnsureTodayPlanHandler) Handle(ctx context.Context, userID string) (*aggregate.NutritionPlan, error) {
	if h.profiles == nil {
		return nil, errors.New("profile client not configured")
	}
	profile, err := h.profiles.GetBiologicalMetrics(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("read profile: %w", err)
	}
	if profile == nil || len(profile.MissingFields) > 0 {
		return nil, ErrProfileNotReadyForMenu
	}

	// Request header locale takes precedence; background workers fall back to profile.PreferredLocale.
	ctx = i18n.WithLocale(ctx, i18n.ResolveForUser(ctx, profile.PreferredLocale))

	restrictions, err := h.restrictions(ctx, userID)
	if err != nil {
		return nil, err
	}

	return h.generate.Handle(ctx, GenerateDailyPlanCommand{
		UserID:   userID,
		PlanDate: time.Now(),
		BiologicalMetrics: service.BiologicalMetrics{
			WeightKg:      profile.WeightKg,
			HeightCm:      profile.HeightCm,
			Age:           profile.Age,
			Gender:        profile.Gender,
			ActivityLevel: ActivityLevelForSlots(profile.WorkoutSlots),
		},
		NutritionGoal:    NutritionGoalForProfile(profile.Goals),
		UserRestrictions: restrictions,
	})
}

// restrictions reads the athlete's allergies. A failed read fails the menu: one
// built without the allergy filter is worse than none, and the caller retries.
func (h *EnsureTodayPlanHandler) restrictions(ctx context.Context, userID string) ([]string, error) {
	if h.allergies == nil {
		return nil, nil
	}
	allergies, err := h.allergies.FindAllergiesByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("read allergies: %w", err)
	}
	out := make([]string, 0, len(allergies))
	for _, a := range allergies {
		if a != nil {
			out = append(out, a.AllergenName())
		}
	}
	return out, nil
}

// ActivityLevelForSlots derives the activity level from the weekly training
// slots the athlete chose: the only activity the app knows of.
func ActivityLevelForSlots(slots int) string {
	switch {
	case slots >= 5:
		return "VERY_ACTIVE"
	case slots >= 3:
		return "MODERATELY_ACTIVE"
	case slots >= 1:
		return "LIGHTLY_ACTIVE"
	default:
		return "SEDENTARY"
	}
}

// NutritionGoalForProfile maps the athlete's primary (first) training goal to a calorie goal.
func NutritionGoalForProfile(goals []string) vo.NutritionGoal {
	if len(goals) == 0 {
		return vo.GoalMaintenance
	}
	switch goals[0] {
	case "FAT_LOSS":
		return vo.GoalWeightLoss
	case "BUILD_MUSCLE", "STRENGTH":
		return vo.GoalMuscleGain
	default:
		return vo.GoalMaintenance
	}
}
