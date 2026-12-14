package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/entity"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/vo"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

func (g *GormFoodItem) ToDomain(locale i18n.Locale) *aggregate.FoodItem {
	var tags []string
	if len(g.AllergenTagsJSON) > 0 {
		_ = json.Unmarshal(g.AllergenTagsJSON, &tags)
	}
	nameLoc := i18n.ParseLocalizedText(g.Name)

	item := aggregate.ReconstructFoodItem(
		g.ID,
		nameLoc.Resolve(locale),
		g.Category,
		g.CaloriesPer100g,
		g.ProteinPer100g,
		g.CarbsPer100g,
		g.FatPer100g,
		tags,
		g.ProteinSource,
		g.CarbSource,
		g.IsNutiFoodProduct,
		g.PricePer100g,
		g.CostTier,
		g.Status,
		g.CreatedAt,
		g.UpdatedAt,
	)
	item.SetNameVI(nameLoc.VI)
	return item
}

func (g *GormFoodItem) ToNutrientDomain(locale i18n.Locale) vo.FoodNutrient {
	var tags []string
	if len(g.AllergenTagsJSON) > 0 {
		_ = json.Unmarshal(g.AllergenTagsJSON, &tags)
	}
	nameLoc := i18n.ParseLocalizedText(g.Name)

	return vo.NewFoodNutrient(
		g.ID,
		nameLoc.Resolve(locale),
		g.Category,
		g.CaloriesPer100g,
		g.ProteinPer100g,
		g.CarbsPer100g,
		g.FatPer100g,
		tags,
		g.ProteinSource,
		g.CarbSource,
		g.IsNutiFoodProduct,
		g.PricePer100g,
		g.CostTier,
	)
}

func FromDomainFoodItem(item *aggregate.FoodItem) *GormFoodItem {
	tagsJSON, _ := json.Marshal(item.AllergenTags())
	nameJSON, _ := i18n.NewLocalizedText(item.Name(), item.NameVI()).MarshalJSONB()
	return &GormFoodItem{
		ID:                item.ID(),
		Name:              nameJSON,
		Category:          item.Category(),
		CaloriesPer100g:   item.CaloriesPer100g(),
		ProteinPer100g:    item.ProteinPer100g(),
		CarbsPer100g:      item.CarbsPer100g(),
		FatPer100g:        item.FatPer100g(),
		AllergenTagsJSON:  tagsJSON,
		ProteinSource:     item.ProteinSource(),
		CarbSource:        item.CarbSource(),
		IsNutiFoodProduct: item.IsNutiFoodProduct(),
		PricePer100g:      item.PricePer100g(),
		CostTier:          item.CostTier(),
		Status:            item.Status(),
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	}
}

func (g *GormRecipe) ToDomain(locale i18n.Locale) *repository.CachedRecipe {
	nameLoc := i18n.ParseLocalizedText(g.RecipeName)
	stepsLoc := i18n.ParseLocalizedList(g.CookingStepsJSON)
	ings, _ := UnmarshalIngredientsJSON(g.IngredientsJSON)

	return &repository.CachedRecipe{
		ID:             g.ID,
		IngredientHash: g.IngredientHash,
		RecipeName:     nameLoc.Resolve(locale),
		CookingStyle:   g.CookingStyle,
		Ingredients:    ings,
		CookingSteps:   stepsLoc.Resolve(locale),
		CreatedAt:      g.CreatedAt,
	}
}

type jsonIngredientGramDTO struct {
	IngredientName     string              `json:"ingredientName"`
	IngredientNameI18n *i18n.LocalizedText `json:"ingredientNameI18n,omitempty"`
	Grams              float64             `json:"grams"`
	IsSupplementary    bool                `json:"isSupplementary"`
}

type jsonMealOptionDTO struct {
	OptionID          string                  `json:"optionId"`
	MealName          string                  `json:"mealName"`
	MealNameI18n      *i18n.LocalizedText     `json:"mealNameI18n,omitempty"`
	Calories          float64                 `json:"calories"`
	ProteinGrams      float64                 `json:"proteinGrams"`
	CarbGrams         float64                 `json:"carbGrams"`
	FatGrams          float64                 `json:"fatGrams"`
	Ingredients       []jsonIngredientGramDTO `json:"ingredients"`
	CookingSteps      []string                `json:"cookingSteps"`
	CookingStepsI18n  *i18n.LocalizedList     `json:"cookingStepsI18n,omitempty"`
	IsLogged          bool                    `json:"isLogged"`
	IsNutiFoodProduct bool                    `json:"isNutiFoodProduct"`
}

