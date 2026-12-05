package command

import "time"

type ProcessNutritionActivityCommand struct {
	UserID       string    `json:"UserID"`
	ActivityDate string    `json:"ActivityDate"`
	RecordedAt   time.Time `json:"RecordedAt"`
}
