package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/nutrition/application/command"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/vo"
)

type logMealTxCtxKey struct{}

type stubTxManager struct {
	calls int
}

func (s *stubTxManager) WithTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	s.calls++
	return fn(context.WithValue(ctx, logMealTxCtxKey{}, true))
}

type spyLogMealPlanRepo struct {
	plan          *aggregate.NutritionPlan
	findErr       error
	updateErr     error
	findSawTx     bool
	updateSawTx   bool
	updateCallCnt int
}

func (s *spyLogMealPlanRepo) FindByUserIDAndDate(ctx context.Context, _ string, _ time.Time) (*aggregate.NutritionPlan, error) {
	s.findSawTx, _ = ctx.Value(logMealTxCtxKey{}).(bool)
	if s.findErr != nil {
		return nil, s.findErr
	}
	return s.plan, nil
}

func (s *spyLogMealPlanRepo) FindByUserIDAndDates(_ context.Context, _ string, _ []time.Time) ([]*aggregate.NutritionPlan, error) {
	return nil, nil
}

func (s *spyLogMealPlanRepo) Save(_ context.Context, plan *aggregate.NutritionPlan) error {
	s.plan = plan
	return nil
}

func (s *spyLogMealPlanRepo) Update(ctx context.Context, plan *aggregate.NutritionPlan) error {
	s.updateSawTx, _ = ctx.Value(logMealTxCtxKey{}).(bool)
	s.updateCallCnt++
	if s.updateErr != nil {
		return s.updateErr
	}
	s.plan = plan
	return nil
}

func (s *spyLogMealPlanRepo) FindActiveUserIDs(_ context.Context, _ int) ([]string, error) {
	return nil, nil
}

func (s *spyLogMealPlanRepo) FindPlansForDate(_ context.Context, _ time.Time) ([]*aggregate.NutritionPlan, error) {
	return nil, nil
}

func (s *spyLogMealPlanRepo) GetUserMealSchedules(_ context.Context, _ string) (map[string]string, error) {
	return nil, nil
}

func (s *spyLogMealPlanRepo) SaveUserMealSchedules(_ context.Context, _ string, _ map[string]string) error {
	return nil
}

var (
	_ repository.NutritionPlanRepository = (*spyLogMealPlanRepo)(nil)
	_ repository.MealHistoryRepository   = (*spyLogMealHistoryRepo)(nil)
)

type spyLogMealHistoryRepo struct {
	history     *aggregate.MealHistory
	findErr     error
	saveErr     error
	findSawTx   bool
	saveSawTx   bool
	saveCallCnt int
}

func (s *spyLogMealHistoryRepo) FindByUserID(ctx context.Context, _ string) (*aggregate.MealHistory, error) {
	s.findSawTx, _ = ctx.Value(logMealTxCtxKey{}).(bool)
	if s.findErr != nil {
		return nil, s.findErr
	}
	return s.history, nil
}

func (s *spyLogMealHistoryRepo) FindByUserIDAndDateRange(_ context.Context, _ string, _, _ time.Time) (*aggregate.MealHistory, error) {
	return nil, nil
}

func (s *spyLogMealHistoryRepo) Save(ctx context.Context, history *aggregate.MealHistory) error {
	s.saveSawTx, _ = ctx.Value(logMealTxCtxKey{}).(bool)
	s.saveCallCnt++
	if s.saveErr != nil {
		return s.saveErr
	}
	s.history = history
	return nil
}

type spyLogMealAIService struct {
	mockAIService
	estimateSawTx bool
}

func (s *spyLogMealAIService) EstimateNutrient(ctx context.Context, mealName, portion string) (*repository.EstimatedNutrientResult, error) {
	s.estimateSawTx, _ = ctx.Value(logMealTxCtxKey{}).(bool)
	return s.mockAIService.EstimateNutrient(ctx, mealName, portion)
}

