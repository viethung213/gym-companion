package command

import (
	"context"
	"fmt"

	"github.com/viethung213/gym-companion/internal/profile/application/port"
	"github.com/viethung213/gym-companion/internal/profile/domain/repository"
)

// ReplaceWorkoutSlotCommand swaps one weekly slot; an empty ToSlot removes FromSlot.
type ReplaceWorkoutSlotCommand struct {
	UserID   string
	FromSlot string
	ToSlot   string
}

// ReplaceWorkoutSlotHandler changes one weekly slot in one transaction. The read takes no
// row lock, as in UpdateProfile: a concurrent profile edit can still be overwritten.
type ReplaceWorkoutSlotHandler struct {
	repo          repository.UserProfileRepository
	eventRecorder port.EventRecorder
	txManager     port.TransactionManager
}

func NewReplaceWorkoutSlotHandler(
	repo repository.UserProfileRepository,
	eventRecorder port.EventRecorder,
	txManager port.TransactionManager,
) *ReplaceWorkoutSlotHandler {
	return &ReplaceWorkoutSlotHandler{repo: repo, eventRecorder: eventRecorder, txManager: txManager}
}

func (h *ReplaceWorkoutSlotHandler) Handle(ctx context.Context, cmd ReplaceWorkoutSlotCommand) error {
	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		profile, err := h.repo.FindByUserID(txCtx, cmd.UserID)
		if err != nil {
			return fmt.Errorf("find profile for slot change: %w", err)
		}
		if err := profile.ReplaceWorkoutSlot(cmd.FromSlot, cmd.ToSlot); err != nil {
			return fmt.Errorf("replace workout slot: %w", err)
		}
		if err := h.repo.UpdateProfile(txCtx, profile); err != nil {
			return err
		}
		if events := profile.PopEvents(); h.eventRecorder != nil && len(events) > 0 {
			if err := h.eventRecorder.RecordEvents(txCtx, events); err != nil {
				return fmt.Errorf("record events on slot change: %w", err)
			}
		}
		return nil
	})
}
