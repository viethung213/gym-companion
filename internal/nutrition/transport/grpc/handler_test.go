package grpc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	nutritionv1msg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/nutrition/v1/message"
	"github.com/viethung213/gym-companion/internal/nutrition/application/command"
	"github.com/viethung213/gym-companion/internal/nutrition/application/query"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/entity"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/service"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/vo"
	"github.com/viethung213/gym-companion/internal/nutrition/test/testutil"
	"github.com/viethung213/gym-companion/internal/nutrition/transport/grpc"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type mockPlanRepoForTransport struct {
	plans     map[string]*aggregate.NutritionPlan
	schedules map[string]map[string]string
}

func (m *mockPlanRepoForTransport) FindByUserIDAndDate(_ context.Context, userID string, date time.Time) (*aggregate.NutritionPlan, error) {
	key := userID + date.Format("2006-01-02")
	return m.plans[key], nil
}

func (m *mockPlanRepoForTransport) FindByUserIDAndDates(_ context.Context, userID string, dates []time.Time) ([]*aggregate.NutritionPlan, error) {
	var result []*aggregate.NutritionPlan
	for _, d := range dates {
		key := userID + d.Format("2006-01-02")
		if p, ok := m.plans[key]; ok {
			result = append(result, p)
		}
	}
	return result, nil
}

func (m *mockPlanRepoForTransport) Save(_ context.Context, plan *aggregate.NutritionPlan) error {
	key := plan.UserID() + plan.PlanDate().Format("2006-01-02")
	m.plans[key] = plan
	return nil
}

func (m *mockPlanRepoForTransport) Update(_ context.Context, plan *aggregate.NutritionPlan) error {
	return m.Save(context.Background(), plan)
}

type mockUserAllergyRepoForTransport struct {
	allergies map[string][]*entity.UserAllergy
	findErr   error
}

func (m *mockUserAllergyRepoForTransport) FindAllergiesByUserID(_ context.Context, userID string) ([]*entity.UserAllergy, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	if m.allergies == nil {
		return nil, nil
	}
	return m.allergies[userID], nil
}

func (m *mockUserAllergyRepoForTransport) BatchFindAllergiesByUserIDs(_ context.Context, userIDs []string) (map[string][]string, error) {
	res := make(map[string][]string, len(userIDs))
	for _, uid := range userIDs {
		if m.allergies != nil {
			names := make([]string, 0, len(m.allergies[uid]))
			for _, a := range m.allergies[uid] {
				names = append(names, a.AllergenName())
			}
			res[uid] = names
		}
	}
	return res, nil
}

func (m *mockUserAllergyRepoForTransport) SetAllergies(_ context.Context, userID string, allergies []*entity.UserAllergy) error {
	if m.allergies == nil {
		m.allergies = make(map[string][]*entity.UserAllergy)
	}
	m.allergies[userID] = allergies
	return nil
}

func (m *mockPlanRepoForTransport) FindActiveUserIDs(_ context.Context, _ int) ([]string, error) {
	return nil, nil
}

func (m *mockPlanRepoForTransport) FindPlansForDate(_ context.Context, _ time.Time) ([]*aggregate.NutritionPlan, error) {
	return nil, nil
}

func (m *mockPlanRepoForTransport) GetUserMealSchedules(_ context.Context, userID string) (map[string]string, error) {
	return m.schedules[userID], nil
}

func TestGetMealScheduleUsesAuthenticatedAthlete(t *testing.T) {
	repo := &mockPlanRepoForTransport{schedules: map[string]map[string]string{
		"athlete": {"BREAKFAST": "08:07", "DINNER": "19:00"},
		"other":   {"BREAKFAST": "07:10"},
	}}
	handler := (&grpc.GRPCHandler{}).WithMealSchedule(query.NewGetMealScheduleHandler(repo))
	request := &nutritionv1msg.GetMealScheduleRequest{}
	if _, err := handler.GetMealSchedule(t.Context(), request); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("anonymous schedule read: %v", err)
	}
	ctx := middleware.WithActor(t.Context(), "athlete", "User")
	result, err := handler.GetMealSchedule(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	items := result.GetSchedules()
	if len(items) != 2 || items[0].GetScheduledTime() != "08:07" || items[1].GetMealType() != "DINNER" {
		t.Fatalf("unexpected meal schedule: %v", items)
	}
}

func (m *mockPlanRepoForTransport) SaveUserMealSchedules(_ context.Context, _ string, _ map[string]string) error {
	return nil
}

type mockHistoryRepoForTransport struct {
	history *aggregate.MealHistory
	from    time.Time
	to      time.Time
}

func (m *mockHistoryRepoForTransport) FindByUserID(_ context.Context, _ string) (*aggregate.MealHistory, error) {
	return m.history, nil
}

func (m *mockHistoryRepoForTransport) FindByUserIDAndDateRange(_ context.Context, _ string, from, to time.Time) (*aggregate.MealHistory, error) {
	m.from = from
	m.to = to
	return m.history, nil
}

