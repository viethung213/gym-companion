package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	domainevent "github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// DetectCheckInsHandler proposes a B1 check-in after a streak of missed sessions.
type DetectCheckInsHandler struct {
	tx       port.TransactionManager
	roadmaps port.RoadmapRepository
	checkIns port.CheckInRepository
	outbox   port.OutboxWriter
	clock    port.Clock
	ids      port.IDGenerator
}

// NewDetectCheckInsHandler wires the handler.
func NewDetectCheckInsHandler(tx port.TransactionManager, roadmaps port.RoadmapRepository,
	checkIns port.CheckInRepository, outbox port.OutboxWriter, clock port.Clock, ids port.IDGenerator,
) *DetectCheckInsHandler {
	return &DetectCheckInsHandler{tx: tx, roadmaps: roadmaps, checkIns: checkIns, outbox: outbox, clock: clock, ids: ids}
}

// DetectCheckInsResult reports what a run did.
type DetectCheckInsResult struct {
	Proposed *checkin.CheckIn // nil when nothing was proposed
	Expired  int
}

// Handle expires a due proposal, then proposes a new B1 check-in when the rules hold.
func (h *DetectCheckInsHandler) Handle(ctx context.Context, userID string) (*DetectCheckInsResult, error) {
	now := h.clock.Now()
	res := &DetectCheckInsResult{}

	pending, err := h.checkIns.FindPendingByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("find pending check-in: %w", err)
	}
	if pending != nil {
		if pending.IsOpen(now) {
			return res, nil
		}
		err = h.expire(ctx, pending, now)
		if errors.Is(err, checkin.ErrNotPending) {
			return res, nil // answered meanwhile; the next run sees the new state
		}
		if err != nil {
			return nil, err
		}
		res.Expired = 1
	}

	active, err := h.roadmaps.FindActiveByUser(ctx, userID)
	if errors.Is(err, roadmap.ErrRoadmapNotFound) {
		return res, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find active roadmap: %w", err)
	}

	loc := active.Location()
	records, err := h.history(ctx, userID, active)
	if err != nil {
		return nil, err
	}
	streak, ok := checkin.MissedStreak(records, roadmap.CalendarDate(now, loc))
	if !ok || len(active.EasableUpcoming(now)) == 0 {
		return res, nil
	}

	rearmed, err := h.rearmed(ctx, userID, records)
	if err != nil {
		return nil, err
	}
	if !rearmed {
		return res, nil
	}

	evidence := make([]time.Time, len(streak))
	for i, r := range streak {
		evidence[i] = r.Date
	}
	proposed, err := checkin.NewMissedStreak(h.ids.NewID(), userID, evidence, now)
	if err != nil {
		return nil, err
	}

	err = h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if saveErr := h.checkIns.Create(txCtx, proposed); saveErr != nil {
			return saveErr
		}
		return h.outbox.Enqueue(txCtx, userID, &domainevent.CheckInProposed{
			CheckInID:  proposed.Info().ID,
			UserID:     userID,
			Kind:       string(checkin.KindMissedStreak),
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

func (h *DetectCheckInsHandler) expire(ctx context.Context, c *checkin.CheckIn, now time.Time) error {
	return h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if err := c.Expire(now); err != nil {
			return err
		}
		return h.checkIns.Transition(txCtx, c)
	})
}

// history lists the sessions of the newest completed roadmap and the active one.
func (h *DetectCheckInsHandler) history(ctx context.Context, userID string, active *roadmap.Roadmap) ([]checkin.SessionRecord, error) {
	prev, err := h.roadmaps.ListByUser(ctx, userID, []roadmap.Status{roadmap.StatusCompleted}, 1, 0)
	if err != nil {
		return nil, fmt.Errorf("list completed roadmaps: %w", err)
	}
	var records []checkin.SessionRecord
	for _, rm := range append(prev, active) {
		for _, w := range rm.Weeks() {
			for _, d := range w.Days() {
				for _, s := range d.Sessions() {
					records = append(records, checkin.RecordOf(s))
				}
			}
		}
	}
	return records, nil
}

// rearmed reports whether a new B1 may be proposed: the previous one, if any, must be
// followed by a session of any source completed after it was created.
func (h *DetectCheckInsHandler) rearmed(ctx context.Context, userID string, records []checkin.SessionRecord) (bool, error) {
	last, err := h.checkIns.LatestByKind(ctx, userID, checkin.KindMissedStreak)
	if err != nil {
		return false, fmt.Errorf("find last check-in: %w", err)
	}
	if last == nil {
		return true, nil
	}
	since := last.Info().CreatedAt
	for _, r := range records {
		if r.Status == roadmap.SessionPlanStatusCompleted && r.CompletedAt != nil && r.CompletedAt.After(since) {
			return true, nil
		}
	}
	return false, nil
}