type jsonDailyMealDTO struct {
	MealType      string              `json:"mealType"`
	Options       []jsonMealOptionDTO `json:"options"`
	ScheduledTime string              `json:"scheduledTime"`
}

func MarshalDailyMealsJSON(meals []aggregate.DailyMeal, locale i18n.Locale) ([]byte, error) {
	return MarshalDailyMealsJSONPreservingI18n(meals, locale, nil)
}

// MarshalDailyMealsJSONPreservingI18n encodes meals for locale while retaining
// cached translations from existingJSON for matching OptionIDs.
func MarshalDailyMealsJSONPreservingI18n(
	meals []aggregate.DailyMeal,
	locale i18n.Locale,
	existingJSON []byte,
) ([]byte, error) {
	var existingOpts map[string]*jsonMealOptionDTO
	if len(existingJSON) > 0 {
		var prevDTOs []jsonDailyMealDTO
		if err := json.Unmarshal(existingJSON, &prevDTOs); err == nil {
			existingOpts = make(map[string]*jsonMealOptionDTO)
			for di := range prevDTOs {
				for oi := range prevDTOs[di].Options {
					opt := &prevDTOs[di].Options[oi]
					if opt.OptionID != "" {
						existingOpts[opt.OptionID] = opt
					}
				}
			}
		}
	}

	dtos := make([]jsonDailyMealDTO, 0, len(meals))
	for _, m := range meals {
		optDTOs := make([]jsonMealOptionDTO, 0, len(m.Options()))
		for _, opt := range m.Options() {
			prevOpt, hasPrev := existingOpts[opt.OptionID()]

			ingDTOs := make([]jsonIngredientGramDTO, 0, len(opt.Ingredients()))
			for idx, ing := range opt.Ingredients() {
				ingLoc := i18n.SingleLocaleText(locale, ing.IngredientName())
				if hasPrev && len(prevOpt.Ingredients) == len(opt.Ingredients()) &&
					prevOpt.Ingredients[idx].IngredientNameI18n != nil &&
					prevOpt.Ingredients[idx].Grams == ing.Grams() {
					ingLoc = prevOpt.Ingredients[idx].IngredientNameI18n.With(locale, ing.IngredientName())
				}
				ingDTOs = append(ingDTOs, jsonIngredientGramDTO{
					IngredientName:     ing.IngredientName(),
					IngredientNameI18n: &ingLoc,
					Grams:              ing.Grams(),
					IsSupplementary:    ing.IsSupplementary(),
				})
			}

			nameLoc := i18n.SingleLocaleText(locale, opt.MealName())
			if hasPrev && prevOpt.MealNameI18n != nil {
				nameLoc = prevOpt.MealNameI18n.With(locale, opt.MealName())
			}

			stepsLoc := i18n.SingleLocaleList(locale, opt.CookingSteps())
			if hasPrev && prevOpt.CookingStepsI18n != nil {
				stepsLoc = prevOpt.CookingStepsI18n.With(locale, opt.CookingSteps())
			}

			optDTOs = append(optDTOs, jsonMealOptionDTO{
				OptionID:          opt.OptionID(),
				MealName:          opt.MealName(),
				MealNameI18n:      &nameLoc,
				Calories:          opt.Calories(),
				ProteinGrams:      opt.ProteinGrams(),
				CarbGrams:         opt.CarbGrams(),
				FatGrams:          opt.FatGrams(),
				Ingredients:       ingDTOs,
				CookingSteps:      opt.CookingSteps(),
				CookingStepsI18n:  &stepsLoc,
				IsLogged:          opt.IsLogged(),
				IsNutiFoodProduct: opt.IsNutiFoodProduct(),
			})
		}
		dtos = append(dtos, jsonDailyMealDTO{
			MealType:      m.MealType(),
			Options:       optDTOs,
			ScheduledTime: m.ScheduledTime(),
		})
	}
	return json.Marshal(dtos)
}

func UnmarshalDailyMealsJSON(data []byte) ([]aggregate.DailyMeal, error) {
	meals, _, _, err := LocalizeDailyMealsJSON(context.Background(), data, i18n.DefaultLocale, i18n.DefaultLocale, nil)
	return meals, err
}

