package derror

import "errors"

// Domain Business Errors for Solo Match Bounded Context.
var (
	// Solo Match Aggregate Errors
	ErrMatchNotActive                = errors.New("match is not active")
	ErrMatchNotPendingReady          = errors.New("match is not in pending ready status")
	ErrMatchNotEligibleForActivation = errors.New("match is not eligible for room activation")
	ErrParticipantNotFound           = errors.New("participant not found in match")
	ErrMatchNotTimedOutYet           = errors.New("match has not timed out yet")
	ErrInvalidParticipantCount       = errors.New("solo match must have exactly two participants")
	ErrSoloMatchNotFound             = errors.New("solo match not found")
	ErrActiveMatchNotFound           = errors.New("active match not found")
	ErrActiveMatchAlreadyExists      = errors.New("user already has an active match in progress")
	ErrEmptyMatchID                  = errors.New("match id cannot be empty")

	// Matchmaking Ticket Errors
	ErrEmptyTicketID      = errors.New("ticket id cannot be empty")
	ErrUserAlreadyInQueue = errors.New("user is already in matchmaking queue")

	// Participant & User Snapshot Errors
	ErrEmptyParticipantID  = errors.New("participant id cannot be empty")
	ErrParticipantFinished = errors.New("participant already finished")
	ErrEmptyUserID         = errors.New("user id cannot be empty")
	ErrBotCannotForfeit    = errors.New("bot cannot forfeit match")
	ErrNoBotAvailable      = errors.New("no active bot available")

	// Value Object Errors
	ErrNegativeScore          = errors.New("score cannot be negative")
	ErrInvalidMatchStatus     = errors.New("invalid match status")
	ErrInvalidMatchSource     = errors.New("invalid match source")
	ErrUserBusy               = errors.New("user is being placed into another match")
	ErrInviteNotFound         = errors.New("invite not found or no longer open")
	ErrInviteSelf             = errors.New("cannot accept your own invite")
	ErrInviterBusy            = errors.New("the inviter is in another match")
	ErrInviteRateLimited      = errors.New("too many invites, try again later")
	ErrInviteRecipientChanged = errors.New("an open invite already has a different recipient")
	ErrInviteOpen             = errors.New("you have an open invite")
	ErrInviteInconsistent     = errors.New("invite result is inconsistent")
	ErrInviteCodeCollision    = errors.New("invite code already exists")
	ErrInvalidInvitee         = errors.New("invalid invitee")
	ErrInvalidInviteCode      = errors.New("invalid invite code")
	ErrInvalidMatchResult     = errors.New("invalid match result")
	ErrInvalidChallengeType   = errors.New("invalid challenge type")

	// Domain Service (Resolver) Errors
	ErrParticipantsNotCompleted = errors.New("cannot resolve match when participants are not completed")
	ErrNilParticipant           = errors.New("participant cannot be nil")
)
