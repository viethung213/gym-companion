package persistence

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

func TestSessionPlanRecord_MappingRoundTrip(t *testing.T) {
	now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	info := roadmap.SessionPlanInfo{
		SessionPlanID:            "sp-solo-1",
		DayPlanID:                "dp-1",
		WeekPlanID:               "wp-1",
		RoadmapID:                "rm-1",
		UserID:                   "user-1",
		ScheduledDate:            time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
		SlotTime:                 "08:00-09:00",
		EstimatedDurationMinutes: 45,
		Status:                   roadmap.SessionPlanStatusPending,
		Source:                   roadmap.SessionPlanSourceSoloMatch,
		TargetMuscleGroups:       []string{"Chest", "Triceps"},
		Reasoning:                "Solo match vs player 2",
		GeneratedAt:              now,
	}

	sp, err := roadmap.RehydrateSessionPlan(&info)
	if err != nil {
		t.Fatalf("unexpected rehydrate error: %v", err)
	}

	rec, err := toSessionPlanRecord(sp, i18n.LocaleEN)
	if err != nil {
		t.Fatalf("toSessionPlanRecord failed: %v", err)
	}

	if got, want := rec.Source, "SOLO_MATCH"; got != want {
		t.Errorf("record Source = %q, want %q", got, want)
	}

	restored, err := fromSessionPlanRecord(&rec, i18n.LocaleEN)
	if err != nil {
		t.Fatalf("fromSessionPlanRecord failed: %v", err)
	}

	if got, want := restored.Info().Source, roadmap.SessionPlanSourceSoloMatch; got != want {
		t.Errorf("restored Source = %q, want %q", got, want)
	}
}

func TestSessionPlanMapping_EasedAtRoundTrip(t *testing.T) {
	eased := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	for name, at := range map[string]*time.Time{"eased": &eased, "not eased": nil} {
		sp, err := roadmap.RehydrateSessionPlan(&roadmap.SessionPlanInfo{
			SessionPlanID: "sp-1", DayPlanID: "dp-1", UserID: "user-1", EasedAt: at,
			ScheduledDate: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
			Status:        roadmap.SessionPlanStatusPending, Source: roadmap.SessionPlanSourceScheduled,
		})
		if err != nil {
			t.Fatalf("%s: rehydrate: %v", name, err)
		}
		rec, err := toSessionPlanRecord(sp, i18n.LocaleEN)
		if err != nil {
			t.Fatalf("%s: to record: %v", name, err)
		}
		if rec.EasedAt.Valid != (at != nil) {
			t.Errorf("%s: record EasedAt valid = %v", name, rec.EasedAt.Valid)
		}
		restored, err := fromSessionPlanRecord(&rec, i18n.LocaleEN)
		if err != nil {
			t.Fatalf("%s: from record: %v", name, err)
		}
		got := restored.Info().EasedAt
		if (got == nil) != (at == nil) || (at != nil && !got.Equal(*at)) {
			t.Errorf("%s: EasedAt = %v, want %v", name, got, at)
		}
		if restored.Eased() != (at != nil) {
			t.Errorf("%s: Eased() = %v", name, restored.Eased())
		}
	}
}

func TestSessionPlanMapping_StandaloneRoundTrip(t *testing.T) {
	now := time.Date(2026, 8, 3, 10, 0, 0, 0, time.UTC)
	sp, err := roadmap.NewSessionPlan(&roadmap.SessionPlanInfo{
		SessionPlanID:      "sp-standalone-1",
		UserID:             "user-1",
		ScheduledDate:      time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
		Source:             roadmap.SessionPlanSourceAdHoc,
		TargetMuscleGroups: []string{"Chest"},
		Reasoning:          "ad-hoc session created by user",
	}, now)
	if err != nil {
		t.Fatalf("NewSessionPlan() err = %v", err)
	}

	rec, err := toSessionPlanRecord(sp, i18n.LocaleEN)
	if err != nil {
		t.Fatalf("toSessionPlanRecord() err = %v", err)
	}
	if rec.DayPlanID.Valid || rec.WeekPlanID.Valid || rec.RoadmapID.Valid {
		t.Fatalf("parent IDs valid = (%v, %v, %v), want all false",
			rec.DayPlanID.Valid, rec.WeekPlanID.Valid, rec.RoadmapID.Valid)
	}

	restored, err := fromSessionPlanRecord(&rec, i18n.LocaleEN)
	if err != nil {
		t.Fatalf("fromSessionPlanRecord() err = %v", err)
	}
	if !restored.IsStandalone() {
		t.Errorf("restored.IsStandalone() = false, want true")
	}
	if got := restored.Info().Source; got != roadmap.SessionPlanSourceAdHoc {
		t.Errorf("restored Source = %q, want %q", got, roadmap.SessionPlanSourceAdHoc)
	}
}