func TestLogMealHandler_HandleManualAndPlanned(t *testing.T) {
	t.Parallel()

	planRepo := &mockPlanRepo{plans: make(map[string]*aggregate.NutritionPlan)}
	historyRepo := &mockHistoryRepo{}
	aiStub := &mockAIService{}

	alloc, _ := vo.NewCalorieAllocation(2000, 150, 200, 66)
	opt := aggregate.NewMealOption("opt-log-1", "Ức gà áp chảo", 450, 35, 20, 10, nil, nil, false)
	meal := aggregate.NewDailyMeal("Lunch", []aggregate.MealOption{opt})
	now := time.Now()
	plan := aggregate.NewNutritionPlan("plan-log-1", "user-log", now, alloc, []aggregate.DailyMeal{meal})
	_ = planRepo.Save(context.Background(), plan)

	handler := command.NewLogMealHandler(planRepo, historyRepo, nil, aiStub)

	// 1. Log planned option
	cmdPlanned := command.LogMealCommand{
		UserID:          "user-log",
		PlanDate:        now,
		PlannedOptionID: "opt-log-1",
		MealType:        "Lunch",
	}

	logged, err := handler.Handle(context.Background(), cmdPlanned)
	if err != nil {
		t.Fatalf("unexpected error logging planned meal: %v", err)
	}
	if got := logged.MealName(); got != "Ức gà áp chảo" {
		t.Fatalf("got meal name %q, want %q", got, "Ức gà áp chảo")
	}

	// 2. Log manual meal requiring AI estimation
	cmdManual := command.LogMealCommand{
		UserID:   "user-log",
		PlanDate: now,
		MealType: "Snack",
		MealName: "Bánh chuối nướng",
		Portion:  "1 cái",
	}

	loggedManual, err := handler.Handle(context.Background(), cmdManual)
	if err != nil {
		t.Fatalf("unexpected error logging manual meal: %v", err)
	}
	if got := loggedManual.Calories(); got != 450 {
		t.Fatalf("got calories %f, want 450", got)
	}
}

