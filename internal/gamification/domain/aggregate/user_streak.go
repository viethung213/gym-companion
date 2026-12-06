package aggregate

import (
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/domain/event"
	"github.com/viethung213/gym-companion/internal/gamification/domain/vo"
)

var (
	// ErrInvalidDateFormat indicates an activity date not conforming to YYYY-MM-DD.
	ErrInvalidDateFormat = errors.New("invalid activity date format, must be YYYY-MM-DD")
	// ErrFutureActivityDate indicates an activity date in the future.
	ErrFutureActivityDate = errors.New("activity date cannot be in the future")
	// ErrStreakNotRepairable indicates the streak cannot currently be repaired with FitCoins.
	ErrStreakNotRepairable = errors.New("streak is not eligible for repair")
)

// StreakRepairEligibility describes whether a broken streak can currently be repaired with FitCoins.
type StreakRepairEligibility struct {
	CanRepair        bool
	MissedDays       int32
	RepairableStreak int32
	RepairCost       int64
	MissedDates      []string
}

// StreakDisplayStatus represents the read-only virtual streak state for a calendar date (ADR-0001).
type StreakDisplayStatus struct {
	CurrentStreak int32
	IsActiveToday bool
	Eligibility   StreakRepairEligibility
}

// UserStreak is the aggregate root managing the user's consecutive active days.
type UserStreak struct {
	userID           string
	currentStreak    int32
	longestStreak    int32
	lastActivityDate string // YYYY-MM-DD
	updatedAt        time.Time
}

// NewUserStreak constructs a new UserStreak aggregate with 0 days.
func NewUserStreak(userID string) (*UserStreak, error) {
	if userID == "" {
		return nil, ErrEmptyUserID
	}
	return &UserStreak{
		userID:           userID,
		currentStreak:    0,
		longestStreak:    0,
		lastActivityDate: "",
		updatedAt:        time.Now().UTC(),
	}, nil
}

// ReconstituteUserStreak reassembles a UserStreak aggregate from persistence.
func ReconstituteUserStreak(
	userID string,
	currentStreak int32,
	longestStreak int32,
	lastActivityDate string,
	updatedAt time.Time,
) *UserStreak {
	return &UserStreak{
		userID:           userID,
		currentStreak:    currentStreak,
		longestStreak:    longestStreak,
		lastActivityDate: lastActivityDate,
		updatedAt:        updatedAt,
	}
}

// UserID returns the aggregate identifier.
func (s *UserStreak) UserID() string {
	return s.userID
}

// CurrentStreak returns the current consecutive active days.
func (s *UserStreak) CurrentStreak() int32 {
	return s.currentStreak
}

// LongestStreak returns the user's lifetime record streak.
func (s *UserStreak) LongestStreak() int32 {
	return s.longestStreak
}

// LastActivityDate returns the date string (YYYY-MM-DD) of the last recorded activity.
func (s *UserStreak) LastActivityDate() string {
	return s.lastActivityDate
}

// UpdatedAt returns the timestamp when the streak was last modified.
func (s *UserStreak) UpdatedAt() time.Time {
	return s.updatedAt
}

// RecordActivity processes an activity on a specific local date and advances or resets the streak.
func (s *UserStreak) RecordActivity(
	activityDate string,
	activityType string,
	recordedAt time.Time,
) ([]event.Event, error) {
	parsedActivity, err := time.Parse("2006-01-02", activityDate)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDateFormat, err)
	}

	// Reject activity dates more than 1 day in the future (allowing +1 day for timezone transitions)
	maxAllowedDate := recordedAt.UTC().Add(24 * time.Hour)
	if parsedActivity.After(maxAllowedDate) {
		return nil, ErrFutureActivityDate
	}

	// 1. First activity ever
	if s.lastActivityDate == "" {
		s.currentStreak = 1
		s.longestStreak = 1
		s.lastActivityDate = activityDate
		s.updatedAt = recordedAt.UTC()

		return []event.Event{
			&event.StreakAdvanced{
				UserID:        s.userID,
				NewStreak:     1,
				LongestStreak: 1,
				ActivityDate:  activityDate,
				ActivityType:  activityType,
				AdvancedAt:    recordedAt,
			},
		}, nil
	}

	parsedLast, err := time.Parse("2006-01-02", s.lastActivityDate)
	if err != nil {
		return nil, fmt.Errorf("corrupt last_activity_date: %w", err)
	}

	daysDiff := daysBetween(parsedLast, parsedActivity)

	// 2. Same day or past activity -> Idempotent no-op
	if daysDiff <= 0 {
		return nil, nil
	}

	// 3. Consecutive day (daysDiff == 1) -> Advance streak
	if daysDiff == 1 {
		s.currentStreak++
		if s.currentStreak > s.longestStreak {
			s.longestStreak = s.currentStreak
		}
		s.lastActivityDate = activityDate
		s.updatedAt = recordedAt.UTC()

		events := []event.Event{
			&event.StreakAdvanced{
				UserID:        s.userID,
				NewStreak:     s.currentStreak,
				LongestStreak: s.longestStreak,
				ActivityDate:  activityDate,
				ActivityType:  activityType,
				AdvancedAt:    recordedAt,
			},
		}

		if isMilestone(s.currentStreak) {
			events = append(events, &event.StreakMilestoneReached{
				UserID:        s.userID,
				MilestoneDays: s.currentStreak,
				ReachedAt:     recordedAt,
			})
		}

		return events, nil
	}

	// 4. Broken streak (daysDiff >= 2) -> Lazy reset to 1
	oldStreak := s.currentStreak
	s.currentStreak = 1
	s.lastActivityDate = activityDate
	s.updatedAt = recordedAt.UTC()

	return []event.Event{
		&event.StreakReset{
			UserID:         s.userID,
			PreviousStreak: oldStreak,
			ResetDate:      activityDate,
			ResetAt:        recordedAt,
		},
		&event.StreakAdvanced{
			UserID:        s.userID,
			NewStreak:     1,
			LongestStreak: s.longestStreak,
			ActivityDate:  activityDate,
			ActivityType:  activityType,
			AdvancedAt:    recordedAt,
		},
	}, nil
}

