package query

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
)

const trainingStatsTimeZone = "Asia/Ho_Chi_Minh"

type TrainingStatsWindow struct {
	Start     time.Time
	End       time.Time
	RangeDays int
}

type TrainingExerciseStats struct {
	ExerciseID   string `json:"exerciseId"`
	WorkoutCount int64  `json:"workoutCount"`
}

type TrainingDayStats struct {
	Date       string `json:"date"`
	Completed  int64  `json:"completed"`
	Aborted    int64  `json:"aborted"`
	Anomalous  int64  `json:"anomalous"`
	InProgress int64  `json:"inProgress"`
}

type TrainingStats struct {
	TopExercises []TrainingExerciseStats `json:"topExercises"`
	Days         []TrainingDayStats      `json:"days"`
	GeneratedAt  time.Time               `json:"generatedAt"`
}

type TrainingStatsReader interface {
	ReadTrainingStats(context.Context, TrainingStatsWindow) (TrainingStats, error)
}

type GetTrainingStatsQueryHandler struct {
	reader TrainingStatsReader
	zone   *time.Location
}

func NewGetTrainingStatsQueryHandler(reader TrainingStatsReader) (*GetTrainingStatsQueryHandler, error) {
	zone, err := time.LoadLocation(trainingStatsTimeZone)
	if err != nil {
		return nil, fmt.Errorf("load training stats time zone: %w", err)
	}
	return &GetTrainingStatsQueryHandler{reader: reader, zone: zone}, nil
}

func (h *GetTrainingStatsQueryHandler) Handle(ctx context.Context, rangeDays int) (TrainingStats, error) {
	window, err := trainingStatsWindow(time.Now(), rangeDays, h.zone)
	if err != nil {
		return TrainingStats{}, err
	}
	return h.reader.ReadTrainingStats(ctx, window)
}

func trainingStatsWindow(now time.Time, rangeDays int, zone *time.Location) (TrainingStatsWindow, error) {
	if rangeDays != 7 && rangeDays != 30 {
		return TrainingStatsWindow{}, fmt.Errorf("%w: range_days must be 7 or 30", apperror.ErrInvalidInput)
	}
	year, month, day := now.In(zone).Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, zone)
	return TrainingStatsWindow{
		Start:     today.AddDate(0, 0, 1-rangeDays),
		End:       today.AddDate(0, 0, 1),
		RangeDays: rangeDays,
	}, nil
}
