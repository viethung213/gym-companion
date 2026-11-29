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

// DetectCheckInsHandler proposes a B1 check-in after a streak of missed sessions, else a
// B2 check-in about a profile slot missed weeks in a row.
type DetectCheckInsHandler struct {
	tx       port.TransactionManager
	roadmaps port.RoadmapRepository
	checkIns port.CheckInRepository
	profiles port.UserProfileReader
	outbox   port.OutboxWriter
	clock    port.Clock
	ids      port.IDGenerator
}

// NewDetectCheckInsHandler wires the handler.
func NewDetectCheckInsHandler(tx port.TransactionManager, roadmaps port.RoadmapRepository,
	checkIns port.CheckInRepository, profiles port.UserProfileReader, outbox port.OutboxWriter,
	clock port.Clock, ids port.IDGenerator,
) *DetectCheckInsHandler {
	return &DetectCheckInsHandler{
		tx: tx, roadmaps: roadmaps, checkIns: checkIns, profiles: profiles, outbox: outbox, clock: clock, ids: ids,
	}
}

// DetectCheckInsResult reports what a run did.
type DetectCheckInsResult struct {
	Proposed  *checkin.CheckIn // nil when nothing was proposed
	Withdrawn int
}

// Handle withdraws a pending proposal the athlete made moot, then proposes a new check-in
// when the rules hold: B1 first. A pending proposal has no deadline and otherwise stays.
func (h *DetectCheckInsHandler) Handle(ctx context.Context, userID string) (*DetectCheckInsResult, error) {
	now := h.clock.Now()
	res := &DetectCheckInsResult{}

	pending, err := h.checkIns.FindPendingByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("find pending check-in: %w", err)
	}
	active, err := h.roadmaps.FindActiveByUser(ctx, userID)
	if errors.Is(err, roadmap.ErrRoadmapNotFound) {
		return res, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find active roadmap: %w", err)
	}

	records, err := h.history(ctx, userID, active)
	if err != nil {
		return nil, err
	}
	today := roadmap.CalendarDate(now, active.Location())
	if pending != nil {
		stays, closeErr := h.closePending(ctx, userID, pending, records, today)
		if closeErr != nil {
			return nil, closeErr
		}
		if stays {
			return res, nil
		}
		res.Withdrawn = 1
	}

	var proposed *checkin.CheckIn
	// B2 is for athletes who train but miss one slot: never during a total-miss streak.
	if streak, inStreak := checkin.MissedStreak(records, today); inStreak {
		proposed, err = h.missedStreak(ctx, userID, active, streak, records, today, now)
	} else {
		proposed, err = h.stuckSlot(ctx, userID, records, today, now)
	}
	if err != nil {
		return nil, err
	}
	if proposed == nil {
		return res, nil
	}

	err = h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if saveErr := h.checkIns.Create(txCtx, proposed); saveErr != nil {
			return saveErr
		}
		return h.outbox.Enqueue(txCtx, userID, &domainevent.CheckInProposed{
			CheckInID:  proposed.Info().ID,
			UserID:     userID,
			Kind:       string(proposed.Info().Kind),
			ProposedAt: now,
		})
	})
	if errors.Is(err, checkin.ErrOpenCheckInExists) {
		return res, nil
	}
	if err != nil {
		return nil, fmt.Errorf("propose check-in: %w", err)
	}
	res.Proposed = proposed
	return res, nil
}

// missedStreak builds a B1 proposal, or nil when its rules do not hold.
func (h *DetectCheckInsHandler) missedStreak(ctx context.Context, userID string, active *roadmap.Roadmap,
	streak, records []checkin.SessionRecord, today, now time.Time,
) (*checkin.CheckIn, error) {
	if len(active.EasableUpcoming(now)) == 0 {
		return nil, nil
	}
	rearmed, err := h.rearmed(ctx, userID, records, today)
	if err != nil || !rearmed {
		return nil, err
	}
	evidence := make([]time.Time, len(streak))
	for i, r := range streak {
		evidence[i] = r.Date
	}
	return checkin.NewMissedStreak(h.ids.NewID(), userID, evidence, now)
}

