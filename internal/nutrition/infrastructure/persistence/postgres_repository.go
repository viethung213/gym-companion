package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/entity"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/vo"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PostgresFoodItemRepository struct {
	db *gorm.DB
}

var _ repository.FoodItemRepository = (*PostgresFoodItemRepository)(nil)

func NewPostgresFoodItemRepository(db *gorm.DB) *PostgresFoodItemRepository {
	return &PostgresFoodItemRepository{db: db}
}

func (r *PostgresFoodItemRepository) FindByID(ctx context.Context, id string) (*aggregate.FoodItem, error) {
	var gormItem GormFoodItem
	db := GetDB(ctx, r.db)
	if err := db.First(&gormItem, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres food repo find id: %w", err)
	}
	return gormItem.ToDomain(i18n.FromContext(ctx)), nil
}

func (r *PostgresFoodItemRepository) FindByName(ctx context.Context, name string) (*aggregate.FoodItem, error) {
	var gormItem GormFoodItem
	db := GetDB(ctx, r.db)
	if err := db.First(&gormItem, "LOWER(name->>'en') = LOWER(?) OR LOWER(name->>'vi') = LOWER(?)", name, name).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres food repo find name: %w", err)
	}
	return gormItem.ToDomain(i18n.FromContext(ctx)), nil
}

func (r *PostgresFoodItemRepository) FindActiveCatalog(ctx context.Context) ([]vo.FoodNutrient, error) {
	var gormItems []GormFoodItem
	db := GetDB(ctx, r.db)
	if err := db.Where("status = ?", aggregate.FoodStatusActive).Find(&gormItems).Error; err != nil {
		return nil, fmt.Errorf("postgres food repo active catalog: %w", err)
	}

	locale := i18n.FromContext(ctx)
	result := make([]vo.FoodNutrient, 0, len(gormItems))
	for i := range gormItems {
		result = append(result, gormItems[i].ToNutrientDomain(locale))
	}
	return result, nil
}

func (r *PostgresFoodItemRepository) FindNutiFoodProducts(ctx context.Context) ([]vo.FoodNutrient, error) {
	var gormItems []GormFoodItem
	db := GetDB(ctx, r.db)
	if err := db.Where("is_nutifood_product = ? AND status = ?", true, aggregate.FoodStatusActive).Find(&gormItems).Error; err != nil {
		return nil, fmt.Errorf("postgres food repo nutifood products: %w", err)
	}

	locale := i18n.FromContext(ctx)
	result := make([]vo.FoodNutrient, 0, len(gormItems))
	for i := range gormItems {
		result = append(result, gormItems[i].ToNutrientDomain(locale))
	}
	return result, nil
}

func (r *PostgresFoodItemRepository) Save(ctx context.Context, item *aggregate.FoodItem) error {
	gormModel := FromDomainFoodItem(item)
	db := GetDB(ctx, r.db)
	if err := db.Create(gormModel).Error; err != nil {
		return fmt.Errorf("postgres food repo save: %w", err)
	}
	return nil
}

func (r *PostgresFoodItemRepository) Update(ctx context.Context, item *aggregate.FoodItem) error {
	gormModel := FromDomainFoodItem(item)
	db := GetDB(ctx, r.db)
	if err := db.Save(gormModel).Error; err != nil {
		return fmt.Errorf("postgres food repo update: %w", err)
	}
	return nil
}

type PostgresRecipeCacheRepository struct {
	db         *gorm.DB
	translator i18n.TextTranslator
}

var _ repository.RecipeCacheRepository = (*PostgresRecipeCacheRepository)(nil)

func NewPostgresRecipeCacheRepository(db *gorm.DB, translators ...i18n.TextTranslator) *PostgresRecipeCacheRepository {
	var tr i18n.TextTranslator
	if len(translators) > 0 {
		tr = translators[0]
	}
	return &PostgresRecipeCacheRepository{db: db, translator: tr}
}

