package port

import "time"

type CompletedActivity struct {
	SessionID        string
	CompletedAt      time.Time
	TotalSets        int32
	TotalVolumeKg    float64
	AverageFormScore *float32
}