// LocalizeDailyMealsJSON decodes meals_json for targetLocale. When targetLocale
// is missing from stored meal options and translator is provided, it performs a
// single batched translation from the available locale and returns the updated
// JSONB payload so the repository can cache it in PostgreSQL.
func LocalizeDailyMealsJSON(
	ctx context.Context,
	data []byte,
	sourceLocale i18n.Locale,
	targetLocale i18n.Locale,
	translator i18n.TextTranslator,
) (meals []aggregate.DailyMeal, updatedJSON []byte, translated bool, err error) {
	if len(data) == 0 {
		return nil, nil, false, nil
	}
	var dtos []jsonDailyMealDTO
	if err := json.Unmarshal(data, &dtos); err != nil {
		return nil, nil, false, err
	}

	targetLocale = i18n.Normalize(string(targetLocale))
	batch := i18n.NewBatchLocalizer(sourceLocale, targetLocale, translator)

	for mi := range dtos {
		for oi := range dtos[mi].Options {
			opt := &dtos[mi].Options[oi]
			batch.AddText(&opt.MealNameI18n, opt.MealName)
			batch.AddList(&opt.CookingStepsI18n, opt.CookingSteps)
			for ii := range opt.Ingredients {
				ing := &opt.Ingredients[ii]
				batch.AddText(&ing.IngredientNameI18n, ing.IngredientName)
			}
		}
	}

	if batch.Execute(ctx) {
		if encoded, mErr := json.Marshal(dtos); mErr == nil {
			updatedJSON = encoded
			translated = true
		}
	}

	meals = make([]aggregate.DailyMeal, 0, len(dtos))
	for _, dto := range dtos {
		opts := make([]aggregate.MealOption, 0, len(dto.Options))
		for oi := range dto.Options {
			optDTO := &dto.Options[oi]
			ings := make([]aggregate.IngredientGram, 0, len(optDTO.Ingredients))
			for _, ingDTO := range optDTO.Ingredients {
				ingName := ingDTO.IngredientName
				if ingDTO.IngredientNameI18n != nil {
					if resolved := ingDTO.IngredientNameI18n.Resolve(targetLocale); resolved != "" {
						ingName = resolved
					}
				}
				ings = append(ings, aggregate.NewIngredientGram(ingName, ingDTO.Grams, ingDTO.IsSupplementary))
			}
			mealName := optDTO.MealName
			if optDTO.MealNameI18n != nil {
				if resolved := optDTO.MealNameI18n.Resolve(targetLocale); resolved != "" {
					mealName = resolved
				}
			}
			steps := optDTO.CookingSteps
			if optDTO.CookingStepsI18n != nil {
				if resolved := optDTO.CookingStepsI18n.Resolve(targetLocale); len(resolved) > 0 {
					steps = resolved
				}
			}
			opts = append(opts, aggregate.ReconstructMealOption(
				optDTO.OptionID,
				mealName,
				optDTO.Calories,
				optDTO.ProteinGrams,
				optDTO.CarbGrams,
				optDTO.FatGrams,
				ings,
				steps,
				optDTO.IsLogged,
				optDTO.IsNutiFoodProduct,
			))
		}
		meals = append(meals, aggregate.NewDailyMealWithSchedule(dto.MealType, opts, dto.ScheduledTime))
	}
	return meals, updatedJSON, translated, nil
}

func MarshalIngredientsJSON(ingredients []aggregate.IngredientGram) ([]byte, error) {
	dtos := make([]jsonIngredientGramDTO, 0, len(ingredients))
	for _, ing := range ingredients {
		dtos = append(dtos, jsonIngredientGramDTO{
			IngredientName:  ing.IngredientName(),
			Grams:           ing.Grams(),
			IsSupplementary: ing.IsSupplementary(),
		})
	}
	return json.Marshal(dtos)
}

func UnmarshalIngredientsJSON(data []byte) ([]aggregate.IngredientGram, error) {
	if len(data) == 0 {
		return nil, nil
	}
	var dtos []jsonIngredientGramDTO
	if err := json.Unmarshal(data, &dtos); err != nil {
		return nil, err
	}
	ings := make([]aggregate.IngredientGram, 0, len(dtos))
	for _, dto := range dtos {
		ings = append(ings, aggregate.NewIngredientGram(dto.IngredientName, dto.Grams, dto.IsSupplementary))
	}
	return ings, nil
}

type jsonWeeklyImprovementAreaDTO struct {
	Nutrient    string  `json:"nutrient"`
	Action      string  `json:"action"`
	DeltaAmount float64 `json:"delta_amount"`
	Suggestion  string  `json:"suggestion"`
}

