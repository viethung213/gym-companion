package adk

import (
	"context"
	"strings"
	"testing"

	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/vo"
)

type mockFoodRepoForValidator struct {
	items map[string]*aggregate.FoodItem
}

func (m *mockFoodRepoForValidator) FindByID(_ context.Context, id string) (*aggregate.FoodItem, error) {
	return m.items[id], nil
}
func (m *mockFoodRepoForValidator) FindByName(_ context.Context, name string) (*aggregate.FoodItem, error) {
	for _, item := range m.items {
		if item.Name() == name {
			return item, nil
		}
	}
	return nil, nil
}
func (m *mockFoodRepoForValidator) FindActiveCatalog(_ context.Context) ([]vo.FoodNutrient, error) {
	return nil, nil
}
func (m *mockFoodRepoForValidator) FindNutiFoodProducts(_ context.Context) ([]vo.FoodNutrient, error) {
	return nil, nil
}
func (m *mockFoodRepoForValidator) Save(_ context.Context, _ *aggregate.FoodItem) error   { return nil }
func (m *mockFoodRepoForValidator) Update(_ context.Context, _ *aggregate.FoodItem) error { return nil }

func TestPlanValidator_Validate(t *testing.T) {
	t.Parallel()

	foodChicken := newTestFoodItem("f-chicken", "Ức gà", "PROTEIN", 165, 31, 0, 3.6, []string{"Poultry"}, "CHICKEN", "", false)
	repo := &mockFoodRepoForValidator{items: map[string]*aggregate.FoodItem{"f-chicken": foodChicken}}

	validator := newPlanValidator(repo)

	plan := &GeneratedMealPlan{
		Options: []GeneratedMealOption{
			{
				ProteinFoodID:   "f-chicken",
				ProteinFoodName: "Ức gà",
				CarbFoodID:      "f-carb-invalid", // Not in DB
				CarbFoodName:    "Khoai lang",
			},
			{
				ProteinFoodID:   "f-fish",
				ProteinFoodName: "Cá hồi",
				CarbFoodID:      "f-rice",
				CarbFoodName:    "Cơm lứt",
			},
		},
	}

	outcome, err := validator.validate(context.Background(), plan, nil, []string{"Poultry"}, false)
	if err != nil {
		t.Fatalf("unexpected error validating: %v", err)
	}

	if len(outcome.Issues) == 0 {
		t.Fatalf("expected validation issues for allergen and missing carb_food_id")
	}
}

func TestPlanValidator_AutoHealing(t *testing.T) {
	t.Parallel()

	foodChicken := newTestFoodItem("real-uuid-chicken", "Ức gà tươi", "PROTEIN", 165, 31, 0, 3.6, nil, "CHICKEN", "", false)
	foodFish := newTestFoodItem("real-uuid-fish", "Cá hồi", "PROTEIN", 200, 20, 0, 12, nil, "FISH", "", false)
	repo := &mockFoodRepoForValidator{items: map[string]*aggregate.FoodItem{
		"real-uuid-chicken": foodChicken,
		"real-uuid-fish":    foodFish,
	}}
	validator := newPlanValidator(repo)

	plan := &GeneratedMealPlan{
		Options: []GeneratedMealOption{
			{
				ProteinFoodID:   "PRO_01", // Dummy hallucinated ID
				ProteinFoodName: "Ức gà tươi",
			},
			{
				ProteinFoodID:   "real-uuid-fish",
				ProteinFoodName: "Cá hồi",
			},
		},
	}

	outcome, err := validator.validate(context.Background(), plan, nil, nil, false)
	if err != nil {
		t.Fatalf("unexpected error validating: %v", err)
	}

	if len(outcome.Issues) > 0 {
		t.Fatalf("expected 0 issues due to auto-healing, got: %v", outcome.Issues)
	}

	if plan.Options[0].ProteinFoodID != "real-uuid-chicken" {
		t.Fatalf("expected ProteinFoodID to be healed to 'real-uuid-chicken', got '%s'", plan.Options[0].ProteinFoodID)
	}
}