func (r *PostgresRecipeCacheRepository) FindByHash(ctx context.Context, hash string) (*repository.CachedRecipe, error) {
	var gormRecipe GormRecipe
	db := GetDB(ctx, r.db)
	if err := db.First(&gormRecipe, "ingredient_hash = ?", hash).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres recipe cache repo find: %w", err)
	}

	locale := i18n.FromContext(ctx)
	nameLoc := i18n.ParseLocalizedText(gormRecipe.RecipeName)
	stepsLoc := i18n.ParseLocalizedList(gormRecipe.CookingStepsJSON)

	resolvedName, updatedName, nameTranslated := i18n.ResolveOrTranslate(ctx, nameLoc, locale, r.translator)
	resolvedSteps, updatedSteps, stepsTranslated := i18n.ResolveOrTranslateList(ctx, stepsLoc, locale, r.translator)

	if nameTranslated || stepsTranslated {
		updates := make(map[string]any, 2)
		if nameTranslated {
			if b, err := updatedName.MarshalJSONB(); err == nil {
				updates["recipe_name"] = b
			}
		}
		if stepsTranslated {
			if b, err := updatedSteps.MarshalJSONB(); err == nil {
				updates["cooking_steps"] = b
			}
		}
		if len(updates) > 0 {
			_ = db.Model(&GormRecipe{}).Where("id = ?", gormRecipe.ID).Updates(updates).Error
		}
	}

	ings, _ := UnmarshalIngredientsJSON(gormRecipe.IngredientsJSON)
	return &repository.CachedRecipe{
		ID:             gormRecipe.ID,
		IngredientHash: gormRecipe.IngredientHash,
		RecipeName:     resolvedName,
		CookingStyle:   gormRecipe.CookingStyle,
		Ingredients:    ings,
		CookingSteps:   resolvedSteps,
		CreatedAt:      gormRecipe.CreatedAt,
	}, nil
}

func (r *PostgresRecipeCacheRepository) Save(ctx context.Context, recipe *repository.CachedRecipe) error {
	locale := i18n.FromContext(ctx)
	nameJSON, _ := i18n.SingleLocaleText(locale, recipe.RecipeName).MarshalJSONB()
	stepsJSON, _ := i18n.SingleLocaleList(locale, recipe.CookingSteps).MarshalJSONB()
	ingsJSON, _ := MarshalIngredientsJSON(recipe.Ingredients)

	gormModel := &GormRecipe{
		ID:               recipe.ID,
		IngredientHash:   recipe.IngredientHash,
		RecipeName:       nameJSON,
		CookingStyle:     recipe.CookingStyle,
		IngredientsJSON:  ingsJSON,
		CookingStepsJSON: stepsJSON,
		CreatedAt:        recipe.CreatedAt,
	}

	db := GetDB(ctx, r.db)
	if err := db.Create(gormModel).Error; err != nil {
		return fmt.Errorf("postgres recipe cache repo save: %w", err)
	}
	return nil
}

type PostgresNutritionPlanRepository struct {
	db         *gorm.DB
	translator i18n.TextTranslator
}

var _ repository.NutritionPlanRepository = (*PostgresNutritionPlanRepository)(nil)

func NewPostgresNutritionPlanRepository(db *gorm.DB, translators ...i18n.TextTranslator) *PostgresNutritionPlanRepository {
	var tr i18n.TextTranslator
	if len(translators) > 0 {
		tr = translators[0]
	}
	return &PostgresNutritionPlanRepository{db: db, translator: tr}
}

func (r *PostgresNutritionPlanRepository) FindByUserIDAndDate(ctx context.Context, userID string, date time.Time) (*aggregate.NutritionPlan, error) {
	var gormPlan GormNutritionPlan
	startOfDay := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location()).UTC()
	endOfDay := startOfDay.Add(24 * time.Hour)
	dateStr := date.Format("2006-01-02")
	utcDateStr := date.UTC().Format("2006-01-02")
	db := GetDB(ctx, r.db)
	query := "user_id = ? AND (DATE(plan_date) = ? OR DATE(plan_date) = ? OR (plan_date >= ? AND plan_date < ?))"
	if err := db.First(&gormPlan, query, userID, dateStr, utcDateStr, startOfDay, endOfDay).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres nutrition plan repo find: %w", err)
	}

	alloc, _ := vo.NewCalorieAllocation(gormPlan.TargetCalories, gormPlan.TargetProtein, gormPlan.TargetCarbs, gormPlan.TargetFat)
	targetLocale := i18n.FromContext(ctx)
	meals, updatedJSON, translated, _ := LocalizeDailyMealsJSON(
		ctx,
		gormPlan.MealsJSON,
		i18n.Normalize(gormPlan.Locale),
		targetLocale,
		r.translator,
	)
	if translated && len(updatedJSON) > 0 {
		_ = db.Model(&GormNutritionPlan{}).Where("id = ?", gormPlan.ID).Update("meals_json", updatedJSON).Error
	}

	return aggregate.NewNutritionPlan(gormPlan.ID, gormPlan.UserID, gormPlan.PlanDate, alloc, meals), nil
}