func (m *mockHistoryRepoForTransport) Save(_ context.Context, history *aggregate.MealHistory) error {
	m.history = history
	return nil
}

type mockFoodRepoForTransport struct {
	items map[string]*aggregate.FoodItem
}

func (m *mockFoodRepoForTransport) FindByID(_ context.Context, id string) (*aggregate.FoodItem, error) {
	return m.items[id], nil
}

func (m *mockFoodRepoForTransport) FindByName(_ context.Context, _ string) (*aggregate.FoodItem, error) {
	return nil, nil
}

func (m *mockFoodRepoForTransport) FindActiveCatalog(_ context.Context) ([]vo.FoodNutrient, error) {
	return []vo.FoodNutrient{
		vo.NewFoodNutrient("f1", "Ức gà", "PROTEIN", 165, 31, 0, 3.6, nil, "", "", false, 13000, "BUDGET"),
	}, nil
}

func (m *mockFoodRepoForTransport) FindNutiFoodProducts(_ context.Context) ([]vo.FoodNutrient, error) {
	return nil, nil
}

func (m *mockFoodRepoForTransport) Save(_ context.Context, item *aggregate.FoodItem) error {
	m.items[item.ID()] = item
	return nil
}

func (m *mockFoodRepoForTransport) Update(_ context.Context, item *aggregate.FoodItem) error {
	m.items[item.ID()] = item
	return nil
}

type mockRecipeCacheRepoForTransport struct{}

func (m *mockRecipeCacheRepoForTransport) FindByHash(_ context.Context, _ string) (*repository.CachedRecipe, error) {
	return nil, nil
}

func (m *mockRecipeCacheRepoForTransport) Save(_ context.Context, _ *repository.CachedRecipe) error {
	return nil
}

type mockAIServiceForTransport struct{}

func (m *mockAIServiceForTransport) SelectCreativeMealOptions(
	_ context.Context,
	_ repository.AIMenuPromptContext,
) ([]repository.GeneratedRecipeResult, error) {
	return []repository.GeneratedRecipeResult{
		{
			RecipeName:   "Ức gà áp chảo",
			CookingSteps: []string{"Áp chảo 15 phút"},
			SupplementaryIngredients: []aggregate.IngredientGram{
				aggregate.NewIngredientGram("Ức gà", 150, false),
				aggregate.NewIngredientGram("Khoai lang", 200, false),
				aggregate.NewIngredientGram("Bông cải", 120, false),
			},
		},
	}, nil
}

func (m *mockAIServiceForTransport) EstimateNutrient(_ context.Context, _, _ string) (*repository.EstimatedNutrientResult, error) {
	return &repository.EstimatedNutrientResult{Calories: 450, Protein: 25, Carbs: 50, Fat: 12}, nil
}

func (m *mockAIServiceForTransport) GenerateNutritionInsight(_ context.Context, _ repository.InsightPromptContext) (*repository.NutritionInsightResult, error) {
	return &repository.NutritionInsightResult{Summary: "stub insight"}, nil
}

