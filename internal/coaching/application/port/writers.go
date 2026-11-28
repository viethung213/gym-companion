package port

import (
	"context"
	"errors"
)

// ErrSlotNotReplaceable is returned by WorkoutSlotWriter when the profile refuses the
// change because its slots moved on: the slot is gone, the last one, or a duplicate.
var ErrSlotNotReplaceable = errors.New("workout slot cannot be replaced")

// WorkoutSlotWriter changes one weekly slot in the Profile bounded context.
type WorkoutSlotWriter interface {
	// ReplaceSlot swaps the canonical slot from for to; an empty to removes it.
	ReplaceSlot(ctx context.Context, userID, from, to string) error
}