func (r *PostgresNutritionPlanRepository) FindByUserIDAndDates(
	ctx context.Context,
	userID string,
	dates []time.Time,
) ([]*aggregate.NutritionPlan, error) {
	if len(dates) == 0 {
		return nil, nil
	}

	dateStrs := make([]string, 0, len(dates)*2)
	for _, d := range dates {
		dateStr := d.Format("2006-01-02")
		utcDateStr := d.UTC().Format("2006-01-02")
		dateStrs = append(dateStrs, dateStr)
		if utcDateStr != dateStr {
			dateStrs = append(dateStrs, utcDateStr)
		}
	}

	var gormPlans []GormNutritionPlan
	db := GetDB(ctx, r.db)
	if err := db.Where("user_id = ? AND (DATE(plan_date) IN ? OR plan_date IN ?)", userID, dateStrs, dateStrs).
		Order("plan_date ASC").
		Find(&gormPlans).Error; err != nil {
		return nil, fmt.Errorf("postgres nutrition plan repo find by dates: %w", err)
	}

	plans := make([]*aggregate.NutritionPlan, 0, len(gormPlans))
	for i := range gormPlans {
		p := &gormPlans[i]
		alloc, _ := vo.NewCalorieAllocation(p.TargetCalories, p.TargetProtein, p.TargetCarbs, p.TargetFat)
		meals, _ := UnmarshalDailyMealsJSON(p.MealsJSON)
		plans = append(plans, aggregate.NewNutritionPlan(p.ID, p.UserID, p.PlanDate, alloc, meals))
	}
	return plans, nil
}

func (r *PostgresNutritionPlanRepository) Save(ctx context.Context, plan *aggregate.NutritionPlan) error {
	locale := i18n.FromContext(ctx)
	mealsJSON, _ := MarshalDailyMealsJSON(plan.DailyMeals(), locale)
	alloc := plan.CalorieAllocation()

	gormModel := &GormNutritionPlan{
		ID:             plan.ID(),
		UserID:         plan.UserID(),
		PlanDate:       plan.PlanDate(),
		Locale:         locale.String(),
		TargetCalories: alloc.TargetCalories(),
		TargetProtein:  alloc.ProteinGrams(),
		TargetCarbs:    alloc.CarbGrams(),
		TargetFat:      alloc.FatGrams(),
		MealsJSON:      mealsJSON,
		CreatedAt:      plan.CreatedAt(),
		UpdatedAt:      plan.UpdatedAt(),
	}

	db := GetDB(ctx, r.db)
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "plan_date"}},
		DoUpdates: clause.AssignmentColumns([]string{"target_calories", "target_protein", "target_carbs", "target_fat", "meals_json", "updated_at"}),
	}).Create(gormModel).Error; err != nil {
		return fmt.Errorf("postgres nutrition plan repo save: %w", err)
	}
	return nil
}

func (r *PostgresNutritionPlanRepository) Update(ctx context.Context, plan *aggregate.NutritionPlan) error {
	locale := i18n.FromContext(ctx)
	mealsJSON, _ := MarshalDailyMealsJSON(plan.DailyMeals(), locale)
	alloc := plan.CalorieAllocation()

	gormModel := &GormNutritionPlan{
		ID:             plan.ID(),
		UserID:         plan.UserID(),
		PlanDate:       plan.PlanDate(),
		Locale:         locale.String(),
		TargetCalories: alloc.TargetCalories(),
		TargetProtein:  alloc.ProteinGrams(),
		TargetCarbs:    alloc.CarbGrams(),
		TargetFat:      alloc.FatGrams(),
		MealsJSON:      mealsJSON,
		UpdatedAt:      time.Now(),
	}

	db := GetDB(ctx, r.db)
	if err := db.Save(gormModel).Error; err != nil {
		return fmt.Errorf("postgres nutrition plan repo update: %w", err)
	}
	return nil
}

// FindActiveUserIDs trả về danh sách userID đã log bữa ăn trong withinDays ngày gần nhất.
// Dùng bởi DailyMenuCronWorker để xác định user cần sinh thực đơn.
func (r *PostgresNutritionPlanRepository) FindActiveUserIDs(ctx context.Context, withinDays int) ([]string, error) {
	since := time.Now().AddDate(0, 0, -withinDays)
	var userIDs []string
	db := GetDB(ctx, r.db)
	if err := db.Model(&GormMealLog{}).
		Where("logged_at >= ?", since).
		Distinct("user_id").
		Pluck("user_id", &userIDs).Error; err != nil {
		return nil, fmt.Errorf("postgres nutrition plan repo find active users: %w", err)
	}
	return userIDs, nil
}

