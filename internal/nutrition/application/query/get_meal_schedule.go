package query

import (
	"context"
	"fmt"

	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
)

type GetMealScheduleHandler struct {
	planRepo repository.NutritionPlanRepository
}

func NewGetMealScheduleHandler(planRepo repository.NutritionPlanRepository) *GetMealScheduleHandler {
	return &GetMealScheduleHandler{planRepo: planRepo}
}

func (h *GetMealScheduleHandler) Handle(ctx context.Context, userID string) (map[string]string, error) {
	schedule, err := h.planRepo.GetUserMealSchedules(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get meal schedule: %w", err)
	}
	return schedule, nil
}
