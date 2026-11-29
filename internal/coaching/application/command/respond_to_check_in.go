package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
}

// RespondToCheckInResult is the answered check-in and the sessions it eased.
type RespondToCheckInResult struct {
	CheckIn         *checkin.CheckIn
	EasedSessionIDs []string
}

// RespondToCheckInHandler accepts (ease the next 7 days) or declines a check-in.
type RespondToCheckInHandler struct {
	tx       port.TransactionManager
	roadmaps port.RoadmapRepository
	checkIns port.CheckInRepository
	catalog  port.ExerciseCatalogReader
	outbox   port.OutboxWriter
	clock    port.Clock
}

// NewRespondToCheckInHandler wires the handler.
func NewRespondToCheckInHandler(tx port.TransactionManager, roadmaps port.RoadmapRepository,
	checkIns port.CheckInRepository, catalog port.ExerciseCatalogReader, outbox port.OutboxWriter, clock port.Clock,
) *RespondToCheckInHandler {
	return &RespondToCheckInHandler{tx: tx, roadmaps: roadmaps, checkIns: checkIns, catalog: catalog, outbox: outbox, clock: clock}
}

// Handle answers the check-in; an accept eases the roadmap in the same transaction.
func (h *RespondToCheckInHandler) Handle(ctx context.Context, cmd RespondToCheckInCommand) (*RespondToCheckInResult, error) {
	now := h.clock.Now()
	res := &RespondToCheckInResult{}

	err := h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		c, err := h.checkIns.FindByID(txCtx, cmd.CheckInID)
		if err != nil {
			return err
		}
		if c.Info().UserID != cmd.UserID {
			return checkin.ErrNotFound
		}
		err = c.Respond(cmd.Choice, now)
		if err != nil {
			return err
		}
		if cmd.Choice == checkin.ChoiceEaseNext7Days {
			if res.EasedSessionIDs, err = h.ease(txCtx, cmd.UserID, now); err != nil {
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
