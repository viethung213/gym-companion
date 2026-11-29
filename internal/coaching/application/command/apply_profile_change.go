package command

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// planFields are the profile fields a roadmap is built from: a change to any
// of them regenerates the schedule. Weight, measurements, coach style and the
// rest only reach the next plan.
var planFields = []string{"goals", "experience_level", "workout_times", "equipment", "muscle_groups"}

// ApplyProfileChangeCommand carries one profile change (ProfileUpdated or an injury event).
type ApplyProfileChangeCommand struct {
	UserID        string
	Reason        string // "profile_updated", "injury_reported", "injury_recovered"
	ChangedAt     time.Time
	ChangedFields []string // profile_updated only
}

type scheduleRegeneration interface {
	Handle(ctx context.Context, cmd RegenerateScheduleCommand) (*RegenerateScheduleResult, error)
}

// ApplyProfileChangeHandler decides what a profile change does to the roadmap:
// nothing, a note on the generation running now, or a regeneration.
type ApplyProfileChangeHandler struct {
	queue      port.GenerationQueue
	regenerate scheduleRegeneration
}

// NewApplyProfileChangeHandler wires the handler.
func NewApplyProfileChangeHandler(queue port.GenerationQueue, regenerate scheduleRegeneration) *ApplyProfileChangeHandler {
	return &ApplyProfileChangeHandler{queue: queue, regenerate: regenerate}
}

// Handle applies the change; an athlete without a roadmap has nothing to regenerate.
//
//nolint:gocritic // command passed by value like the other command handlers
func (h *ApplyProfileChangeHandler) Handle(ctx context.Context, cmd ApplyProfileChangeCommand) error {
	if cmd.Reason == profileChangeReason && !touchesPlan(cmd.ChangedFields) {
		return nil
	}
	if h.queue != nil {
		marked, err := h.queue.MarkPendingChange(ctx, cmd.UserID)
		if err != nil {
			return fmt.Errorf("note change on running generation: %w", err)
		}
		if marked {
			return nil // applied once the running generation saves its roadmap
		}
	}
	_, err := h.regenerate.Handle(ctx, RegenerateScheduleCommand{
		UserID: cmd.UserID, Reason: cmd.Reason, ChangedAt: cmd.ChangedAt,
	})
	if err != nil && !errors.Is(err, roadmap.ErrRoadmapNotFound) {
		return fmt.Errorf("regenerate schedule on %s: %w", cmd.Reason, err)
	}
	return nil
}

func touchesPlan(changed []string) bool {
	for _, f := range changed {
		if slices.Contains(planFields, f) {
			return true
		}
	}
	return false
}