func TestGRPCHandler_Integration(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	planRepo := &mockPlanRepoForTransport{plans: make(map[string]*aggregate.NutritionPlan)}
	historyRepo := &mockHistoryRepoForTransport{}
	foodRepo := &mockFoodRepoForTransport{items: make(map[string]*aggregate.FoodItem)}
	cacheRepo := &mockRecipeCacheRepoForTransport{}
	aiStub := &mockAIServiceForTransport{}

	tdeeCalc := service.NewTDEECalculator()
	menuGen := service.NewMenuGenerator(cacheRepo, foodRepo, aiStub)

	genPlanHdlr := command.NewGenerateDailyPlanHandler(planRepo, historyRepo, nil, tdeeCalc, menuGen)
	recalPlanHdlr := command.NewRecalibratePlanWithPantryHandler(planRepo, historyRepo, nil, menuGen)
	logMealHdlr := command.NewLogMealHandler(planRepo, historyRepo, nil, aiStub)
	createFoodItemHdlr := command.NewCreateFoodItemHandler(foodRepo)
	approveFoodItemHdlr := command.NewApproveFoodItemHandler(foodRepo)
	updateMealScheduleHdlr := command.NewUpdateMealScheduleHandler(planRepo)

	getTodayMenuHdlr := query.NewGetTodayMenuHandler(planRepo)
	getNutritionHistoryHdlr := query.NewGetNutritionHistoryHandler(historyRepo)
	getNutritionSummaryHdlr := query.NewGetNutritionSummaryHandler(planRepo, historyRepo)

	handler := grpc.NewGRPCHandler(
		genPlanHdlr, recalPlanHdlr, logMealHdlr,
		createFoodItemHdlr, approveFoodItemHdlr, updateMealScheduleHdlr,
		getTodayMenuHdlr, getNutritionHistoryHdlr, getNutritionSummaryHdlr,
		query.NewGetNutritionInsightHandler(nil),
	)

	// 1. Validation error test (Unauthenticated)
	_, err := handler.GetTodayMenu(ctx, &nutritionv1msg.GetTodayMenuRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got status code %v, want %v", status.Code(err), codes.Unauthenticated)
	}

	userCtx := middleware.WithActor(ctx, "grpc-user-1", "User")

	// 2. No menu yet: GetTodayMenu never builds one from assumed numbers.
	if _, err = handler.GetTodayMenu(userCtx, &nutritionv1msg.GetTodayMenuRequest{}); status.Code(err) != codes.NotFound {
		t.Fatalf("GetTodayMenu without a menu: got %v, want NotFound", status.Code(err))
	}

	// 2b. GenerateTodayMenu refuses an incomplete profile, then builds from a complete one.
	profiles := &switchProfiles{}
	handler.WithTodayPlan(command.NewEnsureTodayPlanHandler(profiles, nil, genPlanHdlr))
	profiles.metrics = &repository.UserBiologicalMetrics{MissingFields: []string{"height"}}
	if _, err = handler.GenerateTodayMenu(userCtx, &nutritionv1msg.GenerateTodayMenuRequest{}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("GenerateTodayMenu on an incomplete profile: got %v, want FailedPrecondition", status.Code(err))
	}
	profiles.metrics = &repository.UserBiologicalMetrics{WeightKg: 72, HeightCm: 178, Age: 29, Gender: "MALE", Goals: []string{"BUILD_MUSCLE"}, WorkoutSlots: 3}
	genResp, err := handler.GenerateTodayMenu(userCtx, &nutritionv1msg.GenerateTodayMenuRequest{})
	if err != nil {
		t.Fatalf("unexpected error GenerateTodayMenu: %v", err)
	}
	if genResp.TargetCalories <= 0 {
		t.Fatalf("got target calories %f, want > 0", genResp.TargetCalories)
	}
	menuResp, err := handler.GetTodayMenu(userCtx, &nutritionv1msg.GetTodayMenuRequest{})
	if err != nil || menuResp.TargetCalories != genResp.TargetCalories {
		t.Fatalf("GetTodayMenu after generation: %v, calories %v want %v", err, menuResp.GetTargetCalories(), genResp.TargetCalories)
	}

	// 3. CreateFoodItem
	createResp, err := handler.CreateFoodItem(ctx, &nutritionv1msg.CreateFoodItemRequest{
		Name:              "Thịt lợn",
		Category:          "PROTEIN",
		CaloriesPer_100G:  240,
		ProteinPer_100G:   26,
		IsNutifoodProduct: false,
	})
	if err != nil {
		t.Fatalf("unexpected error CreateFoodItem: %v", err)
	}
	if createResp.FoodItemId == "" {
		t.Fatalf("expected non-empty FoodItemId")
	}

	// 4. ApproveFoodItem (requires Admin)
	adminCtx := middleware.WithActor(ctx, "grpc-admin-1", "Admin")
	approveResp, err := handler.ApproveFoodItem(adminCtx, &nutritionv1msg.ApproveFoodItemRequest{
		FoodItemId: createResp.FoodItemId,
	})
	if err != nil {
		t.Fatalf("unexpected error ApproveFoodItem: %v", err)
	}
	if !approveResp.Success {
		t.Fatalf("expected approve success true")
	}

	// 5. LogMeal
	logResp, err := handler.LogMeal(userCtx, &nutritionv1msg.LogMealRequest{
		MealType: "Lunch",
		MealName: "Ức gà áp chảo",
		Calories: 450,
		Protein:  35,
		Carbs:    20,
		Fat:      10,
	})
	if err != nil {
		t.Fatalf("unexpected error LogMeal: %v", err)
	}
	if !logResp.Success {
		t.Fatalf("expected log meal success true")
	}
}

