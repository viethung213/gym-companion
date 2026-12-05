package service

import (
	"context"
	"fmt"
)

// recentSessionsCompared is how many completed sessions the current one is compared with.
const recentSessionsCompared = 5

// SessionVolumeHistoryProvider defines the port for fetching recent session volumes.
type SessionVolumeHistoryProvider interface {
	// GetRecentSessionVolumes returns the total volume of the user's latest
	// completed sessions, newest first.
	GetRecentSessionVolumes(ctx context.Context, userID string, limit int) ([]float32, error)
}

// TrainingLoadGuard checks if training load exceeds safe thresholds.
type TrainingLoadGuard struct {
	historyProvider SessionVolumeHistoryProvider
}

// NewTrainingLoadGuard constructs a new TrainingLoadGuard instance.
func NewTrainingLoadGuard(provider SessionVolumeHistoryProvider) *TrainingLoadGuard {
	return &TrainingLoadGuard{
		historyProvider: provider,
	}
}

// IsOverloaded returns true if currentVolume > 250% of the average of the
// user's recent completed sessions.
func (g *TrainingLoadGuard) IsOverloaded(
	ctx context.Context,
	userID string,
	currentVolume float32,
) (isOverloaded bool, avgVol float32, err error) {
	if g.historyProvider == nil {
		return false, 0, nil
	}

	recentVolumes, fetchErr := g.historyProvider.GetRecentSessionVolumes(ctx, userID, recentSessionsCompared)
	if fetchErr != nil {
		return false, 0, fmt.Errorf("fetch recent volume history: %w", fetchErr)
	}

	if len(recentVolumes) == 0 {
		return false, 0, nil
	}

	var sum float32
	for _, v := range recentVolumes {
		sum += v
	}

	avgVolume := sum / float32(len(recentVolumes))
	if avgVolume > 0 && currentVolume > (avgVolume*2.5) {
		return true, avgVolume, nil
	}

	return false, avgVolume, nil
}
