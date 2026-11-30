package valueobject

import (
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
)

// MatchSource tells how a match was formed.
type MatchSource string

const (
	// MatchSourceQueue is a match formed by the public matchmaking queue (or its bot fallback).
	MatchSourceQueue MatchSource = "QUEUE"
	// MatchSourceInvite is a match formed by accepting a friend's invite link.
	MatchSourceInvite MatchSource = "INVITE"
)

const (
	queueCheckInWindow  = 60 * time.Second
	inviteCheckInWindow = 180 * time.Second
)

// NewMatchSource parses a stored source; an empty value is a row written before sources existed.
func NewMatchSource(s string) (MatchSource, error) {
	if s == "" {
		return MatchSourceQueue, nil
	}
	src := MatchSource(s)
	if !src.IsValid() {
		return MatchSourceQueue, derror.ErrInvalidMatchSource
	}
	return src, nil
}

func (s MatchSource) String() string {
	return string(s)
}

func (s MatchSource) IsValid() bool {
	return s == MatchSourceQueue || s == MatchSourceInvite
}

// CheckInWindow is how long both players have to enter the arena. An inviter usually leaves
// the app to send the link, so invite matches wait longer.
func (s MatchSource) CheckInWindow() time.Duration {
	if s == MatchSourceInvite {
		return inviteCheckInWindow
	}
	return queueCheckInWindow
}
