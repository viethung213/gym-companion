package checkin

import "errors"

var (
	// ErrNotPending indicates the check-in has already been answered or withdrawn.
	ErrNotPending = errors.New("check-in is not pending")
	// ErrInvalidChoice indicates the choice is not valid for this check-in kind.
	ErrInvalidChoice = errors.New("invalid check-in choice")
	// ErrInvalidCheckIn indicates the check-in fails validation.
	ErrInvalidCheckIn = errors.New("invalid check-in")
	// ErrNotFound indicates no check-in matches the lookup.
	ErrNotFound = errors.New("check-in not found")
	// ErrOpenCheckInExists indicates the user already has a pending check-in.
	ErrOpenCheckInExists = errors.New("an open check-in already exists")
	// ErrSlotGone indicates the proposed slot is no longer in the profile.
	ErrSlotGone = errors.New("check-in slot is no longer in the profile")
)
