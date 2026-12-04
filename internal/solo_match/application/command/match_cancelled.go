package command

import (
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
)

// Reasons carried by SoloMatchCancelled.
const (
	CancelReasonReadyTimeout      = "READY_TIMEOUT"
	CancelReasonInProgressTimeout = "IN_PROGRESS_TIMEOUT"
	CancelReasonParticipantLeft   = "PARTICIPANT_LEFT"
)

// matchCancelledEvent builds the event that tells the arena to drop the room and stop any bot.
func matchCancelledEvent(match *aggregate.SoloMatch, reason string, fallback time.Time) *event.SoloMatchCancelled {
	cancelledAt := fallback.UTC()
	if match.EndedAt() != nil {
		cancelledAt = *match.EndedAt()
	}
	return &event.SoloMatchCancelled{MatchID: match.ID(), Reason: reason, CancelledAt: cancelledAt}
}
