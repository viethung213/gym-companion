package checkin

import (
	"fmt"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// Kind identifies which signal produced a check-in.
type Kind string

// Status is the lifecycle state of a check-in.
type Status string

// Choice is the athlete's answer to a check-in proposal.
type Choice string

const (
	// KindMissedStreak is raised after StreakLength consecutive missed sessions.
	KindMissedStreak Kind = "B1_MISSED_STREAK"
	// KindStuckSlot is raised when one profile slot was missed StreakLength weeks in a row.
	KindStuckSlot Kind = "B2_STUCK_SLOT"

	StatusPending  Status = "PENDING"
	StatusAccepted Status = "ACCEPTED"
	StatusDeclined Status = "DECLINED"
	// StatusWithdrawn closes a proposal the athlete made moot before answering it.
	StatusWithdrawn Status = "WITHDRAWN"

	ChoiceEaseNext7Days Choice = "EASE_NEXT_7_DAYS"
	ChoiceMoveSlot      Choice = "MOVE_SLOT"
	ChoiceRemoveSlot    Choice = "REMOVE_SLOT"
	ChoiceKeep          Choice = "KEEP"
)

// Info is the plain-data view of a CheckIn.
type Info struct {
	ID          string
	UserID      string
	Kind        Kind
	Status      Status
	Evidence    []time.Time // dates of the missed sessions
	Slot        string      // B2 only: canonical profile slot
	Choice      Choice
	MoveTo      *time.Weekday // MOVE_SLOT only: the new day
	CreatedAt   time.Time
	RespondedAt *time.Time
}

// CheckIn is a proposal to the athlete. It has no deadline: it stays pending until the
// athlete answers it or makes it moot (Outdated), and is then withdrawn.
type CheckIn struct {
	info Info
}

// NewMissedStreak creates a pending B1 check-in.
func NewMissedStreak(id, userID string, evidence []time.Time, now time.Time) (*CheckIn, error) {
	return newCheckIn(id, userID, KindMissedStreak, "", evidence, now)
}

// NewStuckSlot creates a pending B2 check-in about one canonical profile slot.
func NewStuckSlot(id, userID, slot string, evidence []time.Time, now time.Time) (*CheckIn, error) {
	if slot == "" {
		return nil, fmt.Errorf("%w: slot is required", ErrInvalidCheckIn)
	}
	return newCheckIn(id, userID, KindStuckSlot, slot, evidence, now)
}

func newCheckIn(id, userID string, kind Kind, slot string, evidence []time.Time, now time.Time) (*CheckIn, error) {
	if id == "" || userID == "" {
		return nil, fmt.Errorf("%w: id and user id are required", ErrInvalidCheckIn)
	}
	if len(evidence) == 0 {
		return nil, fmt.Errorf("%w: evidence is required", ErrInvalidCheckIn)
	}
	return &CheckIn{info: Info{
		ID:        id,
		UserID:    userID,
		Kind:      kind,
		Status:    StatusPending,
		Evidence:  append([]time.Time(nil), evidence...),
		Slot:      slot,
		CreatedAt: now,
	}}, nil
}

// Rehydrate rebuilds a CheckIn from stored data.
func Rehydrate(info *Info) *CheckIn {
	return &CheckIn{info: cloneInfo(info)}
}

// Info returns a copy of the check-in data.
func (c *CheckIn) Info() Info { return cloneInfo(&c.info) }

// Outdated reports whether the athlete made the proposal moot before answering it, on the
// calendar date today. A B1 is about a break: any session completed after it was proposed
// ends it. A B2 ends once a session on its slot is completed after it was proposed, or
// once a B1 streak starts, which takes over (BR-AC-05).
func (c *CheckIn) Outdated(history []SessionRecord, today time.Time) bool {
	if c.info.Kind != KindStuckSlot {
		return trainedSince(history, c.info.CreatedAt)
	}
	if _, inStreak := MissedStreak(history, today); inStreak {
		return true
	}
	key := SlotKeyOf(c.info.Slot)
	for _, r := range history {
		if r.Status != roadmap.SessionPlanStatusCompleted || r.CompletedAt == nil || !r.CompletedAt.After(c.info.CreatedAt) {
			continue
		}
		start, _, _ := strings.Cut(r.SlotTime, "-")
		if SlotKey(SlotDef{Day: r.Date.Weekday(), Start: strings.TrimSpace(start)}) == key {
			return true
		}
	}
	return false
}

// Respond answers the proposal; moveTo is the new day and is read only for MOVE_SLOT.
func (c *CheckIn) Respond(choice Choice, moveTo *time.Weekday, now time.Time) error {
	if c.info.Status != StatusPending {
		return ErrNotPending
	}
	next, err := c.outcome(choice, moveTo)
	if err != nil {
		return err
	}
	c.info.Status = next
	c.info.Choice = choice
	c.info.MoveTo = nil
	if choice == ChoiceMoveSlot {
		day := *moveTo
		c.info.MoveTo = &day
	}
	at := now
	c.info.RespondedAt = &at
	return nil
}

// outcome is the status a valid choice leads to for this kind.
func (c *CheckIn) outcome(choice Choice, moveTo *time.Weekday) (Status, error) {
	if choice == ChoiceKeep {
		return StatusDeclined, nil
	}
	switch {
	case c.info.Kind == KindMissedStreak && choice == ChoiceEaseNext7Days:
		return StatusAccepted, nil
	case c.info.Kind == KindStuckSlot && choice == ChoiceRemoveSlot:
		return StatusAccepted, nil
	case c.info.Kind == KindStuckSlot && choice == ChoiceMoveSlot:
		if moveTo == nil || *moveTo < time.Sunday || *moveTo > time.Saturday {
			return "", fmt.Errorf("%w: %s needs a weekday", ErrInvalidChoice, choice)
		}
		return StatusAccepted, nil
	default:
		return "", fmt.Errorf("%w: %q for %s", ErrInvalidChoice, choice, c.info.Kind)
	}
}

// Withdraw closes a pending check-in the athlete made moot before answering it.
func (c *CheckIn) Withdraw() error {
	if c.info.Status != StatusPending {
		return ErrNotPending
	}
	c.info.Status = StatusWithdrawn
	return nil
}

func cloneInfo(i *Info) Info {
	out := *i
	out.Evidence = append([]time.Time(nil), i.Evidence...)
	if i.RespondedAt != nil {
		at := *i.RespondedAt
		out.RespondedAt = &at
	}
	if i.MoveTo != nil {
		day := *i.MoveTo
		out.MoveTo = &day
	}
	return out
}