// stuckSlot builds a B2 proposal for the first stuck slot neither declined nor already
// proposed for this streak, or nil. An unreadable profile skips B2 for this run.
func (h *DetectCheckInsHandler) stuckSlot(ctx context.Context, userID string,
	records []checkin.SessionRecord, today, now time.Time,
) (*checkin.CheckIn, error) {
	profile, err := h.profiles.GetProfile(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "Check-in: profile unreadable, stuck-slot check skipped",
			slog.String("user_id", userID), slog.String("error", err.Error()))
		return nil, nil
	}
	stuck := checkin.StuckSlots(records, profile.CheckInSlots(), today)
	if len(stuck) == 0 {
		return nil, nil
	}
	declined, err := h.checkIns.DeclinedSlots(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("find declined slots: %w", err)
	}
	for _, s := range stuck {
		if declined[s.Key] {
			continue
		}
		last, err := h.checkIns.LatestBySlot(ctx, userID, s.Key)
		if err != nil {
			return nil, fmt.Errorf("find last check-in of %s: %w", s.Slot, err)
		}
		if last != nil && last.Info().CreatedAt.After(s.Evidence[len(s.Evidence)-1]) {
			continue // this streak was already proposed
		}
		return checkin.NewStuckSlot(h.ids.NewID(), userID, s.Slot, s.Evidence, now)
	}
	return nil, nil
}

// closePending withdraws a proposal the athlete made moot (checkin.Outdated) or, for a B2,
// whose slot left the profile. It reports whether the proposal stays open, or was answered
// meanwhile.
func (h *DetectCheckInsHandler) closePending(ctx context.Context, userID string, c *checkin.CheckIn,
	records []checkin.SessionRecord, today time.Time,
) (bool, error) {
	if !c.Outdated(records, today) && !h.slotGone(ctx, userID, c) {
		return true, nil
	}
	err := h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if err := c.Withdraw(); err != nil {
			return err
		}
		return h.checkIns.Transition(txCtx, c)
	})
	if errors.Is(err, checkin.ErrNotPending) {
		return true, nil // answered meanwhile; the next run sees the new state
	}
	return false, err
}

// slotGone reports whether c is a B2 about a slot key the profile no longer has. An
// unreadable profile keeps it.
func (h *DetectCheckInsHandler) slotGone(ctx context.Context, userID string, c *checkin.CheckIn) bool {
	info := c.Info()
	if info.Kind != checkin.KindStuckSlot {
		return false
	}
	profile, err := h.profiles.GetProfile(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "Check-in: profile unreadable, pending stuck-slot kept",
			slog.String("user_id", userID), slog.String("error", err.Error()))
		return false
	}
	_, ok := checkin.FindSlot(profile.CheckInSlots(), info.Slot)
	return !ok
}

// history lists the sessions of the newest completed roadmap and the active one.
func (h *DetectCheckInsHandler) history(ctx context.Context, userID string, active *roadmap.Roadmap) ([]checkin.SessionRecord, error) {
	prev, err := h.roadmaps.ListByUser(ctx, userID, []roadmap.Status{roadmap.StatusCompleted}, 1, 0)
	if err != nil {
		return nil, fmt.Errorf("list completed roadmaps: %w", err)
	}
	return checkin.RecordsOf(append(prev, active)...), nil
}

// rearmed reports whether a new B1 may be proposed: the previous one, if any, must be
// followed by a session of any source completed after it was created.
func (h *DetectCheckInsHandler) rearmed(ctx context.Context, userID string, records []checkin.SessionRecord,
	today time.Time,
) (bool, error) {
	last, err := h.checkIns.LatestByKind(ctx, userID, checkin.KindMissedStreak)
	if err != nil {
		return false, fmt.Errorf("find last check-in: %w", err)
	}
	if last == nil {
		return true, nil
	}
	return last.Outdated(records, today), nil
}
