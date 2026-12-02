//go:build unit

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/vo"
	"github.com/viethung213/gym-companion/internal/nutrition/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

type stubMealTranslator struct {
	calls int
	dict  map[string]string
}

func (s *stubMealTranslator) Translate(_ context.Context, text string, _, _ i18n.Locale) (string, error) {
	s.calls++
	if v, ok := s.dict[text]; ok {
		return v, nil
	}
	return text, nil
}

func (s *stubMealTranslator) TranslateList(_ context.Context, items []string, _, _ i18n.Locale) ([]string, error) {
	s.calls++
	out := make([]string, len(items))
	for i, item := range items {
		if v, ok := s.dict[item]; ok {
			out[i] = v
		} else {
			out[i] = item
		}
	}
	return out, nil
}

func TestNutritionPlan_LazyTranslate_Bidirectional(t *testing.T) {
	db := setupTestDB(t)
	tr := &stubMealTranslator{
		dict: map[string]string{
			"Chicken oat kale bowl": "Tô yến mạch ức gà cải xoăn",
			"Boil oats in water.":   "Nấu yến mạch với nước.",
			"Chicken breast":        "Ức gà",
			"Tô cơm ức gà":          "Chicken rice bowl",
			"Luộc ức gà chín.":      "Boil chicken breast until cooked.",
			"Cơm gạo lứt":           "Brown rice",
		},
	}
	repo := persistence.NewPostgresNutritionPlanRepository(db, tr)
	alloc, _ := vo.NewCalorieAllocation(2000, 150, 200, 60)

	// 1. Saved in EN -> read in VI triggers 1 batched translate, then caches for EN <-> VI.
	enDate := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	enPlan := aggregate.NewNutritionPlan("plan-en-1", "user-i18n-1", enDate, alloc, []aggregate.DailyMeal{
		aggregate.NewDailyMeal("BREAKFAST", []aggregate.MealOption{
			aggregate.ReconstructMealOption(
				"opt-1", "Chicken oat kale bowl", 681, 75, 83, 10,
				[]aggregate.IngredientGram{aggregate.NewIngredientGram("Chicken breast", 200, false)},
				[]string{"Boil oats in water."}, false, false,
			),
		}),
	})
	if err := repo.Save(i18n.WithLocale(context.Background(), i18n.LocaleEN), enPlan); err != nil {
		t.Fatalf("save EN plan: %v", err)
	}

	gotVI, err := repo.FindByUserIDAndDate(i18n.WithLocale(context.Background(), i18n.LocaleVI), "user-i18n-1", enDate)
	if err != nil {
		t.Fatalf("find in VI: %v", err)
	}
	if got := gotVI.DailyMeals()[0].Options()[0].MealName(); got != "Tô yến mạch ức gà cải xoăn" {
		t.Errorf("EN->VI mealName = %q, want %q", got, "Tô yến mạch ức gà cải xoăn")
	}
	if got := gotVI.DailyMeals()[0].Options()[0].CookingSteps()[0]; got != "Nấu yến mạch với nước." {
		t.Errorf("EN->VI step = %q, want %q", got, "Nấu yến mạch với nước.")
	}
	if tr.calls != 1 {
		t.Errorf("expected 1 batched translate call, got %d", tr.calls)
	}

	// Switch back to EN and then VI again -> 0 additional LLM calls!
	gotENAgain, _ := repo.FindByUserIDAndDate(i18n.WithLocale(context.Background(), i18n.LocaleEN), "user-i18n-1", enDate)
	if got := gotENAgain.DailyMeals()[0].Options()[0].MealName(); got != "Chicken oat kale bowl" {
		t.Errorf("cached EN mealName = %q, want %q", got, "Chicken oat kale bowl")
	}
	_, _ = repo.FindByUserIDAndDate(i18n.WithLocale(context.Background(), i18n.LocaleVI), "user-i18n-1", enDate)
	if tr.calls != 1 {
		t.Errorf("expected cached reads with 0 extra translate calls, got %d", tr.calls)
	}

	// 2. Saved in VI -> user switches to EN -> translates VI -> EN once and caches.
	viDate := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	viPlan := aggregate.NewNutritionPlan("plan-vi-1", "user-i18n-2", viDate, alloc, []aggregate.DailyMeal{
		aggregate.NewDailyMeal("LUNCH", []aggregate.MealOption{
			aggregate.ReconstructMealOption(
				"opt-2", "Tô cơm ức gà", 600, 50, 60, 12,
				[]aggregate.IngredientGram{aggregate.NewIngredientGram("Cơm gạo lứt", 150, false)},
				[]string{"Luộc ức gà chín."}, false, false,
			),
		}),
	})
	if err := repo.Save(i18n.WithLocale(context.Background(), i18n.LocaleVI), viPlan); err != nil {
		t.Fatalf("save VI plan: %v", err)
	}

	gotEN, err := repo.FindByUserIDAndDate(i18n.WithLocale(context.Background(), i18n.LocaleEN), "user-i18n-2", viDate)
	if err != nil {
		t.Fatalf("find in EN: %v", err)
	}
	if got := gotEN.DailyMeals()[0].Options()[0].MealName(); got != "Chicken rice bowl" {
		t.Errorf("VI->EN mealName = %q, want %q", got, "Chicken rice bowl")
	}
	if tr.calls != 2 {
		t.Errorf("expected total 2 translate calls (1 for EN->VI, 1 for VI->EN), got %d", tr.calls)
	}
}

func TestMealHistory_LazyTranslate_Bidirectional(t *testing.T) {
	db := setupTestDB(t)
	tr := &stubMealTranslator{
		dict: map[string]string{
			"Phở bò tái":      "Rare beef pho",
			"Grilled chicken": "Ức gà nướng",
		},
	}
	repo := persistence.NewPostgresMealHistoryRepository(db, tr)
	now := time.Now().UTC()

	hist := aggregate.NewMealHistory("hist-i18n-1", "user-log-1")
	hist.AddMealLog(aggregate.NewMealLog("log-1", "hist-i18n-1", "user-log-1", "BREAKFAST", "Phở bò tái", "1 tô", 450, 28, 55, 10, now))
	if err := repo.Save(i18n.WithLocale(context.Background(), i18n.LocaleVI), hist); err != nil {
		t.Fatalf("save VI meal log: %v", err)
	}

	// Read in EN -> translates VI -> EN once and caches.
	gotEN, err := repo.FindByUserID(i18n.WithLocale(context.Background(), i18n.LocaleEN), "user-log-1")
	if err != nil {
		t.Fatalf("find in EN: %v", err)
	}
	if got := gotEN.MealLogs()[0].MealName(); got != "Rare beef pho" {
		t.Errorf("VI->EN meal log = %q, want %q", got, "Rare beef pho")
	}
	if tr.calls != 1 {
		t.Errorf("expected 1 translate call, got %d", tr.calls)
	}

	// Switch back to VI and EN -> 0 extra LLM calls.
	gotVI, _ := repo.FindByUserID(i18n.WithLocale(context.Background(), i18n.LocaleVI), "user-log-1")
	if got := gotVI.MealLogs()[0].MealName(); got != "Phở bò tái" {
		t.Errorf("cached VI meal log = %q, want %q", got, "Phở bò tái")
	}
	_, _ = repo.FindByUserID(i18n.WithLocale(context.Background(), i18n.LocaleEN), "user-log-1")
	if tr.calls != 1 {
		t.Errorf("expected cached reads with 0 extra translate calls, got %d", tr.calls)
	}
}
