package derror

import "errors"

var (
	ErrProfileNotFound     = errors.New("user profile not found")
	ErrInvalidBiological   = errors.New("invalid biological metrics: weight, height, or age out of range")
	ErrInjuryNotFound      = errors.New("injury not found")
	ErrInjuryAlreadyActive = errors.New("injury is already active for this region")
	ErrInjuryAlreadyClosed = errors.New("injury has already been marked as recovered")
	ErrInvalidMetric       = errors.New("invalid metric values")
	ErrEmptyIdentityUpdate = errors.New("at least one of full_name or avatar_url must be provided")
	ErrInvalidFullName     = errors.New("full name cannot exceed 100 characters")
	ErrInvalidTaxonomy     = errors.New("invalid taxonomy value")
	ErrInvalidTimezone     = errors.New("invalid IANA time zone")
	ErrTooManyWorkoutSlots = errors.New("too many weekly workout slots")
	// ErrWorkoutSlotNotFound: the slot to replace is not among the weekly slots.
	ErrWorkoutSlotNotFound = errors.New("workout slot not found")
	// ErrLastWorkoutSlot: the only weekly slot cannot be removed.
	ErrLastWorkoutSlot = errors.New("cannot remove the last workout slot")
	// ErrDuplicateWorkoutSlot: the new slot is already among the weekly slots.
	ErrDuplicateWorkoutSlot = errors.New("workout slot already selected")
	// ErrInvalidWorkoutSlot: the slot is not a day and an HH:MM start, e.g. "wed:17:30-19:00".
	ErrInvalidWorkoutSlot = errors.New("invalid workout slot")
	// ErrInvalidImageContentType: only JPEG, PNG and WebP images are accepted for upload.
	ErrInvalidImageContentType = errors.New("image must be JPEG, PNG or WebP")
)
