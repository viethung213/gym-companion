package aggregate

import (
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/domain/event"
)

const ProtectedStreakDay = "FREEZE"

type StreakDay struct {
	Date     string
	Activity string
}

type StreakDayCount struct {
	Date   string
	Before int32
	After  int32
}

// ReplayResolvedDays recalculates the affected suffix from the checkpoint before the first day.
func (s *UserStreak) ReplayResolvedDays(
	days []StreakDay, before int32, now time.Time,
) ([]StreakDayCount, error) {
	count := before
	longest, lastActive := s.longestStreak, s.lastActivityDate
	var previous time.Time
	result := make([]StreakDayCount, 0, len(days))
	for _, day := range days {
		date, err := time.Parse(time.DateOnly, day.Date)
		if err != nil {
			return nil, fmt.Errorf("parse replay day: %w", err)
		}
		if !previous.IsZero() && !previous.AddDate(0, 0, 1).Equal(date) {
			count = 0
		}
		position := StreakDayCount{Date: day.Date, Before: count}
		switch day.Activity {
		case "":
			count = 0
		case ProtectedStreakDay:
		default:
			count++
			longest = max(longest, count)
			lastActive = max(lastActive, day.Date)
		}
		position.After = count
		result = append(result, position)
		previous = date
	}
	s.currentStreak = count
	s.longestStreak = longest
	s.lastActivityDate = lastActive
	s.updatedAt = now.UTC()
	return result, nil
}

func (s *UserStreak) ActivityEvents(
	date, activity string, count int32, occurredAt time.Time,
) []event.Event {
	events := []event.Event{s.streakAdvanced(date, activity, count, occurredAt)}
	if isMilestone(count) {
		events = append(events, &event.StreakMilestoneReached{
			UserID: s.userID, MilestoneDays: count, ReachedAt: occurredAt,
		})
	}
	return events
}

// ReconciledActivityEvents awards thresholds newly reached on the corrected streak.
func (s *UserStreak) ReconciledActivityEvents(
	days []StreakDay, original, corrected []StreakDayCount, occurredAt time.Time,
) []event.Event {
	first := days[0]
	events := []event.Event{s.streakAdvanced(first.Date, first.Activity, corrected[0].After, occurredAt)}
	alreadyReached := make(map[int32]bool)
	var milestones []int32
	for i, day := range days {
		if corrected[i].After == 0 || (i > 0 && corrected[i].Before == 0) {
			break
		}
		if day.Activity == "" || day.Activity == ProtectedStreakDay {
			continue
		}
		if i > 0 && isMilestone(original[i].After) && original[i].After > original[i].Before {
			alreadyReached[original[i].After] = true
		}
		if isMilestone(corrected[i].After) {
			milestones = append(milestones, corrected[i].After)
		}
	}
	for _, count := range milestones {
		if !alreadyReached[count] {
			events = append(events, &event.StreakMilestoneReached{
				UserID: s.userID, MilestoneDays: count, ReachedAt: occurredAt,
			})
		}
	}
	return events
}

func (s *UserStreak) streakAdvanced(date, activity string, count int32, occurredAt time.Time) *event.StreakAdvanced {
	return &event.StreakAdvanced{
		UserID: s.userID, NewStreak: count, LongestStreak: s.longestStreak,
		ActivityDate: date, ActivityType: activity, AdvancedAt: occurredAt,
	}
}