func TestGRPCHandler_GetNutritionHistory(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	planRepo := &mockPlanRepoForTransport{plans: make(map[string]*aggregate.NutritionPlan)}
	historyRepo := &mockHistoryRepoForTransport{}
	foodRepo := &mockFoodRepoForTransport{items: make(map[string]*aggregate.FoodItem)}
	cacheRepo := &mockRecipeCacheRepoForTransport{}
	aiStub := &mockAIServiceForTransport{}

	tdeeCalc := service.NewTDEECalculator()
	menuGen := service.NewMenuGenerator(cacheRepo, foodRepo, aiStub)

	handler := grpc.NewGRPCHandler(
		command.NewGenerateDailyPlanHandler(planRepo, historyRepo, nil, tdeeCalc, menuGen),
		command.NewRecalibratePlanWithPantryHandler(planRepo, historyRepo, nil, menuGen),
		command.NewLogMealHandler(planRepo, historyRepo, nil, aiStub),
		command.NewCreateFoodItemHandler(foodRepo),
		command.NewApproveFoodItemHandler(foodRepo),
		command.NewUpdateMealScheduleHandler(planRepo),
		query.NewGetTodayMenuHandler(planRepo),
		query.NewGetNutritionHistoryHandler(historyRepo),
		query.NewGetNutritionSummaryHandler(planRepo, historyRepo),
		query.NewGetNutritionInsightHandler(nil),
	)

	// Validation: unauthenticated
	_, err := handler.GetNutritionHistory(ctx, &nutritionv1msg.GetNutritionHistoryRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got status code %v, want %v", status.Code(err), codes.Unauthenticated)
	}

	userCtx := middleware.WithActor(ctx, "hist-user-1", "User")
	for _, check := range []struct {
		end  string
		code codes.Code
	}{{"2026-03-31", codes.OK}, {"2026-04-01", codes.InvalidArgument}} {
		_, err := handler.GetNutritionHistory(userCtx, &nutritionv1msg.GetNutritionHistoryRequest{
			StartDate: "2026-01-01", EndDate: check.end,
		})
		if got := status.Code(err); got != check.code {
			t.Errorf("end %s: got %v, want %v", check.end, got, check.code)
		}
	}

	// Happy path: no history yet → returns empty meals list
	resp, err := handler.GetNutritionHistory(userCtx, &nutritionv1msg.GetNutritionHistoryRequest{})
	if err != nil {
		t.Fatalf("unexpected error GetNutritionHistory: %v", err)
	}
	if resp == nil {
		t.Fatal("expected non-nil response")
	}

	// Happy path: with logged meals
	now := time.Date(2026, time.November, 30, 0, 15, 0, 123000000, time.FixedZone("UTC+7", 7*60*60))
	history := aggregate.NewMealHistory("h-1", "hist-user-1")
	history.AddMealLog(aggregate.NewMealLog("ml-1", "h-1", "hist-user-1", "Lunch", "Cơm gà", "1 dĩa", 500, 30, 60, 10, now))
	historyRepo.history = history

	resp, err = handler.GetNutritionHistory(userCtx, &nutritionv1msg.GetNutritionHistoryRequest{})
	if err != nil {
		t.Fatalf("unexpected error GetNutritionHistory with meals: %v", err)
	}
	if len(resp.GetMeals()) != 1 {
		t.Fatalf("got %d meals, want 1", len(resp.GetMeals()))
	}
	if got := resp.GetMeals()[0].GetMealName(); got != "Cơm gà" {
		t.Fatalf("got meal name %q, want %q", got, "Cơm gà")
	}
	if got := resp.GetMeals()[0].GetLoggedAt(); got != "2026-11-29T17:15:00.123Z" {
		t.Fatalf("got logged_at %q, want UTC RFC3339 instant", got)
	}

	tests := []struct {
		name string
		give *nutritionv1msg.GetNutritionHistoryRequest
		want codes.Code
	}{
		{"explicit range", &nutritionv1msg.GetNutritionHistoryRequest{StartDate: "2026-10-01", EndDate: "2026-10-31"}, codes.OK},
		{"end only", &nutritionv1msg.GetNutritionHistoryRequest{EndDate: "2026-10-31"}, codes.OK},
		{"invalid start", &nutritionv1msg.GetNutritionHistoryRequest{StartDate: "2026-02-30"}, codes.InvalidArgument},
		{"invalid end", &nutritionv1msg.GetNutritionHistoryRequest{EndDate: "31-10-2026"}, codes.InvalidArgument},
		{"reversed range", &nutritionv1msg.GetNutritionHistoryRequest{StartDate: "2026-11-01", EndDate: "2026-10-31"}, codes.InvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := handler.GetNutritionHistory(userCtx, tt.give)
			if got := status.Code(err); got != tt.want {
				t.Fatalf("got status %v, want %v", got, tt.want)
			}
			if tt.want != codes.OK {
				return
			}
			wantStart := tt.give.GetStartDate()
			if wantStart == "" {
				wantStart = "2026-10-24"
			}
			if got := historyRepo.from.Format(time.DateOnly); got != wantStart {
				t.Fatalf("got start %q, want %q", got, wantStart)
			}
			if got := historyRepo.to.Format(time.DateOnly); got != tt.give.GetEndDate() {
				t.Fatalf("got end %q, want %q", got, tt.give.GetEndDate())
			}
			if historyRepo.from.Location() != time.UTC || historyRepo.to.Location() != time.UTC {
				t.Fatal("expected UTC date bounds")
			}
		})
	}
}