// DisplayStatus computes the virtual streak display and repair eligibility for currentDate
// (YYYY-MM-DD) without mutating aggregate state (ADR-0001).
func (s *UserStreak) DisplayStatus(currentDate string) StreakDisplayStatus {
	if s == nil {
		return StreakDisplayStatus{}
	}

	currentStreak := s.currentStreak
	isActiveToday := false

	if currentDate != "" && s.lastActivityDate != "" {
		lastDate, errLast := time.Parse("2006-01-02", s.lastActivityDate)
		currDate, errCurr := time.Parse("2006-01-02", currentDate)
		if errLast == nil && errCurr == nil {
			daysDiff := daysBetween(lastDate, currDate)
			if daysDiff <= 0 {
				isActiveToday = true
			} else if daysDiff >= 2 {
				currentStreak = 0
			}
		} else if s.lastActivityDate >= currentDate {
			isActiveToday = true
		}
	}

	return StreakDisplayStatus{
		CurrentStreak: currentStreak,
		IsActiveToday: isActiveToday,
		Eligibility:   s.RepairEligibility(currentDate),
	}
}

// RepairEligibility evaluates whether the streak was missed by 1..MaxRepairableMissedDays days
// prior to currentDate (YYYY-MM-DD) and can be restored before any new activity is logged today.
func (s *UserStreak) RepairEligibility(currentDate string) StreakRepairEligibility {
	if s == nil || s.currentStreak <= 0 || s.lastActivityDate == "" || currentDate == "" {
		return StreakRepairEligibility{}
	}

	parsedLast, errLast := time.Parse("2006-01-02", s.lastActivityDate)
	parsedCurr, errCurr := time.Parse("2006-01-02", currentDate)
	if errLast != nil || errCurr != nil {
		return StreakRepairEligibility{}
	}

	daysDiff := daysBetween(parsedLast, parsedCurr)
	missedDays := int32(daysDiff - 1)
	if missedDays < 1 || missedDays > vo.MaxRepairableMissedDays {
		return StreakRepairEligibility{}
	}

	missedDates := make([]string, 0, missedDays)
	for i := 1; i <= int(missedDays); i++ {
		missedDates = append(missedDates, parsedLast.AddDate(0, 0, i).Format("2006-01-02"))
	}

	return StreakRepairEligibility{
		CanRepair:        true,
		MissedDays:       missedDays,
		RepairableStreak: s.currentStreak,
		RepairCost:       int64(missedDays) * vo.StreakRepairCostPerDay,
		MissedDates:      missedDates,
	}
}

// RepairMissedDays bridges 1..MaxRepairableMissedDays consecutive missed days up to yesterday,
// preserving currentStreak so the next activity today advances the streak naturally.
func (s *UserStreak) RepairMissedDays(
	currentDate string,
	repairedAt time.Time,
) (StreakRepairEligibility, error) {
	if _, err := time.Parse("2006-01-02", currentDate); err != nil {
		return StreakRepairEligibility{}, fmt.Errorf("%w: %w", ErrInvalidDateFormat, err)
	}

	eligibility := s.RepairEligibility(currentDate)
	if !eligibility.CanRepair {
		return StreakRepairEligibility{}, ErrStreakNotRepairable
	}

	if repairedAt.IsZero() {
		repairedAt = time.Now().UTC()
	}

	s.lastActivityDate = eligibility.MissedDates[len(eligibility.MissedDates)-1]
	s.updatedAt = repairedAt.UTC()
	return eligibility, nil
}

func daysBetween(d1, d2 time.Time) int {
	t1 := time.Date(d1.Year(), d1.Month(), d1.Day(), 0, 0, 0, 0, time.UTC)
	t2 := time.Date(d2.Year(), d2.Month(), d2.Day(), 0, 0, 0, 0, time.UTC)
	return int(t2.Sub(t1).Hours() / 24)
}

func isMilestone(days int32) bool {
	switch days {
	case 7, 14, 30, 50, 100, 365:
		return true
	default:
		return false
	}
}