func (r *PostgresNutritionPlanRepository) FindPlansForDate(ctx context.Context, targetDate time.Time) ([]*aggregate.NutritionPlan, error) {
	var gormPlans []GormNutritionPlan
	dateStr := targetDate.Format("2006-01-02")
	db := GetDB(ctx, r.db)
	if err := db.Where("DATE(plan_date) = ?", dateStr).Find(&gormPlans).Error; err != nil {
		return nil, fmt.Errorf("postgres nutrition plan repo find plans for date: %w", err)
	}

	result := make([]*aggregate.NutritionPlan, 0, len(gormPlans))
	for i := range gormPlans {
		gormPlan := &gormPlans[i]
		alloc, _ := vo.NewCalorieAllocation(gormPlan.TargetCalories, gormPlan.TargetProtein, gormPlan.TargetCarbs, gormPlan.TargetFat)
		meals, _ := UnmarshalDailyMealsJSON(gormPlan.MealsJSON)
		result = append(result, aggregate.NewNutritionPlan(gormPlan.ID, gormPlan.UserID, gormPlan.PlanDate, alloc, meals))
	}
	return result, nil
}

func (r *PostgresNutritionPlanRepository) GetUserMealSchedules(ctx context.Context, userID string) (map[string]string, error) {
	var records []GormUserMealSchedule
	db := GetDB(ctx, r.db)
	if err := db.Where("user_id = ?", userID).Find(&records).Error; err != nil {
		return nil, fmt.Errorf("postgres nutrition plan repo get user meal schedules: %w", err)
	}

	// Tự động khởi tạo dữ liệu mặc định trong bảng user_meal_schedules bằng SQL khi người dùng mới chưa có bản ghi
	if len(records) == 0 && userID != "" {
		defaultSchedules := map[string]string{
			"BREAKFAST": "07:00",
			"LUNCH":     "12:00",
			"SNACK":     "15:30",
			"DINNER":    "19:00",
		}
		if saveErr := r.SaveUserMealSchedules(ctx, userID, defaultSchedules); saveErr == nil {
			_ = db.Where("user_id = ?", userID).Find(&records).Error
		}
	}

	result := make(map[string]string)
	for _, rec := range records {
		result[rec.MealType] = rec.ScheduledTime
	}
	return result, nil
}

func (r *PostgresNutritionPlanRepository) SaveUserMealSchedules(ctx context.Context, userID string, schedules map[string]string) error {
	db := GetDB(ctx, r.db)
	now := time.Now()

	for mealType, scheduledTime := range schedules {
		if mealType == "" || scheduledTime == "" {
			continue
		}
		var record GormUserMealSchedule
		err := db.Where("user_id = ? AND meal_type = ?", userID, mealType).First(&record).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			newRecord := GormUserMealSchedule{
				ID:            uuid.NewSHA1(uuid.NameSpaceOID, []byte("ums_"+userID+"_"+mealType)).String(),
				UserID:        userID,
				MealType:      mealType,
				ScheduledTime: scheduledTime,
				UpdatedAt:     now,
			}
			if saveErr := db.Create(&newRecord).Error; saveErr != nil {
				return fmt.Errorf("postgres nutrition plan repo create user meal schedule: %w", saveErr)
			}
		case err == nil:
			record.ScheduledTime = scheduledTime
			record.UpdatedAt = now
			if saveErr := db.Save(&record).Error; saveErr != nil {
				return fmt.Errorf("postgres nutrition plan repo update user meal schedule: %w", saveErr)
			}
		default:
			return fmt.Errorf("postgres nutrition plan repo check user meal schedule: %w", err)
		}
	}
	return nil
}

type PostgresMealHistoryRepository struct {
	db         *gorm.DB
	translator i18n.TextTranslator
}

var _ repository.MealHistoryRepository = (*PostgresMealHistoryRepository)(nil)

func NewPostgresMealHistoryRepository(db *gorm.DB, translators ...i18n.TextTranslator) *PostgresMealHistoryRepository {
	var tr i18n.TextTranslator
	if len(translators) > 0 {
		tr = translators[0]
	}
	return &PostgresMealHistoryRepository{db: db, translator: tr}
}

