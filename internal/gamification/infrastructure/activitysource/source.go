package activitysource

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/service"
	nutritionmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/nutrition/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/nutrition/v1/service/nutritionv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	workoutport "github.com/viethung213/gym-companion/internal/workout_execution/application/port"
)

type WorkoutLookup func(context.Context, string, time.Time, time.Time) ([]workoutport.CompletedActivity, error)

type Source struct {
	workouts  WorkoutLookup
	nutrition nutritionv1serviceconnect.NutritionServiceClient
	secret    string
}

var _ service.StreakDaySource = (*Source)(nil)

func New(workouts WorkoutLookup, gatewayURL, secret string) *Source {
	transport := connecthttp.NewTransport(&http.Client{Timeout: 4 * time.Second}, gatewayURL)
	return &Source{
		workouts: workouts, secret: secret,
		nutrition: nutritionv1serviceconnect.NewNutritionServiceClient(connect.NewClient(transport)),
	}
}

func (s *Source) Activities(ctx context.Context, userID string, start, end time.Time) ([]service.PendingActivity, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	workouts, err := s.workouts(ctx, userID, start, end)
	if err != nil {
		return nil, err
	}
	result := make([]service.PendingActivity, 0, len(workouts))
	for _, workout := range workouts {
		at := workout.CompletedAt.UTC()
		result = append(result, service.PendingWorkout(&command.ProcessWorkoutXpCommand{
			UserID: userID, SessionID: workout.SessionID, ActivityDate: at.Format(time.DateOnly),
			CompletedAt: at, TotalSets: workout.TotalSets, TotalVolumeKg: workout.TotalVolumeKg,
			AverageFormScore: workout.AverageFormScore,
		}))
	}
	token, err := internaltoken.Generate(userID, "User", "streak-reconciliation", time.Minute, s.secret)
	if err != nil {
		return nil, fmt.Errorf("sign nutrition history request: %w", err)
	}
	ctx, call := connect.NewClientContext(ctx)
	call.RequestHeader().Set(middleware.HeaderInternalToken, token)
	date := start.UTC().Format(time.DateOnly)
	resp, err := s.nutrition.GetNutritionHistory(ctx, &nutritionmsg.GetNutritionHistoryRequest{
		StartDate: date, EndDate: date,
	})
	if err != nil {
		if len(result) > 0 {
			return result, nil
		}
		return nil, fmt.Errorf("verify nutrition history: %w", err)
	}
	for _, meal := range resp.GetMeals() {
		at, err := time.Parse(time.RFC3339Nano, meal.GetLoggedAt())
		if err != nil {
			return nil, fmt.Errorf("parse nutrition history time: %w", err)
		}
		if !at.Before(start) && at.Before(end) {
			if meal.GetMealLogId() == "" {
				return nil, fmt.Errorf("nutrition history has no meal id for %s", date)
			}
			result = append(result, service.PendingNutrition(meal.GetMealLogId(), &command.ProcessNutritionActivityCommand{
				UserID: userID, ActivityDate: at.UTC().Format(time.DateOnly), RecordedAt: at.UTC(),
			}))
		}
	}
	return result, nil
}
