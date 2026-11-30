package entity

import "time"

// Invite is an open challenge: whoever accepts it first plays the inviter.
type Invite struct {
	Code      string
	InviterID string
	// InviteeID is the follower picked for an in-app notification; anyone with the link may accept.
	InviteeID string
	CreatedAt time.Time
	ExpiresAt time.Time
}

type InviteOutcome string

const (
	InviteOpen      InviteOutcome = "OPEN"
	InviteClaimed   InviteOutcome = "CLAIMED"
	InviteMatched   InviteOutcome = "MATCHED"
	InviteCancelled InviteOutcome = "CANCELLED"
	InviteReplaced  InviteOutcome = "REPLACED"
	InviteFailed    InviteOutcome = "ERROR"
)

type InviteResult struct {
	InviterID  string
	AcceptorID string
	MatchID    string
	ExpiresAt  time.Time
	Status     InviteOutcome
}
