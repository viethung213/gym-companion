package query

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// ActiveCheckInView is an open check-in with what its card offers: B1 the sessions an
// accept eases, B2 the slot, the days it can move to and whether it can be removed.
type ActiveCheckInView struct {
	CheckIn        *checkin.CheckIn
	SessionsToEase int
	Slot           string
	MoveOptions    []time.Weekday // Monday first
	CanRemove      bool
}

// GetActiveCheckInHandler returns the athlete's open check-in, if any.
type GetActiveCheckInHandler struct {
	checkIns port.CheckInRepository
	roadmaps port.RoadmapRepository
	profiles port.UserProfileReader
	clock    port.Clock
}

// NewGetActiveCheckInHandler wires the handler.
func NewGetActiveCheckInHandler(checkIns port.CheckInRepository, roadmaps port.RoadmapRepository,
	profiles port.UserProfileReader, clock port.Clock,
) *GetActiveCheckInHandler {
	return &GetActiveCheckInHandler{checkIns: checkIns, roadmaps: roadmaps, profiles: profiles, clock: clock}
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

	active, err := h.roadmaps.FindActiveByUser(ctx, userID)
	if errors.Is(err, roadmap.ErrRoadmapNotFound) {
		active = nil
	} else if err != nil {
		return nil, fmt.Errorf("find active roadmap: %w", err)
	}
	if active != nil && pending.Outdated(checkin.RecordsOf(active), roadmap.CalendarDate(now, active.Location())) {
		return nil, nil
	}

	view := &ActiveCheckInView{CheckIn: pending}
	if info := pending.Info(); info.Kind == checkin.KindStuckSlot {
		return h.withSlotOptions(ctx, view, info.UserID, info.Slot)
	}
	if active != nil {
		view.SessionsToEase = len(active.EasableUpcoming(now))
	}
	return view, nil
}

// withSlotOptions fills the B2 card from the current profile. A slot the profile no longer
// has, or an unreadable profile, offers nothing.
func (h *GetActiveCheckInHandler) withSlotOptions(ctx context.Context, view *ActiveCheckInView,
	userID, slot string,
) (*ActiveCheckInView, error) {
	view.Slot = slot
	profile, err := h.profiles.GetProfile(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "Check-in: profile unreadable, slot card shown without options",
			slog.String("user_id", userID), slog.String("error", err.Error()))
		return view, nil
	}
	slots := profile.CheckInSlots()
	if from, ok := checkin.FindSlot(slots, slot); ok {
		view.MoveOptions = checkin.MoveOptions(from, slots)
		view.CanRemove = checkin.CanRemove(slots)
	}
	return view, nil
}
