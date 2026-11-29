// Package checkin holds the pure rules behind coaching check-ins.
package checkin

import (
	"sort"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// StreakLength is how many consecutive missed sessions trigger a check-in.
const StreakLength = 3

// SessionRecord is the slice of a session plan the check-in rules need.
type SessionRecord struct {
	SessionPlanID  string
	Date           time.Time // calendar date, midnight UTC (roadmap.CalendarDate)
	SlotTime       string
	Status         roadmap.SessionPlanStatus
	Source         roadmap.SessionPlanSource
	StoppedForPain bool
	CompletedAt    *time.Time
}

// RecordOf projects a session plan into a SessionRecord.
func RecordOf(s *roadmap.SessionPlan) SessionRecord {
	info := s.Info()
	return SessionRecord{
		SessionPlanID:  info.SessionPlanID,
		Date:           info.ScheduledDate,
		SlotTime:       info.SlotTime,
		Status:         info.Status,
		Source:         info.Source,
		StoppedForPain: s.StoppedForPain(),
		CompletedAt:    info.CompletedAt,
	}
}

// IsMissed reports whether the session counts as missed on the calendar date today.
func IsMissed(r *SessionRecord, today time.Time) bool {
	switch r.Status {
	case roadmap.SessionPlanStatusSkipped:
		return true
	case roadmap.SessionPlanStatusAborted:
		return !r.StoppedForPain
	case roadmap.SessionPlanStatusPending:
		return dateBefore(r.Date, today)
	default:
		return false
	}
}

// MissedStreak returns the last StreakLength past scheduled sessions when all are missed.
func MissedStreak(history []SessionRecord, today time.Time) ([]SessionRecord, bool) {
	eligible := make([]SessionRecord, 0, len(history))
	for _, r := range history {
		if r.Source != roadmap.SessionPlanSourceScheduled || r.StoppedForPain {
			continue
		}
		if !dateBefore(r.Date, today) {
			continue
		}
		eligible = append(eligible, r)
	}
	if len(eligible) < StreakLength {
		return nil, false
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		if !eligible[i].Date.Equal(eligible[j].Date) {
			return eligible[i].Date.Before(eligible[j].Date)
		}
		return eligible[i].SlotTime < eligible[j].SlotTime
	})
	last := eligible[len(eligible)-StreakLength:]
	for _, r := range last {
		if !IsMissed(&r, today) {
			return nil, false
		}
	}
	return last, true
}

func dateBefore(d, today time.Time) bool {
	dy, dm, dd := d.Date()
	ty, tm, td := today.Date()
	return time.Date(dy, dm, dd, 0, 0, 0, 0, time.UTC).
		Before(time.Date(ty, tm, td, 0, 0, 0, 0, time.UTC))
}

// RecordsOf projects every session of the roadmaps, in order, into SessionRecords.
func RecordsOf(roadmaps ...*roadmap.Roadmap) []SessionRecord {
	var out []SessionRecord
	for _, rm := range roadmaps {
		for _, w := range rm.Weeks() {
			for _, d := range w.Days() {
				for _, s := range d.Sessions() {
					out = append(out, RecordOf(s))
				}
			}
		}
	}
	return out
}

// trainedSince reports whether any session, of any source, was completed after since.
func trainedSince(history []SessionRecord, since time.Time) bool {
	for _, r := range history {
		if r.Status == roadmap.SessionPlanStatusCompleted && r.CompletedAt != nil && r.CompletedAt.After(since) {
			return true
		}
	}
	return false
}