func TestPlanValidator_PantryAndNewFoodCatalogItems(t *testing.T) {
	t.Parallel()

	repo := &mockFoodRepoForValidator{items: make(map[string]*aggregate.FoodItem)}
	validator := newPlanValidator(repo)

	availablePantry := []FoodNutrientDTO{
		{
			ID:              "pantry-bitter-melon-uuid",
			Name:            "Trái khổ qua",
			Category:        "VEGGIE",
			CaloriesPer100g: 17,
			ProteinPer100g:  1,
			CarbsPer100g:    3.7,
			FatPer100g:      0.2,
		},
	}

	plan := &GeneratedMealPlan{
		Options: []GeneratedMealOption{
			{
				ProteinFoodID:   "new-chicken-id",
				ProteinFoodName: "Ức gà sốt bơ",
				CarbFoodID:      "",
				CarbFoodName:    "Cơm gạo lứt",
				VeggieFoodID:    "pantry-bitter-melon-uuid",
				VeggieFoodName:  "Trái khổ qua",
			},
			{
				ProteinFoodID:   "new-chicken-id",
				ProteinFoodName: "Ức gà sốt bơ",
				CarbFoodID:      "",
				CarbFoodName:    "Cơm gạo lứt",
				VeggieFoodID:    "pantry-bitter-melon-uuid",
				VeggieFoodName:  "Trái khổ qua",
			},
		},
		NewFoodCatalogItems: []NewFoodItemSpec{
			{Name: "Ức gà sốt bơ", Category: "PROTEIN", CaloriesPer100g: 180, ProteinPer100g: 28},
			{Name: "Cơm gạo lứt", Category: "CARB", CaloriesPer100g: 110, CarbsPer100g: 23},
		},
	}

	outcome, err := validator.validate(context.Background(), plan, availablePantry, nil, false)
	if err != nil {
		t.Fatalf("unexpected error validating: %v", err)
	}

	if len(outcome.Issues) > 0 {
		t.Fatalf("expected 0 validation issues for pantry and new food items, got: %v", outcome.Issues)
	}

	if plan.Options[0].VeggieFoodID != "pantry-bitter-melon-uuid" {
		t.Fatalf("expected VeggieFoodID to match pantry UUID, got '%s'", plan.Options[0].VeggieFoodID)
	}
}

func TestPlanValidator_MandatoryPantryIngredients(t *testing.T) {
	t.Parallel()

	repo := &mockFoodRepoForValidator{items: map[string]*aggregate.FoodItem{}}
	mandatory := []FoodNutrientDTO{
		{ID: "venison-1", Name: "Thịt nai"},
	}
	validator := newPlanValidator(repo, mandatory)

	t.Run("plan missing mandatory venison is flagged with issue", func(t *testing.T) {
		flawedPlan := &GeneratedMealPlan{
			Options: []GeneratedMealOption{
				{
					RecipeName:      "Pan-seared mackerel red rice",
					ProteinFoodName: "Cá thu",
					CarbFoodName:    "Gạo đỏ",
					VeggieFoodName:  "Măng tây",
				},
				{
					RecipeName:      "Grilled pork belly corn",
					ProteinFoodName: "Thịt ba chỉ",
					CarbFoodName:    "Ngô",
					VeggieFoodName:  "Súp lơ",
				},
			},
		}

		outcome, err := validator.validate(context.Background(), flawedPlan, nil, nil, false)
		if err != nil {
			t.Fatalf("unexpected validate error: %v", err)
		}
		foundVenisonIssue := false
		for _, issue := range outcome.Issues {
			if strings.Contains(issue, "Thịt nai") {
				foundVenisonIssue = true
				break
			}
		}
		if !foundVenisonIssue {
			t.Fatalf("expected issue flagging missing mandatory 'Thịt nai', got issues: %v", outcome.Issues)
		}
	})

	t.Run("plan featuring venison passes validation", func(t *testing.T) {
		validPlan := &GeneratedMealPlan{
			Options: []GeneratedMealOption{
				{
					RecipeName:      "Pan-seared venison red rice",
					ProteinFoodName: "Thịt nai",
					CarbFoodName:    "Gạo đỏ",
					VeggieFoodName:  "Măng tây",
				},
				{
					RecipeName:      "Grilled venison with corn",
					ProteinFoodName: "Thịt nai",
					CarbFoodName:    "Ngô",
					VeggieFoodName:  "Súp lơ",
				},
			},
		}

		outcome, err := validator.validate(context.Background(), validPlan, nil, nil, false)
		if err != nil {
			t.Fatalf("unexpected validate error: %v", err)
		}
		for _, issue := range outcome.Issues {
			if strings.Contains(issue, "Thịt nai") {
				t.Fatalf("did not expect missing venison issue, got: %s", issue)
			}
		}
	})

	t.Run("novel mandatory ingredient resolves without active catalog entry", func(t *testing.T) {
		available := []FoodNutrientDTO{
			{ID: "carb-1", Name: "Gạo đỏ"},
			{ID: "veg-1", Name: "Măng tây"},
		}
		novelPlan := &GeneratedMealPlan{
			Options: []GeneratedMealOption{
				{
					RecipeName:      "Thịt nai áp chảo gạo đỏ",
					ProteinFoodID:   "venison-1",
					ProteinFoodName: "Thịt nai",
					CarbFoodID:      "carb-1",
					CarbFoodName:    "Gạo đỏ",
					VeggieFoodID:    "veg-1",
					VeggieFoodName:  "Măng tây",
				},
				{
					RecipeName:      "Thịt nai xào măng tây",
					ProteinFoodID:   "venison-1",
					ProteinFoodName: "Thịt nai",
					CarbFoodID:      "carb-1",
					CarbFoodName:    "Gạo đỏ",
					VeggieFoodID:    "veg-1",
					VeggieFoodName:  "Măng tây",
				},
			},
		}

		outcome, err := validator.validate(context.Background(), novelPlan, available, nil, false)
		if err != nil {
			t.Fatalf("unexpected validate error: %v", err)
		}
		if len(outcome.Issues) != 0 {
			t.Fatalf("expected 0 validation issues for novel mandatory pantry ingredient, got: %v", outcome.Issues)
		}
	})
}

