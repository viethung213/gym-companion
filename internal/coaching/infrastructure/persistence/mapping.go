package persistence

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

// ---------- Roadmap ----------
func toRoadmapRecord(r *roadmap.Roadmap) roadmapRecord {
	if r == nil {
		return roadmapRecord{}
	}

	info := r.Info()

	var dueSince sql.NullTime
	var dueReason string
	if d := info.RegenerationDue; d != nil {
		dueSince, dueReason = sql.NullTime{Time: d.ChangedAt, Valid: true}, d.Reason
	}

	return roadmapRecord{
		RegenerateDueSince: dueSince,

		RegenerateReason: dueReason,

		RoadmapID: info.RoadmapID,

		UserID: info.UserID,

		Status: string(info.Status),

		StartDate: info.StartDate,

		EndDate: info.EndDate,

		CreatedAt: info.CreatedAt,

		UpdatedAt: info.UpdatedAt,

		Timezone: cmp.Or(info.Timezone, roadmap.DefaultTimezone),

		Version: info.Version,
	}
}

func fromRoadmapRecord(rec *roadmapRecord, weeks []*roadmap.WeekPlan) (*roadmap.Roadmap, error) {
	if rec == nil {
		return nil, errors.New("nil roadmapRecord")
	}

	return roadmap.RehydrateRoadmap(&roadmap.Info{
		RoadmapID:       rec.RoadmapID,
		UserID:          rec.UserID,
		Status:          roadmap.Status(rec.Status),
		StartDate:       rec.StartDate,
		EndDate:         rec.EndDate,
		CreatedAt:       rec.CreatedAt,
		UpdatedAt:       rec.UpdatedAt,
		Timezone:        rec.Timezone,
		Version:         rec.Version,
		RegenerationDue: regenerationDueFrom(rec),
	}, weeks)
}

// regenerationDueFrom reads the waiting profile change, nil when none.
func regenerationDueFrom(rec *roadmapRecord) *roadmap.RegenerationDue {
	if !rec.RegenerateDueSince.Valid {
		return nil
	}
	return &roadmap.RegenerationDue{ChangedAt: rec.RegenerateDueSince.Time, Reason: rec.RegenerateReason}
}

// ---------- WeekPlan ----------
func toWeekPlanRecord(w *roadmap.WeekPlan) weekPlanRecord {
	if w == nil {
		return weekPlanRecord{}
	}

	info := w.Info()

	return weekPlanRecord{
		WeekPlanID: info.WeekPlanID,

		RoadmapID: info.RoadmapID,

		UserID: info.UserID,

		WeekNumber: int16(info.WeekNumber),

		Phase: string(info.Phase),

		TargetRPE: info.TargetRPE,

		StartDate: info.StartDate,

		EndDate: info.EndDate,

		MuscleSplitType: info.MuscleSplitType,

		ReviewedAt: info.ReviewedAt,
	}
}

func fromWeekPlanRecord(rec *weekPlanRecord, days []*roadmap.DayPlan) (*roadmap.WeekPlan, error) {
	if rec == nil {
		return nil, errors.New("nil weekPlanRecord")
	}

	return roadmap.RehydrateWeekPlan(&roadmap.WeekPlanInfo{
		WeekPlanID:      rec.WeekPlanID,
		RoadmapID:       rec.RoadmapID,
		UserID:          rec.UserID,
		WeekNumber:      int32(rec.WeekNumber),
		Phase:           roadmap.Phase(rec.Phase),
		TargetRPE:       rec.TargetRPE,
		StartDate:       rec.StartDate,
		EndDate:         rec.EndDate,
		MuscleSplitType: rec.MuscleSplitType,
		ReviewedAt:      rec.ReviewedAt,
	}, days)
}

// ---------- DayPlan ----------
func toDayPlanRecord(d *roadmap.DayPlan) dayPlanRecord {
	if d == nil {
		return dayPlanRecord{}
	}

	info := d.Info()

	return dayPlanRecord{
		DayPlanID: info.DayPlanID,

		WeekPlanID: info.WeekPlanID,

		RoadmapID: info.RoadmapID,

		UserID: info.UserID,

		ScheduledDate: info.ScheduledDate,
	}
}

func fromDayPlanRecord(rec *dayPlanRecord, sessions []*roadmap.SessionPlan) (*roadmap.DayPlan, error) {
	if rec == nil {
		return nil, errors.New("nil dayPlanRecord")
	}

	return roadmap.RehydrateDayPlan(&roadmap.DayPlanInfo{
		DayPlanID:     rec.DayPlanID,
		WeekPlanID:    rec.WeekPlanID,
		RoadmapID:     rec.RoadmapID,
		UserID:        rec.UserID,
		ScheduledDate: rec.ScheduledDate,
	}, sessions)
}

