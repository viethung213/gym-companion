package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	domainevent "github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

const comebackReason = "comeback check-in (BR-AC-05)"

// RespondToCheckInCommand carries the athlete's answer to a check-in.
type RespondToCheckInCommand struct {
	UserID    string
	CheckInID string
	Choice    checkin.Choice
	MoveTo    *time.Weekday // MOVE_SLOT only
}

// RespondToCheckInResult is the answered check-in and the sessions it eased.
type RespondToCheckInResult struct {
	CheckIn         *checkin.CheckIn
	EasedSessionIDs []string
}

// RespondToCheckInHandler answers a check-in: B1 eases the next 7 days, B2 moves or
// removes the profile slot, and KEEP declines.
type RespondToCheckInHandler struct {
	tx       port.TransactionManager
	roadmaps port.RoadmapRepository
	checkIns port.CheckInRepository
	catalog  port.ExerciseCatalogReader
	profiles port.UserProfileReader
	slots    port.WorkoutSlotWriter
	outbox   port.OutboxWriter
	clock    port.Clock
}

// NewRespondToCheckInHandler wires the handler.
func NewRespondToCheckInHandler(tx port.TransactionManager, roadmaps port.RoadmapRepository,
	checkIns port.CheckInRepository, catalog port.ExerciseCatalogReader, profiles port.UserProfileReader,
	slots port.WorkoutSlotWriter, outbox port.OutboxWriter, clock port.Clock,
) *RespondToCheckInHandler {
	return &RespondToCheckInHandler{
		tx: tx, roadmaps: roadmaps, checkIns: checkIns, catalog: catalog,
		profiles: profiles, slots: slots, outbox: outbox, clock: clock,
	}
}

// Handle answers the check-in. A B1 accept eases the roadmap in the same transaction; a
// B2 accept changes the profile first and is recorded only once that succeeded.
func (h *RespondToCheckInHandler) Handle(ctx context.Context, cmd RespondToCheckInCommand) (*RespondToCheckInResult, error) {
	if cmd.Choice == checkin.ChoiceMoveSlot || cmd.Choice == checkin.ChoiceRemoveSlot {
		c, err := h.changeSlot(ctx, cmd)
		if err != nil {
			return nil, fmt.Errorf("respond to check-in: %w", err)
		}
		return &RespondToCheckInResult{CheckIn: c}, nil
	}

	now := h.clock.Now()
	res := &RespondToCheckInResult{}
	err := h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		c, err := h.load(txCtx, cmd)
		if err != nil {
			return err
		}
		err = c.Respond(cmd.Choice, cmd.MoveTo, now)
		if err != nil {
			return err
		}
		if cmd.Choice == checkin.ChoiceEaseNext7Days {
			if res.EasedSessionIDs, err = h.ease(txCtx, cmd.UserID, now); err != nil {
				return err
			}
		}
		if info := c.Info(); info.Kind == checkin.KindStuckSlot && info.Status == checkin.StatusDeclined {
			if err := h.checkIns.DeclineSlot(txCtx, cmd.UserID, checkin.SlotKeyOf(info.Slot), now); err != nil {
				return err
			}
		}
		// A concurrent answer or withdrawal fails here, rolling the ease back with it.
		if err := h.checkIns.Transition(txCtx, c); err != nil {
			return err
		}
		res.CheckIn = c
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("respond to check-in: %w", err)
	}
	return res, nil
}

func (h *RespondToCheckInHandler) load(ctx context.Context, cmd RespondToCheckInCommand) (*checkin.CheckIn, error) {
	c, err := h.checkIns.FindByID(ctx, cmd.CheckInID)
	if err != nil {
		return nil, err
	}
	if c.Info().UserID != cmd.UserID {
		return nil, checkin.ErrNotFound
	}
	return c, nil
}