func TestGRPCHandler_GetNutritionSummary(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	now := time.Now()
	planRepo := &mockPlanRepoForTransport{plans: make(map[string]*aggregate.NutritionPlan)}
	historyRepo := &mockHistoryRepoForTransport{}
	foodRepo := &mockFoodRepoForTransport{items: make(map[string]*aggregate.FoodItem)}
	cacheRepo := &mockRecipeCacheRepoForTransport{}
	aiStub := &mockAIServiceForTransport{}

	tdeeCalc := service.NewTDEECalculator()
	menuGen := service.NewMenuGenerator(cacheRepo, foodRepo, aiStub)

	handler := grpc.NewGRPCHandler(
		command.NewGenerateDailyPlanHandler(planRepo, historyRepo, nil, tdeeCalc, menuGen),
		command.NewRecalibratePlanWithPantryHandler(planRepo, historyRepo, nil, menuGen),
		command.NewLogMealHandler(planRepo, historyRepo, nil, aiStub),
		command.NewCreateFoodItemHandler(foodRepo),
		command.NewApproveFoodItemHandler(foodRepo),
		command.NewUpdateMealScheduleHandler(planRepo),
		query.NewGetTodayMenuHandler(planRepo),
		query.NewGetNutritionHistoryHandler(historyRepo),
		query.NewGetNutritionSummaryHandler(planRepo, historyRepo),
		query.NewGetNutritionInsightHandler(nil),
	)

	// Validation: unauthenticated
	_, err := handler.GetNutritionSummary(ctx, &nutritionv1msg.GetNutritionSummaryRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got status code %v, want %v", status.Code(err), codes.Unauthenticated)
	}

	userCtx := middleware.WithActor(ctx, "summary-user-1", "User")

	// Seed a plan so the summary handler can find it
	alloc, _ := vo.NewCalorieAllocation(2000, 150, 200, 66)
	plan := aggregate.NewNutritionPlan("p-summary-1", "summary-user-1", now, alloc, nil)
	_ = planRepo.Save(ctx, plan)

	// Happy path
	resp, err := handler.GetNutritionSummary(userCtx, &nutritionv1msg.GetNutritionSummaryRequest{})
	if err != nil {
		t.Fatalf("unexpected error GetNutritionSummary: %v", err)
	}
	if resp.GetTargetCalories() <= 0 {
		t.Fatalf("got target calories %f, want > 0", resp.GetTargetCalories())
	}
}

func TestGetNutritionInsight_Handler(t *testing.T) {
	ctx := context.Background()
	db := testutil.NewTestDB(t, "")
	repos := testutil.NewRepos(db)

	insightHdlr := query.NewGetNutritionInsightHandler(repos.WeeklyInsight)
	handler := grpc.NewGRPCHandler(
		nil, nil, nil, nil, nil, nil,
		nil, nil, nil,
		insightHdlr,
	)

	// 1. Validation error: unauthenticated
	_, err := handler.GetNutritionInsight(ctx, &nutritionv1msg.GetNutritionInsightRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got status code %v, want %v", status.Code(err), codes.Unauthenticated)
	}

	unknownCtx := middleware.WithActor(ctx, "unknown-user", "User")

	// 2. Not found
	_, err = handler.GetNutritionInsight(unknownCtx, &nutritionv1msg.GetNutritionInsightRequest{})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("got status code %v, want %v", status.Code(err), codes.NotFound)
	}

	// 3. Seed weekly insight
	now := time.Now()
	startDate := now.AddDate(0, 0, -6)
	seedInsight := testutil.MustNewWeeklyInsight(
		"insight-test-1",
		"insight-user-1",
		startDate,
		now,
		85,
		"Đạt mục tiêu rất tốt",
		"Luộc, hấp thanh đạm",
		[]string{"Ức gà", "Bông cải xanh"},
		[]entity.WeeklyImprovementArea{
			{
				Nutrient:    "PROTEIN",
				Action:      "INCREASE",
				DeltaAmount: 15,
				Suggestion:  "Bổ sung thêm đạm buổi sáng",
			},
		},
		&entity.WeeklyMacroSummary{
			ConsumedCalories: 14000,
			TargetCalories:   14000,
			ConsumedProtein:  800,
			TargetProtein:    850,
			ConsumedCarbs:    1200,
			TargetCarbs:      1200,
			ConsumedFat:      400,
			TargetFat:        400,
			LoggedMealsCount: 28,
			TotalMealsCount:  28,
		},
	)
	if err := repos.WeeklyInsight.Save(ctx, seedInsight); err != nil {
		t.Fatalf("failed to save seed insight: %v", err)
	}

	userCtx := middleware.WithActor(ctx, "insight-user-1", "User")

	// 4. Successful retrieval without LLM call
	resp, err := handler.GetNutritionInsight(userCtx, &nutritionv1msg.GetNutritionInsightRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.GetOverallScore() != 85 {
		t.Errorf("got overall score %d, want 85", resp.GetOverallScore())
	}
	if resp.GetPredictedCookingStyle() != "Luộc, hấp thanh đạm" {
		t.Errorf("got style %s, want Luộc, hấp thanh đạm", resp.GetPredictedCookingStyle())
	}
	if len(resp.GetImprovementAreas()) != 1 {
		t.Fatalf("got %d improvement areas, want 1", len(resp.GetImprovementAreas()))
	}
	if resp.GetImprovementAreas()[0].GetNutrient() != "PROTEIN" {
		t.Errorf("got nutrient %s, want PROTEIN", resp.GetImprovementAreas()[0].GetNutrient())
	}
	if resp.GetWeeklySummary().GetConsumedCalories() != 14000 {
		t.Errorf("got consumed calories %f, want 14000", resp.GetWeeklySummary().GetConsumedCalories())
	}
}