func (g *GormWeeklyInsight) ToDomain() (*entity.WeeklyInsight, error) {
	var prefs []string
	if len(g.PreferredIngredients) > 0 {
		_ = json.Unmarshal(g.PreferredIngredients, &prefs)
	}

	var areaDTOs []jsonWeeklyImprovementAreaDTO
	if len(g.ImprovementAreas) > 0 {
		_ = json.Unmarshal(g.ImprovementAreas, &areaDTOs)
	}
	areas := make([]entity.WeeklyImprovementArea, 0, len(areaDTOs))
	for _, a := range areaDTOs {
		areas = append(areas, entity.WeeklyImprovementArea{
			Nutrient:    a.Nutrient,
			Action:      a.Action,
			DeltaAmount: a.DeltaAmount,
			Suggestion:  a.Suggestion,
		})
	}

	summary := entity.WeeklyMacroSummary{
		ConsumedCalories: g.ConsumedCalories,
		TargetCalories:   g.TargetCalories,
		ConsumedProtein:  g.ConsumedProtein,
		TargetProtein:    g.TargetProtein,
		ConsumedCarbs:    g.ConsumedCarbs,
		TargetCarbs:      g.TargetCarbs,
		ConsumedFat:      g.ConsumedFat,
		TargetFat:        g.TargetFat,
		LoggedMealsCount: g.LoggedMealsCount,
		TotalMealsCount:  g.TotalMealsCount,
	}

	return entity.ReconstructWeeklyInsight(
		g.ID,
		g.UserID,
		g.StartDate,
		g.EndDate,
		g.OverallScore,
		i18n.ParseLocalizedText(g.Summary).Resolve(i18n.DefaultLocale),
		g.PredictedCookingStyle,
		prefs,
		areas,
		&summary,
		g.CreatedAt,
		g.UpdatedAt,
	)
}

func ToGormWeeklyInsight(domain *entity.WeeklyInsight, locale i18n.Locale) (*GormWeeklyInsight, error) {
	summaryJSON, err := i18n.SingleLocaleText(locale, domain.Summary()).MarshalJSONB()
	if err != nil {
		return nil, fmt.Errorf("marshal weekly insight summary: %w", err)
	}
	prefsJSON, err := json.Marshal(domain.PreferredIngredients())
	if err != nil {
		return nil, fmt.Errorf("marshal preferred ingredients: %w", err)
	}

	areas := domain.ImprovementAreas()
	areaDTOs := make([]jsonWeeklyImprovementAreaDTO, 0, len(areas))
	for _, a := range areas {
		areaDTOs = append(areaDTOs, jsonWeeklyImprovementAreaDTO{
			Nutrient:    a.Nutrient,
			Action:      a.Action,
			DeltaAmount: a.DeltaAmount,
			Suggestion:  a.Suggestion,
		})
	}
	areasJSON, err := json.Marshal(areaDTOs)
	if err != nil {
		return nil, fmt.Errorf("marshal improvement areas: %w", err)
	}

	sum := domain.WeeklySummary()
	return &GormWeeklyInsight{
		ID:                    domain.ID(),
		UserID:                domain.UserID(),
		StartDate:             domain.StartDate(),
		EndDate:               domain.EndDate(),
		OverallScore:          domain.OverallScore(),
		Summary:               summaryJSON,
		PredictedCookingStyle: domain.PredictedCookingStyle(),
		PreferredIngredients:  prefsJSON,
		ImprovementAreas:      areasJSON,
		ConsumedCalories:      sum.ConsumedCalories,
		TargetCalories:        sum.TargetCalories,
		ConsumedProtein:       sum.ConsumedProtein,
		TargetProtein:         sum.TargetProtein,
		ConsumedCarbs:         sum.ConsumedCarbs,
		TargetCarbs:           sum.TargetCarbs,
		ConsumedFat:           sum.ConsumedFat,
		TargetFat:             sum.TargetFat,
		LoggedMealsCount:      sum.LoggedMealsCount,
		TotalMealsCount:       sum.TotalMealsCount,
		CreatedAt:             domain.CreatedAt(),
		UpdatedAt:             domain.UpdatedAt(),
	}, nil
}

// ToDomain converts GormUserAllergy to domain UserAllergy entity.
func (g *GormUserAllergy) ToDomain() *entity.UserAllergy {
	if g == nil {
		return nil
	}
	e, _ := entity.NewUserAllergy(g.ID, g.UserID, g.AllergenName, g.CreatedAt)
	return e
}

// FromDomainUserAllergy converts domain UserAllergy entity to GormUserAllergy.
func FromDomainUserAllergy(e *entity.UserAllergy) GormUserAllergy {
	if e == nil {
		return GormUserAllergy{}
	}
	return GormUserAllergy{
		ID:           e.ID(),
		UserID:       e.UserID(),
		AllergenName: e.AllergenName(),
		CreatedAt:    e.CreatedAt(),
	}
}
