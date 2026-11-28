package checkin

import "errors"

var (
	// ErrNotPending indicates the check-in has already been answered or expired.
	ErrNotPending = errors.New("check-in is not pending")
	// ErrExpired indicates the check-in lifetime has elapsed.
	ErrExpired = errors.New("check-in has expired")
	// ErrInvalidChoice indicates the choice is not valid for this check-in kind.
	ErrInvalidChoice = errors.New("invalid check-in choice")
	// ErrInvalidCheckIn indicates the check-in fails validation.
	ErrInvalidCheckIn = errors.New("invalid check-in")
	// ErrNotFound indicates no check-in matches the lookup.
	ErrNotFound = errors.New("check-in not found")
	// ErrOpenCheckInExists indicates the user already has a pending check-in.
	ErrOpenCheckInExists = errors.New("an open check-in already exists")
)