func TestLogMealHandler_DoesNotSwallowErrorsAndRunsReadModifyWriteInTx(t *testing.T) {
	t.Parallel()

	now := time.Now()
	alloc, _ := vo.NewCalorieAllocation(2000, 150, 200, 66)

	t.Run("planned option with plan DB error returns error instead of 0-kcal log", func(t *testing.T) {
		t.Parallel()
		dbErr := errors.New("plan db down")
		planRepo := &spyLogMealPlanRepo{findErr: dbErr}
		histRepo := &spyLogMealHistoryRepo{}
		txMgr := &stubTxManager{}
		h := command.NewLogMealHandler(planRepo, histRepo, nil, nil, txMgr)

		_, err := h.Handle(context.Background(), command.LogMealCommand{
			UserID:          "u1",
			PlanDate:        now,
			PlannedOptionID: "opt-1",
			MealType:        "Lunch",
		})
		if !errors.Is(err, dbErr) {
			t.Fatalf("got err %v, want %v", err, dbErr)
		}
		if histRepo.saveCallCnt != 0 {
			t.Fatalf("got %d history saves, want 0", histRepo.saveCallCnt)
		}
	})

	t.Run("planned option missing plan returns ErrMealOptionNotFound", func(t *testing.T) {
		t.Parallel()
		planRepo := &spyLogMealPlanRepo{plan: nil}
		histRepo := &spyLogMealHistoryRepo{}
		h := command.NewLogMealHandler(planRepo, histRepo, nil, nil, &stubTxManager{})

		_, err := h.Handle(context.Background(), command.LogMealCommand{
			UserID:          "u1",
			PlanDate:        now,
			PlannedOptionID: "opt-missing",
			MealType:        "Lunch",
		})
		if !errors.Is(err, aggregate.ErrMealOptionNotFound) {
			t.Fatalf("got err %v, want %v", err, aggregate.ErrMealOptionNotFound)
		}
		if histRepo.saveCallCnt != 0 {
			t.Fatalf("got %d history saves, want 0", histRepo.saveCallCnt)
		}
	})

	t.Run("planned option already logged returns ErrPlanAlreadyLogged", func(t *testing.T) {
		t.Parallel()
		opt := aggregate.ReconstructMealOption("opt-logged", "Ức gà", 400, 40, 20, 10, nil, nil /* isLogged = */, true /* isNutiFoodProduct = */, false)
		plan := aggregate.NewNutritionPlan("p1", "u1", now, alloc, []aggregate.DailyMeal{
			aggregate.NewDailyMeal("Lunch", []aggregate.MealOption{opt}),
		})
		planRepo := &spyLogMealPlanRepo{plan: plan}
		histRepo := &spyLogMealHistoryRepo{}
		h := command.NewLogMealHandler(planRepo, histRepo, nil, nil, &stubTxManager{})

		_, err := h.Handle(context.Background(), command.LogMealCommand{
			UserID:          "u1",
			PlanDate:        now,
			PlannedOptionID: "opt-logged",
			MealType:        "Lunch",
		})
		if !errors.Is(err, aggregate.ErrPlanAlreadyLogged) {
			t.Fatalf("got err %v, want %v", err, aggregate.ErrPlanAlreadyLogged)
		}
		if histRepo.saveCallCnt != 0 {
			t.Fatalf("got %d history saves, want 0", histRepo.saveCallCnt)
		}
	})

	t.Run("history FindByUserID error returns error instead of creating new history", func(t *testing.T) {
		t.Parallel()
		dbErr := errors.New("history db timeout")
		planRepo := &spyLogMealPlanRepo{}
		histRepo := &spyLogMealHistoryRepo{findErr: dbErr}
		h := command.NewLogMealHandler(planRepo, histRepo, nil, nil, &stubTxManager{})

		_, err := h.Handle(context.Background(), command.LogMealCommand{
			UserID:   "u1",
			PlanDate: now,
			MealType: "Snack",
			MealName: "Sữa chua",
			Calories: 150,
		})
		if !errors.Is(err, dbErr) {
			t.Fatalf("got err %v, want %v", err, dbErr)
		}
		if histRepo.saveCallCnt != 0 {
			t.Fatalf("got %d history saves, want 0", histRepo.saveCallCnt)
		}
	})

	t.Run("planned read-modify-write executes inside transaction while AI stays outside", func(t *testing.T) {
		t.Parallel()
		opt := aggregate.NewMealOption("opt-tx", "Cơm gà", 500, 40, 50, 12, nil, nil, false)
		plan := aggregate.NewNutritionPlan("p-tx", "u-tx", now, alloc, []aggregate.DailyMeal{
			aggregate.NewDailyMeal("Lunch", []aggregate.MealOption{opt}),
		})
		planRepo := &spyLogMealPlanRepo{plan: plan}
		histRepo := &spyLogMealHistoryRepo{}
		txMgr := &stubTxManager{}
		h := command.NewLogMealHandler(planRepo, histRepo, nil, nil, txMgr)

		_, err := h.Handle(context.Background(), command.LogMealCommand{
			UserID:          "u-tx",
			PlanDate:        now,
			PlannedOptionID: "opt-tx",
			MealType:        "Lunch",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !planRepo.findSawTx || !planRepo.updateSawTx || !histRepo.findSawTx || !histRepo.saveSawTx {
			t.Fatalf(
				"got tx visibility planFind=%v planUpdate=%v histFind=%v histSave=%v, want all true",
				planRepo.findSawTx, planRepo.updateSawTx, histRepo.findSawTx, histRepo.saveSawTx,
			)
		}

		aiSpy := &spyLogMealAIService{}
		histRepo2 := &spyLogMealHistoryRepo{}
		hManual := command.NewLogMealHandler(planRepo, histRepo2, nil, aiSpy, &stubTxManager{})
		if _, err := hManual.Handle(context.Background(), command.LogMealCommand{
			UserID:   "u-tx",
			PlanDate: now,
			MealType: "Snack",
			MealName: "Bánh mì",
			Portion:  "1 ổ",
		}); err != nil {
			t.Fatalf("unexpected manual log error: %v", err)
		}
		if aiSpy.estimateSawTx {
			t.Fatal("got AI EstimateNutrient inside tx, want outside tx")
		}
		if !histRepo2.findSawTx || !histRepo2.saveSawTx {
			t.Fatalf("got manual histFind=%v histSave=%v, want both true", histRepo2.findSawTx, histRepo2.saveSawTx)
		}
	})
}
