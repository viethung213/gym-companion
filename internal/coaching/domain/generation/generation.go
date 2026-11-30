// Package generation models one background request to build an athlete's
// roadmap: queued, run by a dispatcher, then finished one way or another.
package generation

import (
	"errors"
	"time"
)

// Status is where a generation is in its life.
type Status string

// Trigger says what asked for the generation.
type Trigger string

const (
	StatusQueued    Status = "QUEUED"
	StatusRunning   Status = "RUNNING"
	StatusSucceeded Status = "SUCCEEDED"
	StatusFailed    Status = "FAILED"
	StatusCancelled Status = "CANCELLED"

	// TriggerUser is the athlete asking (a button, the end of onboarding).
	TriggerUser Trigger = "USER"
	// TriggerProfileReady is the profile becoming ready for a roadmap.
	TriggerProfileReady Trigger = "PROFILE_READY"
	// TriggerBlockEnded is a block ending with no successor planned.
	TriggerBlockEnded Trigger = "BLOCK_ENDED"
)

const (
	// StaleAfter is how long a RUNNING generation may last before it counts as
	// dead: the 5-minute model timeout plus a minute of saving.
	StaleAfter = 6 * time.Minute
	// MaxAttempts caps the runs of one generation the model rate-limited.
	MaxAttempts = 5

	firstRetryDelay = 30 * time.Second
	jitterShare     = 0.2
)

// Reasons recorded on a failed generation.
const (
	ReasonProfileIncomplete = "profile_incomplete"
	ReasonRateLimited       = "rate_limited"
	ReasonTimedOut          = "timed_out"
	ReasonGenerationFailed  = "generation_failed"
	ReasonProfileChanged    = "profile_changed"
)

var (
	// ErrProfileIncomplete means the profile lacks what a roadmap needs.
	ErrProfileIncomplete = errors.New("profile is not ready for a roadmap")
	// ErrNotFound means the athlete has no such generation.
	ErrNotFound = errors.New("roadmap generation not found")
	// ErrDuplicateEvent means the event that asked for it already did once.
	ErrDuplicateEvent = errors.New("event already requested a generation")
)

// Finished reports whether the generation will not run again.
func (s Status) Finished() bool {
	return s == StatusSucceeded || s == StatusFailed || s == StatusCancelled
}

// Generation is one request to build a roadmap.
type Generation struct {
	ID                   string
	UserID               string
	Status               Status
	Trigger              Trigger
	SourceEventID        string // the event that asked for it; empty when the athlete did
	Error                string
	RoadmapID            string
	Attempts             int
	PendingProfileChange bool
	CreatedAt            time.Time
	NextRunAt            time.Time
	StartedAt            *time.Time
	FinishedAt           *time.Time
}

// RetryDelay is how long a rate-limited generation waits before its next run:
// 30 s doubling per attempt, spread by jitter in [-1, 1] over ±20 %.
func RetryDelay(attempts int, jitter float64) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	jitter = max(-1, min(1, jitter))
	base := firstRetryDelay << (attempts - 1)
	return time.Duration(float64(base) * (1 + jitter*jitterShare))
}
