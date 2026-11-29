// Package event contains value-object domain events emitted by the Coaching
// aggregate. Each event carries an EventName() matching the CloudEvent type
// used across the platform.
package event

import "time"

// Event is the marker interface all coaching domain events satisfy.
type Event interface {
	EventName() string
}

// RoadmapInitiated is published after a fresh 4-week roadmap is stored.
type RoadmapInitiated struct {
	RoadmapID   string    `json:"roadmapId"`
	UserID      string    `json:"userId"`
	InitiatedAt time.Time `json:"initiatedAt"`
	// GenerationID is the generation that built it; empty for a rolled-over block.
	GenerationID string `json:"generationId"`
}

// EventName returns the CloudEvent type identifier.
func (e *RoadmapInitiated) EventName() string {
	return "contracts.core.coaching.v1.event.RoadmapInitiated"
}

// RoadmapGenerationFailed is published when a roadmap generation ends without
// a roadmap. A cancelled generation publishes nothing.
type RoadmapGenerationFailed struct {
	GenerationID string    `json:"generationId"`
	UserID       string    `json:"userId"`
	Reason       string    `json:"reason"`
	FailedAt     time.Time `json:"failedAt"`
}

// EventName returns the CloudEvent type identifier.
func (e *RoadmapGenerationFailed) EventName() string {
	return "contracts.core.coaching.v1.event.RoadmapGenerationFailed"
}

// RoadmapAdjusted is published after a roadmap mutation (Regenerate, adaptive
// cycle, signal handling, injury recovery).
type RoadmapAdjusted struct {
	RoadmapID  string    `json:"roadmapId"`
	UserID     string    `json:"userId"`
	Reason     string    `json:"reason"`
	AdjustedAt time.Time `json:"adjustedAt"`
}

// EventName returns the CloudEvent type identifier.
func (e *RoadmapAdjusted) EventName() string {
	return "contracts.core.coaching.v1.event.RoadmapAdjusted"
}

// SessionPlanExecuted is published after a SessionPlan transitions to COMPLETED
// and SCR / ΔRPE have been computed.
type SessionPlanExecuted struct {
	SessionPlanID   string    `json:"sessionPlanId"`
	RoadmapID       string    `json:"roadmapId"`
	UserID          string    `json:"userId"`
	ExecutedAt      time.Time `json:"executedAt"`
	SessionSCR      float32   `json:"sessionScr"`
	SessionDeltaRPE float32   `json:"sessionDeltaRpe"`
	// EffortReported is false when no RPE was reported; SessionDeltaRPE is
	// then unmeasured rather than on target.
	EffortReported bool `json:"effortReported"`
}

// EventName returns the CloudEvent type identifier.
func (e *SessionPlanExecuted) EventName() string {
	return "contracts.core.coaching.v1.event.SessionPlanExecuted"
}

// UpcomingWorkoutReminder is published 60 minutes before a scheduled workout session.
type UpcomingWorkoutReminder struct {
	EventID             string `json:"eventId,omitempty"`
	UserID              string `json:"userId"`
	WorkoutName         string `json:"workoutName"`
	ScheduledTime       string `json:"scheduledTime"`
	RemindBeforeMinutes int32  `json:"remindBeforeMinutes"`
	Title               string `json:"title,omitempty"`
	Body                string `json:"body,omitempty"`
}

// EventName returns the CloudEvent type identifier.
func (e *UpcomingWorkoutReminder) EventName() string {
	return "contracts.core.coaching.v1.event.UpcomingWorkoutReminder"
}

// CheckInProposed is published when the coach proposes a check-in to the athlete.
type CheckInProposed struct {
	CheckInID  string    `json:"checkInId"`
	UserID     string    `json:"userId"`
	Kind       string    `json:"kind"`
	ProposedAt time.Time `json:"proposedAt"`
}

// EventName returns the CloudEvent type identifier.
func (e *CheckInProposed) EventName() string {
	return "contracts.core.coaching.v1.event.CheckInProposed"
}