func TestPersistNewFoodItemsAndMap_DynamicGramsAndCatalogMacros(t *testing.T) {
	t.Parallel()

	agent := &NutritionAgent{}
	catalog := []FoodNutrientDTO{
		{ID: "p1", Name: "Ức gà tươi", Category: "PROTEIN", CaloriesPer100g: 165, ProteinPer100g: 31, CarbsPer100g: 0, FatPer100g: 3.6},
		{ID: "c1", Name: "Khoai lang luộc", Category: "CARB", CaloriesPer100g: 90, ProteinPer100g: 2, CarbsPer100g: 21, FatPer100g: 0.1},
		{ID: "v1", Name: "Bông cải xanh", Category: "VEGGIE", CaloriesPer100g: 34, ProteinPer100g: 2.8, CarbsPer100g: 7, FatPer100g: 0.4},
	}

	t.Run("uses AI-specified grams and computes macros deterministically from catalog", func(t *testing.T) {
		t.Parallel()
		plan := &GeneratedMealPlan{
			Options: []GeneratedMealOption{
				{
					ProteinFoodID:     "p1",
					ProteinFoodName:   "Ức gà tươi",
					ProteinAmountGram: 100,
					CarbFoodID:        "c1",
					CarbFoodName:      "Khoai lang luộc",
					CarbAmountGram:    150,
					VeggieFoodID:      "v1",
					VeggieFoodName:    "Bông cải xanh",
					VeggieAmountGram:  80,
					RecipeName:        "Ức gà khoai lang",
					CookingSteps:      []string{"Luộc khoai", "Áp chảo gà"},
					TotalProteinGrams: 99, // deliberately wrong AI guess
					TotalCarbGrams:    99,
					TotalFatGrams:     99,
				},
			},
		}

		res, err := agent.persistNewFoodItemsAndMap(context.Background(), NutritionPromptContext{}, plan, catalog)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res) != 1 {
			t.Fatalf("got %d results, want 1", len(res))
		}

		opt := res[0]
		if len(opt.SupplementaryIngredients) != 3 {
			t.Fatalf("got %d ingredients, want 3", len(opt.SupplementaryIngredients))
		}
		if opt.SupplementaryIngredients[0].Grams() != 100 ||
			opt.SupplementaryIngredients[1].Grams() != 150 ||
			opt.SupplementaryIngredients[2].Grams() != 80 {
			t.Fatalf("expected dynamic grams 100/150/80, got %.1f/%.1f/%.1f",
				opt.SupplementaryIngredients[0].Grams(),
				opt.SupplementaryIngredients[1].Grams(),
				opt.SupplementaryIngredients[2].Grams())
		}

		// Expected: P = 31*1 + 2*1.5 + 2.8*0.8 = 36.24 -> 36.2
		//           C = 0 + 21*1.5 + 7*0.8 = 37.1
		//           F = 3.6*1 + 0.1*1.5 + 0.4*0.8 = 4.07 -> 4.1
		if opt.TotalProteinGrams != 36.2 || opt.TotalCarbGrams != 37.1 || opt.TotalFatGrams != 4.1 {
			t.Fatalf("got macros P=%.1f C=%.1f F=%.1f, want P=36.2 C=37.1 F=4.1",
				opt.TotalProteinGrams, opt.TotalCarbGrams, opt.TotalFatGrams)
		}
	})

	t.Run("preserves AI macros for novel UNKNOWN ingredient while keeping dynamic grams", func(t *testing.T) {
		t.Parallel()
		plan := &GeneratedMealPlan{
			Options: []GeneratedMealOption{
				{
					ProteinFoodID:     "pantry-novel-venison",
					ProteinFoodName:   "Thịt nai",
					ProteinAmountGram: 130,
					CarbFoodID:        "c1",
					CarbFoodName:      "Khoai lang luộc",
					CarbAmountGram:    180,
					VeggieFoodID:      "v1",
					VeggieFoodName:    "Bông cải xanh",
					VeggieAmountGram:  100,
					RecipeName:        "Thịt nai áp chảo",
					CookingSteps:      []string{"Áp chảo thịt nai"},
					TotalProteinGrams: 42,
					TotalCarbGrams:    45,
					TotalFatGrams:     8,
				},
			},
		}

		res, err := agent.persistNewFoodItemsAndMap(context.Background(), NutritionPromptContext{}, plan, catalog)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		opt := res[0]
		if opt.SupplementaryIngredients[0].Grams() != 130 {
			t.Fatalf("got protein gram %.1f, want 130", opt.SupplementaryIngredients[0].Grams())
		}
		if opt.TotalProteinGrams != 42 || opt.TotalCarbGrams != 45 || opt.TotalFatGrams != 8 {
			t.Fatalf("expected AI macros preserved for novel item, got P=%.1f C=%.1f F=%.1f",
				opt.TotalProteinGrams, opt.TotalCarbGrams, opt.TotalFatGrams)
		}
	})

	t.Run("scales portions deterministically toward target meal calories", func(t *testing.T) {
		t.Parallel()
		plan := &GeneratedMealPlan{
			Options: []GeneratedMealOption{
				{
					ProteinFoodID:     "p1",
					ProteinFoodName:   "Ức gà tươi",
					ProteinAmountGram: 100,
					CarbFoodID:        "c1",
					CarbFoodName:      "Khoai lang luộc",
					CarbAmountGram:    150,
					VeggieFoodID:      "v1",
					VeggieFoodName:    "Bông cải xanh",
					VeggieAmountGram:  80,
					RecipeName:        "Ức gà khoai lang",
					CookingSteps:      []string{"Luộc khoai", "Áp chảo gà"},
				},
			},
		}
		pCtx := NutritionPromptContext{
			MealType:           FlowPantry,
			TargetMealCalories: 550,
		}
		res, err := agent.persistNewFoodItemsAndMap(context.Background(), pCtx, plan, catalog)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		opt := res[0]
		estCal := 4*opt.TotalProteinGrams + 4*opt.TotalCarbGrams + 9*opt.TotalFatGrams
		if estCal < 480 || estCal > 620 {
			t.Fatalf("expected scaled calories near 550 kcal (480..620), got %.1f kcal (grams=%.0f/%.0f/%.0f)",
				estCal,
				opt.SupplementaryIngredients[0].Grams(),
				opt.SupplementaryIngredients[1].Grams(),
				opt.SupplementaryIngredients[2].Grams())
		}
	})

	t.Run("scales mandatory known and UNKNOWN pantry items toward target calories", func(t *testing.T) {
		t.Parallel()
		plan := &GeneratedMealPlan{
			Options: []GeneratedMealOption{
				{
					ProteinFoodID:     "pantry-chicken-1",
					ProteinFoodName:   "Ức gà tươi",
					ProteinAmountGram: 100,
					CarbFoodID:        "c1",
					CarbFoodName:      "Khoai lang luộc",
					CarbAmountGram:    150,
					VeggieFoodID:      "v1",
					VeggieFoodName:    "Bông cải xanh",
					VeggieAmountGram:  80,
					RecipeName:        "Ức gà khoai lang",
					CookingSteps:      []string{"Áp chảo gà"},
				},
				{
					ProteinFoodID:     "pantry-novel-venison",
					ProteinFoodName:   "Thịt nai",
					ProteinAmountGram: 120,
					CarbFoodID:        "c1",
					CarbFoodName:      "Khoai lang luộc",
					CarbAmountGram:    150,
					VeggieFoodID:      "v1",
					VeggieFoodName:    "Bông cải xanh",
					VeggieAmountGram:  80,
					RecipeName:        "Thịt nai áp chảo",
					CookingSteps:      []string{"Áp chảo thịt nai"},
					TotalProteinGrams: 36,
					TotalCarbGrams:    45,
					TotalFatGrams:     10,
				},
			},
		}
		pCtx := NutritionPromptContext{
			MealType:           FlowPantry,
			TargetMealCalories: 650,
			MandatoryUserIngredients: []FoodNutrientDTO{
				{ID: "pantry-chicken-1", Name: "Ức gà tươi", Category: "PROTEIN", CaloriesPer100g: 165, ProteinPer100g: 31, CarbsPer100g: 0, FatPer100g: 3.6},
				{ID: "pantry-novel-venison", Name: "Thịt nai", Category: "UNKNOWN"},
			},
		}
		res, err := agent.persistNewFoodItemsAndMap(context.Background(), pCtx, plan, catalog[1:])
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for idx, opt := range res {
			estCal := 4*opt.TotalProteinGrams + 4*opt.TotalCarbGrams + 9*opt.TotalFatGrams
			if estCal < 560 || estCal > 720 {
				t.Fatalf("option[%d] expected scaled calories near 650 kcal (560..720), got %.1f kcal", idx, estCal)
			}
		}
	})
}