func (r *PostgresMealHistoryRepository) FindByUserID(ctx context.Context, userID string) (*aggregate.MealHistory, error) {
	var gormHist GormMealHistory
	db := GetDB(ctx, r.db)
	if err := db.First(&gormHist, "user_id = ?", userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres meal history repo find: %w", err)
	}

	var gormLogs []GormMealLog
	sevenDaysAgo := time.Now().AddDate(0, 0, -7)
	_ = db.Where("history_id = ? AND logged_at >= ?", gormHist.ID, sevenDaysAgo).Order("logged_at ASC").Find(&gormLogs).Error

	return r.buildLocalizedHistory(ctx, db, &gormHist, gormLogs), nil
}

func (r *PostgresMealHistoryRepository) FindByUserIDAndDateRange(
	ctx context.Context,
	userID string,
	from, to time.Time,
) (*aggregate.MealHistory, error) {
	var gormHist GormMealHistory
	db := GetDB(ctx, r.db)
	if err := db.First(&gormHist, "user_id = ?", userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres meal history repo find by user and date range: %w", err)
	}

	startOfDay := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
	endOfDay := time.Date(to.Year(), to.Month(), to.Day(), 23, 59, 59, 999999999, to.Location())

	var gormLogs []GormMealLog
	err := db.Where("history_id = ? AND logged_at >= ? AND logged_at <= ?", gormHist.ID, startOfDay, endOfDay).
		Order("logged_at ASC").
		Find(&gormLogs).Error
	if err != nil {
		return nil, fmt.Errorf("postgres meal history repo find logs by date range: %w", err)
	}

	return r.buildLocalizedHistory(ctx, db, &gormHist, gormLogs), nil
}

func (r *PostgresMealHistoryRepository) buildLocalizedHistory(
	ctx context.Context,
	db *gorm.DB,
	gormHist *GormMealHistory,
	gormLogs []GormMealLog,
) *aggregate.MealHistory {
	targetLocale := i18n.FromContext(ctx)
	parsed := make([]i18n.LocalizedText, len(gormLogs))
	updatedIdx := make(map[int]bool)
	batch := i18n.NewBatchLocalizer(i18n.DefaultLocale, targetLocale, r.translator)

	for i := range gormLogs {
		idx := i
		parsed[idx] = i18n.ParseLocalizedText(gormLogs[idx].MealName)
		batch.AddValue(&parsed[idx], func() { updatedIdx[idx] = true })
	}

	if batch.Execute(ctx) {
		for idx := range updatedIdx {
			if b, mErr := parsed[idx].MarshalJSONB(); mErr == nil {
				_ = db.Model(&GormMealLog{}).Where("id = ?", gormLogs[idx].ID).Update("meal_name", b).Error
			}
		}
	}

	history := aggregate.NewMealHistory(gormHist.ID, gormHist.UserID)
	for i := range gormLogs {
		logItem := &gormLogs[i]
		history.AddMealLog(aggregate.NewMealLog(
			logItem.ID, logItem.HistoryID, logItem.UserID, logItem.MealType, parsed[i].Resolve(targetLocale), logItem.Portion,
			logItem.Calories, logItem.Protein, logItem.Carbs, logItem.Fat, logItem.LoggedAt,
		))
	}
	return history
}

func (r *PostgresMealHistoryRepository) Save(ctx context.Context, history *aggregate.MealHistory) error {
	db := GetDB(ctx, r.db)
	return db.Transaction(func(tx *gorm.DB) error {
		var existing GormMealHistory
		err := tx.Where("user_id = ?", history.UserID()).First(&existing).Error
		historyID := history.ID()

		switch {
		case err == nil:
			historyID = existing.ID
			existing.UpdatedAt = time.Now()
			if saveErr := tx.Save(&existing).Error; saveErr != nil {
				return fmt.Errorf("postgres meal history repo update parent: %w", saveErr)
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
			gormHist := &GormMealHistory{
				ID:        historyID,
				UserID:    history.UserID(),
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}
			if createErr := tx.Create(gormHist).Error; createErr != nil {
				return fmt.Errorf("postgres meal history repo create parent: %w", createErr)
			}
		default:
			return fmt.Errorf("postgres meal history repo find parent: %w", err)
		}

		locale := i18n.FromContext(ctx)
		logs := history.MealLogs()
		for i := range logs {
			logItem := &logs[i]
			mealNameJSON, _ := i18n.SingleLocaleText(locale, logItem.MealName()).MarshalJSONB()
			gormLog := &GormMealLog{
				ID:        logItem.ID(),
				HistoryID: historyID,
				UserID:    logItem.UserID(),
				MealType:  logItem.MealType(),
				MealName:  mealNameJSON,
				Portion:   logItem.Portion(),
				Calories:  logItem.Calories(),
				Protein:   logItem.Protein(),
				Carbs:     logItem.Carbs(),
				Fat:       logItem.Fat(),
				LoggedAt:  logItem.LoggedAt(),
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"meal_type", "meal_name", "portion", "calories", "protein", "carbs", "fat", "logged_at"}),
			}).Create(gormLog).Error; err != nil {
				return fmt.Errorf("postgres meal history repo save log: %w", err)
			}
		}

		return nil
	})
}