func TestGRPCHandler_RecalibratePlanWithPantry(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	planRepo := &mockPlanRepoForTransport{plans: make(map[string]*aggregate.NutritionPlan)}
	historyRepo := &mockHistoryRepoForTransport{}
	foodRepo := &mockFoodRepoForTransport{items: make(map[string]*aggregate.FoodItem)}
	cacheRepo := &mockRecipeCacheRepoForTransport{}
	aiStub := &mockAIServiceForTransport{}

	tdeeCalc := service.NewTDEECalculator()
	menuGen := service.NewMenuGenerator(cacheRepo, foodRepo, aiStub)

	eTom, _ := entity.NewUserAllergy("tom-id", "user-pantry-grpc", "TÔM", time.Now())
	allergyRepo := &mockUserAllergyRepoForTransport{
		allergies: map[string][]*entity.UserAllergy{
			"user-pantry-grpc": {eTom},
		},
	}

	handler := grpc.NewGRPCHandler(
		command.NewGenerateDailyPlanHandler(planRepo, historyRepo, nil, tdeeCalc, menuGen),
		command.NewRecalibratePlanWithPantryHandler(planRepo, historyRepo, nil, menuGen),
		command.NewLogMealHandler(planRepo, historyRepo, nil, aiStub),
		command.NewCreateFoodItemHandler(foodRepo),
		command.NewApproveFoodItemHandler(foodRepo),
		command.NewUpdateMealScheduleHandler(planRepo),
		query.NewGetTodayMenuHandler(planRepo),
		query.NewGetNutritionHistoryHandler(historyRepo),
		query.NewGetNutritionSummaryHandler(planRepo, historyRepo),
		query.NewGetNutritionInsightHandler(nil),
	).WithAllergyHandlers(
		query.NewGetUserAllergiesHandler(allergyRepo),
		command.NewUpdateUserAllergiesHandler(allergyRepo),
	)

	// 1. Validation: unauthenticated
	_, err := handler.RecalibratePlanWithPantry(ctx, &nutritionv1msg.RecalibratePlanWithPantryRequest{
		MealType:             "LUNCH",
		AvailableIngredients: []string{"Ức gà"},
	})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got status code %v, want %v", status.Code(err), codes.Unauthenticated)
	}

	userCtx := middleware.WithActor(ctx, "user-pantry-grpc", "User")

	// 1b. Validation: empty meal_type
	_, err = handler.RecalibratePlanWithPantry(userCtx, &nutritionv1msg.RecalibratePlanWithPantryRequest{
		MealType:             "",
		AvailableIngredients: []string{"Ức gà"},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument on empty meal_type, got code %v, err: %v", status.Code(err), err)
	}

	// 2. Setup existing plan với các bữa ăn
	now := time.Now()
	alloc, _ := vo.NewCalorieAllocation(2000, 150, 200, 66)
	optBf := aggregate.NewMealOption("opt-bf-grpc", "Bánh mì", 400, 20, 50, 10, nil, nil, false)
	mealBf := aggregate.NewDailyMeal("Breakfast", []aggregate.MealOption{optBf})
	optLunch := aggregate.NewMealOption("opt-lunch-grpc", "Cơm sườn", 700, 40, 70, 20, nil, nil, false)
	mealLunch := aggregate.NewDailyMeal("Lunch", []aggregate.MealOption{optLunch})
	existingPlan := aggregate.NewNutritionPlan("plan-pantry-grpc-1", "user-pantry-grpc", now, alloc, []aggregate.DailyMeal{mealBf, mealLunch})
	_ = planRepo.Save(ctx, existingPlan)

	// 3. Allergen conflict: user sends shrimp while having restriction on TÔM in profile
	_, err = handler.RecalibratePlanWithPantry(userCtx, &nutritionv1msg.RecalibratePlanWithPantryRequest{
		MealType:             "LUNCH",
		AvailableIngredients: []string{"Tôm sú", "Cơm trắng"},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument on allergen conflict, got code %v, err: %v", status.Code(err), err)
	}

	// 4. Happy path: user changes allergy to SEAFOOD, sends deer meat and brown rice (safe)
	eSeafood, _ := entity.NewUserAllergy("seafood-id", "user-pantry-grpc", "SEAFOOD", time.Now())
	_ = allergyRepo.SetAllergies(ctx, "user-pantry-grpc", []*entity.UserAllergy{eSeafood})
	resp, err := handler.RecalibratePlanWithPantry(userCtx, &nutritionv1msg.RecalibratePlanWithPantryRequest{
		MealType:             "LUNCH",
		AvailableIngredients: []string{"Thịt nai", "Cơm gạo lứt"},
	})
	if err != nil {
		t.Fatalf("unexpected error on safe recalibrate: %v", err)
	}
	if resp == nil {
		t.Fatal("expected non-nil response")
	}

	// 5. Invariant: Meal already logged -> FailedPrecondition
	updatedPlan, _ := planRepo.FindByUserIDAndDate(ctx, "user-pantry-grpc", now)
	lunchMeal := updatedPlan.DailyMeals()[1]
	_, _ = updatedPlan.MarkOptionLogged(lunchMeal.Options()[0].OptionID())
	_ = planRepo.Update(ctx, updatedPlan)

	_, err = handler.RecalibratePlanWithPantry(userCtx, &nutritionv1msg.RecalibratePlanWithPantryRequest{
		MealType:             "LUNCH",
		AvailableIngredients: []string{"Thịt nai"},
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition on already logged meal, got code %v, err: %v", status.Code(err), err)
	}
}

func TestGRPCHandler_RecalibratePlanWithPantry_AllergyReadFailureFailsClosed(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	planRepo := &mockPlanRepoForTransport{plans: make(map[string]*aggregate.NutritionPlan)}
	historyRepo := &mockHistoryRepoForTransport{}
	foodRepo := &mockFoodRepoForTransport{items: make(map[string]*aggregate.FoodItem)}
	cacheRepo := &mockRecipeCacheRepoForTransport{}
	aiStub := &mockAIServiceForTransport{}

	tdeeCalc := service.NewTDEECalculator()
	menuGen := service.NewMenuGenerator(cacheRepo, foodRepo, aiStub)

	allergyRepo := &mockUserAllergyRepoForTransport{
		findErr: errors.New("db connection refused"),
	}

	handler := grpc.NewGRPCHandler(
		command.NewGenerateDailyPlanHandler(planRepo, historyRepo, nil, tdeeCalc, menuGen),
		command.NewRecalibratePlanWithPantryHandler(planRepo, historyRepo, nil, menuGen),
		command.NewLogMealHandler(planRepo, historyRepo, nil, aiStub),
		command.NewCreateFoodItemHandler(foodRepo),
		command.NewApproveFoodItemHandler(foodRepo),
		command.NewUpdateMealScheduleHandler(planRepo),
		query.NewGetTodayMenuHandler(planRepo),
		query.NewGetNutritionHistoryHandler(historyRepo),
		query.NewGetNutritionSummaryHandler(planRepo, historyRepo),
		query.NewGetNutritionInsightHandler(nil),
	).WithAllergyHandlers(
		query.NewGetUserAllergiesHandler(allergyRepo),
		command.NewUpdateUserAllergiesHandler(allergyRepo),
	)

	now := time.Now()
	alloc, _ := vo.NewCalorieAllocation(2000, 150, 200, 66)
	optLunch := aggregate.NewMealOption("opt-lunch-orig", "Cơm sườn", 700, 40, 70, 20, nil, nil, false)
	mealLunch := aggregate.NewDailyMeal("Lunch", []aggregate.MealOption{optLunch})
	existingPlan := aggregate.NewNutritionPlan("plan-fail-closed", "user-fail-closed", now, alloc, []aggregate.DailyMeal{mealLunch})
	_ = planRepo.Save(ctx, existingPlan)

	userCtx := middleware.WithActor(ctx, "user-fail-closed", "User")
	resp, err := handler.RecalibratePlanWithPantry(userCtx, &nutritionv1msg.RecalibratePlanWithPantryRequest{
		MealType:             "LUNCH",
		AvailableIngredients: []string{"Tôm sú", "Cơm trắng"},
	})
	if resp != nil {
		t.Fatalf("got response %v, want nil", resp)
	}
	if status.Code(err) != codes.Internal {
		t.Fatalf("got status code %v, want %v (err: %v)", status.Code(err), codes.Internal, err)
	}

	savedPlan, _ := planRepo.FindByUserIDAndDate(ctx, "user-fail-closed", now)
	if got := savedPlan.DailyMeals()[0].Options()[0].MealName(); got != "Cơm sườn" {
		t.Fatalf("got lunch meal %q, want %q (plan must remain unchanged)", got, "Cơm sườn")
	}
}

func TestGRPCHandler_UserAllergiesCRUD(t *testing.T) {
	ctx := context.Background()
	allergyRepo := &mockUserAllergyRepoForTransport{
		allergies: make(map[string][]*entity.UserAllergy),
	}

	handler := grpc.NewGRPCHandler(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	).WithAllergyHandlers(
		query.NewGetUserAllergiesHandler(allergyRepo),
		command.NewUpdateUserAllergiesHandler(allergyRepo),
	)

	userID := "test-allergy-user"
	ctx = middleware.WithActor(ctx, userID, "User")

	// 1. Initial Get should be empty
	getResp, err := handler.GetUserAllergies(ctx, &nutritionv1msg.GetUserAllergiesRequest{})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(getResp.GetAllergies()) != 0 {
		t.Fatalf("expected 0 allergies, got %d", len(getResp.GetAllergies()))
	}

	// 2. Update allergies (Set) with deduplication & normalization
	updResp, err := handler.UpdateUserAllergies(ctx, &nutritionv1msg.UpdateUserAllergiesRequest{
		Allergies: []string{"dairy", "SEAFOOD", " dairy ", "  peanut  "},
	})
	if err != nil {
		t.Fatalf("expected no error on Update, got %v", err)
	}
	if len(updResp.GetAllergies()) != 3 {
		t.Fatalf("expected 3 deduplicated allergies, got %v", updResp.GetAllergies())
	}

	// 3. Get allergies again to verify updated state
	getResp2, err := handler.GetUserAllergies(ctx, &nutritionv1msg.GetUserAllergiesRequest{})
	if err != nil {
		t.Fatalf("expected no error on Get, got %v", err)
	}
	if len(getResp2.GetAllergies()) != 3 {
		t.Fatalf("expected 3 allergies, got %d", len(getResp2.GetAllergies()))
	}

	// 4. Update with empty list (clearing all allergies)
	updResp2, err := handler.UpdateUserAllergies(ctx, &nutritionv1msg.UpdateUserAllergiesRequest{
		Allergies: []string{},
	})
	if err != nil {
		t.Fatalf("expected no error on clear, got %v", err)
	}
	if len(updResp2.GetAllergies()) != 0 {
		t.Fatalf("expected 0 allergies after clear, got %v", updResp2.GetAllergies())
	}

	// 5. Unauthenticated request should return codes.Unauthenticated
	unauthCtx := context.Background()
	_, err = handler.GetUserAllergies(unauthCtx, &nutritionv1msg.GetUserAllergiesRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected Unauthenticated, got %v", err)
	}

	// 6. Test extracting user_id directly from authenticated context (injected by internal auth interceptor)
	authCtx := middleware.WithActor(context.Background(), "gateway-user-123", "User")
	getRespMD, err := handler.GetUserAllergies(authCtx, &nutritionv1msg.GetUserAllergiesRequest{})
	if err != nil {
		t.Fatalf("expected no error when reading from gateway metadata header, got %v", err)
	}
	if len(getRespMD.GetAllergies()) != 0 {
		t.Fatalf("expected 0 allergies for new gateway user, got %d", len(getRespMD.GetAllergies()))
	}
}

func TestGRPCHandler_ApproveFoodItem_AdminAuth(t *testing.T) {
	t.Parallel()

	type give struct {
		ctx        context.Context
		foodItemID string
	}

	tests := []struct {
		name string
		give give
		want codes.Code
	}{
		{
			name: "unauthenticated",
			give: give{
				ctx:        context.Background(),
				foodItemID: "food-1",
			},
			want: codes.Unauthenticated,
		},
		{
			name: "guest rejected",
			give: give{
				ctx:        middleware.WithActor(context.Background(), "guest", "anonymous"),
				foodItemID: "food-1",
			},
			want: codes.Unauthenticated,
		},
		{
			name: "regular user forbidden",
			give: give{
				ctx:        middleware.WithActor(context.Background(), "user-1", "User"),
				foodItemID: "food-1",
			},
			want: codes.PermissionDenied,
		},
		{
			name: "coach forbidden",
			give: give{
				ctx:        middleware.WithActor(context.Background(), "coach-1", "Coach"),
				foodItemID: "food-1",
			},
			want: codes.PermissionDenied,
		},
		{
			name: "admin empty food_item_id",
			give: give{
				ctx:        middleware.WithActor(context.Background(), "admin-1", "Admin"),
				foodItemID: "",
			},
			want: codes.InvalidArgument,
		},
		{
			name: "admin approves successfully",
			give: give{
				ctx:        middleware.WithActor(context.Background(), "admin-1", "Admin"),
				foodItemID: "food-1",
			},
			want: codes.OK,
		},
		{
			name: "lowercase admin approves successfully",
			give: give{
				ctx:        middleware.WithActor(context.Background(), "admin-2", "admin"),
				foodItemID: "food-1",
			},
			want: codes.OK,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			foodRepo := &mockFoodRepoForTransport{items: make(map[string]*aggregate.FoodItem)}
			item, err := aggregate.NewFoodItem(
				"food-1", "Ức gà", "PROTEIN", 165, 31, 0, 3.6,
				nil, "", "", false, 13000, "BUDGET",
			)
			if err != nil {
				t.Fatalf("new food item: %v", err)
			}
			if err := item.SubmitForApproval(); err != nil {
				t.Fatalf("submit for approval: %v", err)
			}
			_ = foodRepo.Save(context.Background(), item)

			handler := grpc.NewGRPCHandler(
				nil, nil, nil,
				command.NewCreateFoodItemHandler(foodRepo),
				command.NewApproveFoodItemHandler(foodRepo),
				nil, nil, nil, nil, nil,
			)

			resp, err := handler.ApproveFoodItem(tt.give.ctx, &nutritionv1msg.ApproveFoodItemRequest{
				FoodItemId: tt.give.foodItemID,
			})
			if got := status.Code(err); got != tt.want {
				t.Fatalf("got status code %v, want %v (err=%v)", got, tt.want, err)
			}
			if tt.want == codes.OK {
				if !resp.GetSuccess() {
					t.Errorf("got success %v, want true", resp.GetSuccess())
				}
				if got, want := resp.GetStatus(), "Active"; got != want {
					t.Errorf("got status %q, want %q", got, want)
				}
			}
		})
	}
}

type switchProfiles struct {
	metrics *repository.UserBiologicalMetrics
}

func (s *switchProfiles) GetBiologicalMetrics(context.Context, string) (*repository.UserBiologicalMetrics, error) {
	return s.metrics, nil
}