// changeSlot validates a B2 move or remove against the current profile, writes it to the
// profile, then marks the check-in ACCEPTED. A slot the profile no longer has withdraws it.
func (h *RespondToCheckInHandler) changeSlot(ctx context.Context, cmd RespondToCheckInCommand) (*checkin.CheckIn, error) {
	now := h.clock.Now()
	c, err := h.load(ctx, cmd)
	if err != nil {
		return nil, err
	}
	stored := c.Info()
	if respondErr := c.Respond(cmd.Choice, cmd.MoveTo, now); respondErr != nil {
		return nil, respondErr
	}

	slots, err := h.profileSlots(ctx, cmd.UserID)
	if err != nil {
		return nil, err
	}
	from, ok := checkin.FindSlot(slots, stored.Slot)
	if !ok {
		return h.settle(ctx, c, &stored, slots)
	}
	to := ""
	switch cmd.Choice {
	case checkin.ChoiceRemoveSlot:
		if !checkin.CanRemove(slots) {
			return nil, fmt.Errorf("%w: the last slot cannot be removed", checkin.ErrInvalidChoice)
		}
	case checkin.ChoiceMoveSlot:
		if !slices.Contains(checkin.MoveOptions(from, slots), *cmd.MoveTo) {
			return nil, fmt.Errorf("%w: %s already has a slot at %s", checkin.ErrInvalidChoice, *cmd.MoveTo, from.Start)
		}
		to = checkin.CanonicalSlot(checkin.SlotDef{Day: *cmd.MoveTo, Start: from.Start, End: from.End})
	}

	err = h.slots.ReplaceSlot(ctx, cmd.UserID, checkin.CanonicalSlot(from), to)
	if errors.Is(err, port.ErrSlotNotReplaceable) {
		if slots, err = h.profileSlots(ctx, cmd.UserID); err != nil {
			return nil, err
		}
		return h.settle(ctx, c, &stored, slots)
	}
	if err != nil {
		return nil, fmt.Errorf("replace profile slot: %w", err)
	}
	if err := h.checkIns.Transition(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (h *RespondToCheckInHandler) profileSlots(ctx context.Context, userID string) ([]checkin.SlotDef, error) {
	profile, err := h.profiles.GetProfile(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("read profile slots: %w", err)
	}
	return profile.CheckInSlots(), nil
}

// settle accepts the answered c when the profile already shows its change (an earlier
// attempt wrote it); otherwise the slot is gone and the stored check-in is withdrawn.
func (h *RespondToCheckInHandler) settle(ctx context.Context, c *checkin.CheckIn, stored *checkin.Info,
	slots []checkin.SlotDef,
) (*checkin.CheckIn, error) {
	if !checkin.ChangeApplied(slots, stored.Slot, c.Info().MoveTo) {
		return nil, h.withdraw(ctx, stored)
	}
	if err := h.checkIns.Transition(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// withdraw closes the stored check-in because its slot is gone, and reports ErrSlotGone.
func (h *RespondToCheckInHandler) withdraw(ctx context.Context, stored *checkin.Info) error {
	c := checkin.Rehydrate(stored)
	if err := c.Withdraw(); err != nil {
		return err
	}
	if err := h.checkIns.Transition(ctx, c); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s", checkin.ErrSlotGone, stored.Slot)
}

// ease lightens the upcoming sessions, saves the roadmap and enqueues the adjustment.
// With no ACTIVE roadmap there is nothing to ease.
func (h *RespondToCheckInHandler) ease(ctx context.Context, userID string, now time.Time) ([]string, error) {
	active, err := h.roadmaps.FindActiveByUser(ctx, userID)
	if errors.Is(err, roadmap.ErrRoadmapNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	steps, err := h.loadSteps(ctx, active, now)
	if err != nil {
		return nil, err
	}
	eased, err := active.EaseUpcoming(steps, now)
	if err != nil {
		return nil, err
	}
	if len(eased) == 0 {
		return nil, nil
	}
	err = h.roadmaps.Save(ctx, active)
	if err != nil {
		return nil, err
	}
	err = h.outbox.Enqueue(ctx, userID, &domainevent.RoadmapAdjusted{
		RoadmapID: active.ID(), UserID: userID, Reason: comebackReason, AdjustedAt: now,
	})
	return eased, err
}

// loadSteps maps each main exercise of the easable sessions to its load step. An exercise
// missing from the catalog gets step 0 (weight kept); any other catalog error is returned.
func (h *RespondToCheckInHandler) loadSteps(ctx context.Context, rm *roadmap.Roadmap, now time.Time) (map[string]float32, error) {
	steps := make(map[string]float32)
	for _, s := range rm.EasableUpcoming(now) {
		for _, line := range s.Info().Prescription.MainExercises {
			if _, seen := steps[line.ExerciseID]; seen {
				continue
			}
			ex, err := h.catalog.GetByID(ctx, line.ExerciseID)
			if errors.Is(err, port.ErrExerciseNotFound) {
				slog.WarnContext(ctx, "Comeback ease: exercise not in catalog, weight kept",
					slog.String("exercise_id", line.ExerciseID))
				steps[line.ExerciseID] = 0
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("load step of %s: %w", line.ExerciseID, err)
			}
			steps[line.ExerciseID] = roadmap.LoadStep(ex.Equipment)
		}
	}
	return steps, nil
}
