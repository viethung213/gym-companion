package query

import (
	"context"
	"errors"
	"fmt"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// ActiveCheckInView is an open check-in with how many sessions accepting would ease.
type ActiveCheckInView struct {
	CheckIn        *checkin.CheckIn
	SessionsToEase int
}

// GetActiveCheckInHandler returns the athlete's open check-in, if any.
type GetActiveCheckInHandler struct {
	checkIns port.CheckInRepository
	roadmaps port.RoadmapRepository
	clock    port.Clock
}

// NewGetActiveCheckInHandler wires the handler.
func NewGetActiveCheckInHandler(checkIns port.CheckInRepository, roadmaps port.RoadmapRepository, clock port.Clock) *GetActiveCheckInHandler {
	return &GetActiveCheckInHandler{checkIns: checkIns, roadmaps: roadmaps, clock: clock}
}

// Handle returns nil when the user has no open check-in. A pending one the athlete already
// made moot is hidden at once; the detection worker withdraws it on its next run.
func (h *GetActiveCheckInHandler) Handle(ctx context.Context, userID string) (*ActiveCheckInView, error) {
	now := h.clock.Now()
	pending, err := h.checkIns.FindPendingByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("find pending check-in: %w", err)
	}
	if pending == nil {
		return nil, nil
	}

	view := &ActiveCheckInView{CheckIn: pending}
	active, err := h.roadmaps.FindActiveByUser(ctx, userID)
	if errors.Is(err, roadmap.ErrRoadmapNotFound) {
		return view, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find active roadmap: %w", err)
	}
	if pending.Outdated(checkin.RecordsOf(active)) {
		return nil, nil
	}
	view.SessionsToEase = len(active.EasableUpcoming(now))
	return view, nil
}