// ---------- SessionPlan ----------
func toSessionPlanRecord(s *roadmap.SessionPlan, locale i18n.Locale) (sessionPlanRecord, error) {
	if s == nil {
		return sessionPlanRecord{}, errors.New("nil SessionPlan")
	}

	info := s.Info()

	prescBytes, err := marshalLocalizedPrescription(info.Prescription, locale)

	if err != nil {
		return sessionPlanRecord{}, fmt.Errorf("marshal prescription: %w", err)
	}

	musclesBytes, err := json.Marshal(info.TargetMuscleGroups)

	if err != nil {
		return sessionPlanRecord{}, fmt.Errorf("marshal muscle groups: %w", err)
	}

	reasoningBytes, err := i18n.SingleLocaleText(locale, info.Reasoning).MarshalJSONB()
	if err != nil {
		return sessionPlanRecord{}, fmt.Errorf("marshal reasoning: %w", err)
	}

	rec := sessionPlanRecord{
		SessionPlanID: info.SessionPlanID,

		DayPlanID: toNullString(info.DayPlanID),

		WeekPlanID: toNullString(info.WeekPlanID),

		RoadmapID: toNullString(info.RoadmapID),

		UserID: info.UserID,

		ScheduledDate: info.ScheduledDate,

		SlotTime: info.SlotTime,

		EstimatedDurationMinutes: info.EstimatedDurationMinutes,

		Status: string(info.Status),

		Source: string(info.Source),

		Kind: string(info.Kind),

		TargetMuscleGroups: musclesBytes,

		Prescription: prescBytes,

		Reasoning: reasoningBytes,

		GeneratedAt: info.GeneratedAt,
	}

	if info.CompletedAt != nil {
		rec.CompletedAt = sql.NullTime{Time: *info.CompletedAt, Valid: true}
	}

	if info.EasedAt != nil {
		rec.EasedAt = sql.NullTime{Time: *info.EasedAt, Valid: true}
	}

	if info.SessionSCR != nil {
		rec.SessionSCR = sql.NullFloat64{Float64: float64(*info.SessionSCR), Valid: true}
	}

	if info.SessionDeltaRPE != nil {
		rec.SessionDeltaRPE = sql.NullFloat64{Float64: float64(*info.SessionDeltaRPE), Valid: true}
	}

	rec.AbortReason = info.AbortReason

	return rec, nil
}

func fromSessionPlanRecord(rec *sessionPlanRecord, locale i18n.Locale) (*roadmap.SessionPlan, error) {
	if rec == nil {
		return nil, errors.New("nil sessionPlanRecord")
	}

	presc, err := unmarshalLocalizedPrescription(rec.Prescription, locale)
	if err != nil {
		return nil, err
	}

	var muscles []string

	if len(rec.TargetMuscleGroups) > 0 {
		if err := json.Unmarshal(rec.TargetMuscleGroups, &muscles); err != nil {
			return nil, fmt.Errorf("unmarshal muscle groups: %w", err)
		}
	}

	info := roadmap.SessionPlanInfo{
		SessionPlanID: rec.SessionPlanID,

		DayPlanID: fromNullString(rec.DayPlanID),

		WeekPlanID: fromNullString(rec.WeekPlanID),

		RoadmapID: fromNullString(rec.RoadmapID),

		UserID: rec.UserID,

		ScheduledDate: rec.ScheduledDate,

		SlotTime: rec.SlotTime,

		EstimatedDurationMinutes: rec.EstimatedDurationMinutes,

		Status: roadmap.SessionPlanStatus(rec.Status),

		Source: roadmap.SessionPlanSource(rec.Source),
		Kind:   roadmap.SessionKind(rec.Kind),

		TargetMuscleGroups: muscles,

		Prescription: presc,

		Reasoning: i18n.ParseLocalizedText(rec.Reasoning).Resolve(locale),

		GeneratedAt: rec.GeneratedAt,
	}

	if rec.CompletedAt.Valid {
		t := rec.CompletedAt.Time

		info.CompletedAt = &t
	}

	if rec.EasedAt.Valid {
		t := rec.EasedAt.Time

		info.EasedAt = &t
	}

	if rec.SessionSCR.Valid {
		v := float32(rec.SessionSCR.Float64)

		info.SessionSCR = &v
	}

	if rec.SessionDeltaRPE.Valid {
		v := float32(rec.SessionDeltaRPE.Float64)

		info.SessionDeltaRPE = &v
	}

	info.AbortReason = rec.AbortReason

	return roadmap.RehydrateSessionPlan(&info)
}

func toNullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func fromNullString(ns sql.NullString) string {
	if !ns.Valid {
		return ""
	}
	return ns.String
}