type PostgresWeeklyInsightRepository struct {
	db         *gorm.DB
	translator i18n.TextTranslator
}

var _ repository.WeeklyInsightRepository = (*PostgresWeeklyInsightRepository)(nil)

func NewPostgresWeeklyInsightRepository(db *gorm.DB, translators ...i18n.TextTranslator) *PostgresWeeklyInsightRepository {
	var tr i18n.TextTranslator
	if len(translators) > 0 {
		tr = translators[0]
	}
	return &PostgresWeeklyInsightRepository{db: db, translator: tr}
}

func (r *PostgresWeeklyInsightRepository) Save(ctx context.Context, insight *entity.WeeklyInsight) error {
	if insight == nil {
		return errors.New("weekly insight is nil")
	}
	db := GetDB(ctx, r.db)
	gormModel, err := ToGormWeeklyInsight(insight, i18n.FromContext(ctx))
	if err != nil {
		return fmt.Errorf("postgres weekly insight repo to gorm: %w", err)
	}

	if gormModel.ID == "" {
		gormModel.ID = uuid.New().String()
	}

	err = db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}, {Name: "start_date"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"end_date",
			"overall_score",
			"summary",
			"predicted_cooking_style",
			"preferred_ingredients",
			"improvement_areas",
			"consumed_calories",
			"target_calories",
			"consumed_protein",
			"target_protein",
			"consumed_carbs",
			"target_carbs",
			"consumed_fat",
			"target_fat",
			"logged_meals_count",
			"total_meals_count",
			"updated_at",
		}),
	}).Create(gormModel).Error

	if err != nil {
		return fmt.Errorf("postgres weekly insight repo save: %w", err)
	}
	return nil
}

func (r *PostgresWeeklyInsightRepository) GetLatestByUserID(ctx context.Context, userID string) (*entity.WeeklyInsight, error) {
	db := GetDB(ctx, r.db)
	var gormModel GormWeeklyInsight
	err := db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("start_date DESC").
		First(&gormModel).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres weekly insight repo get latest: %w", err)
	}
	return r.localizeWeeklyInsight(ctx, db, &gormModel)
}

func (r *PostgresWeeklyInsightRepository) GetByUserIDAndStartDate(ctx context.Context, userID string, startDate time.Time) (*entity.WeeklyInsight, error) {
	db := GetDB(ctx, r.db)
	var gormModel GormWeeklyInsight
	dateStr := startDate.Format("2006-01-02")
	err := db.WithContext(ctx).
		Where("user_id = ? AND (DATE(start_date) = ? OR start_date = ?)", userID, dateStr, startDate).
		First(&gormModel).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres weekly insight repo get by user and date: %w", err)
	}
	return r.localizeWeeklyInsight(ctx, db, &gormModel)
}

func (r *PostgresWeeklyInsightRepository) localizeWeeklyInsight(
	ctx context.Context,
	db *gorm.DB,
	gormModel *GormWeeklyInsight,
) (*entity.WeeklyInsight, error) {
	locale := i18n.FromContext(ctx)
	summaryLoc := i18n.ParseLocalizedText(gormModel.Summary)
	resolved, updated, translated := i18n.ResolveOrTranslate(ctx, summaryLoc, locale, r.translator)
	if translated {
		if b, err := updated.MarshalJSONB(); err == nil {
			gormModel.Summary = b
			_ = db.WithContext(ctx).Model(&GormWeeklyInsight{}).
				Where("id = ?", gormModel.ID).
				Update("summary", b).Error
		}
	}

	// Ensure ToDomain resolves to the requested locale text.
	if b, err := i18n.SingleLocaleText(i18n.DefaultLocale, resolved).MarshalJSONB(); err == nil {
		gormModel.Summary = b
	}
	domainInsight, err := gormModel.ToDomain()
	if err != nil {
		return nil, fmt.Errorf("postgres weekly insight repo map domain: %w", err)
	}
	return domainInsight, nil
}
