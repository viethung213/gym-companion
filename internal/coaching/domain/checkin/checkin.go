package checkin

import (
	"fmt"
	"time"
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

	StatusPending  Status = "PENDING"
	StatusAccepted Status = "ACCEPTED"
	StatusDeclined Status = "DECLINED"
	// StatusWithdrawn closes a proposal the athlete made moot before answering it.
	StatusWithdrawn Status = "WITHDRAWN"

	ChoiceEaseNext7Days Choice = "EASE_NEXT_7_DAYS"
	ChoiceKeep          Choice = "KEEP"
)

// Info is the plain-data view of a CheckIn.
type Info struct {
	ID          string
	UserID      string
	Kind        Kind
	Status      Status
	Evidence    []time.Time // dates of the missed sessions
	Choice      Choice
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
	if id == "" || userID == "" {
		return nil, fmt.Errorf("%w: id and user id are required", ErrInvalidCheckIn)
	}
	if len(evidence) == 0 {
		return nil, fmt.Errorf("%w: evidence is required", ErrInvalidCheckIn)
	}
	return &CheckIn{info: Info{
		ID:        id,
		UserID:    userID,
		Kind:      KindMissedStreak,
		Status:    StatusPending,
		Evidence:  append([]time.Time(nil), evidence...),
		CreatedAt: now,
	}}, nil
}

// Rehydrate rebuilds a CheckIn from stored data.
func Rehydrate(info *Info) *CheckIn {
	return &CheckIn{info: cloneInfo(info)}
}

// Info returns a copy of the check-in data.
func (c *CheckIn) Info() Info { return cloneInfo(&c.info) }

// Outdated reports whether the athlete made the proposal moot before answering it: a B1
// is about a break, so any session completed after it was proposed ends it.
func (c *CheckIn) Outdated(history []SessionRecord) bool {
	return trainedSince(history, c.info.CreatedAt)
}

// Respond accepts (ease) or declines (keep) the proposal.
func (c *CheckIn) Respond(choice Choice, now time.Time) error {
	if c.info.Status != StatusPending {
		return ErrNotPending
	}
	var next Status
	switch {
	case c.info.Kind == KindMissedStreak && choice == ChoiceEaseNext7Days:
		next = StatusAccepted
	case c.info.Kind == KindMissedStreak && choice == ChoiceKeep:
		next = StatusDeclined
	default:
		return fmt.Errorf("%w: %q", ErrInvalidChoice, choice)
	}
	c.info.Status = next
	c.info.Choice = choice
	at := now
	c.info.RespondedAt = &at
	return nil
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
	return out
}
