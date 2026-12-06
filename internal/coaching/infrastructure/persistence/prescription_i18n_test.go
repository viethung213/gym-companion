package persistence

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

type stubBatchTranslator struct {
	calls        int
	translations map[string]string
}

func (s *stubBatchTranslator) Translate(_ context.Context, text string, _, _ i18n.Locale) (string, error) {
	s.calls++
	if v, ok := s.translations[text]; ok {
		return v, nil
	}
	return text, nil
}

func (s *stubBatchTranslator) TranslateList(_ context.Context, texts []string, _, _ i18n.Locale) ([]string, error) {
	s.calls++
	out := make([]string, len(texts))
	for i, text := range texts {
		if v, ok := s.translations[text]; ok {
			out[i] = v
		} else {
			out[i] = text
		}
	}
	return out, nil
}

func TestLocalizeSessionRecordsBatch_LazyTranslateAndCache(t *testing.T) {
	now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	makeSession := func(id, reasoning string) sessionPlanRecord {
		sp, err := roadmap.RehydrateSessionPlan(&roadmap.SessionPlanInfo{
			SessionPlanID: id,
			DayPlanID:     "dp-1",
			WeekPlanID:    "wp-1",
			RoadmapID:     "rm-1",
			UserID:        "user-1",
			ScheduledDate: now,
			Status:        roadmap.SessionPlanStatusPending,
			Source:        roadmap.SessionPlanSourceScheduled,
			Reasoning:     reasoning,
			Prescription: roadmap.WorkoutPrescription{
				WarmUps: []roadmap.PrescribedExercise{
					{ExerciseID: "ex-1", ExerciseName: "Ankle Circles", Notes: "Rotate slowly"},
				},
				MainExercises: []roadmap.PrescribedExercise{
					{ExerciseID: "ex-2", ExerciseName: "Barbell Squat", Notes: "Keep chest up"},
				},
			},
			GeneratedAt: now,
		})
		if err != nil {
			t.Fatalf("rehydrate: %v", err)
		}
		rec, err := toSessionPlanRecord(sp, i18n.LocaleEN)
		if err != nil {
			t.Fatalf("toSessionPlanRecord: %v", err)
		}
		return rec
	}

	// Two sessions share the same exercises; batch translation should deduplicate them into 1 call.
	recs := []sessionPlanRecord{
		makeSession("sp-1", "Upper body strength focus"),
		makeSession("sp-2", "Lower body strength focus"),
	}

	tr := &stubBatchTranslator{
		translations: map[string]string{
			"Upper body strength focus": "Tập trung sức mạnh thân trên",
			"Lower body strength focus": "Tập trung sức mạnh thân dưới",
			"Ankle Circles":             "Xoay cổ chân",
			"Rotate slowly":             "Xoay chậm rãi",
			"Barbell Squat":             "Gánh đùi với thanh tạ đòn",
			"Keep chest up":             "Giữ ngực thẳng",
		},
	}

	updR, updP := localizeSessionRecordsBatch(context.Background(), recs, i18n.LocaleEN, i18n.LocaleVI, tr)
	if tr.calls != 1 {
		t.Fatalf("expected 1 batched translator call, got %d", tr.calls)
	}
	if !updR[0] || !updR[1] || !updP[0] || !updP[1] {
		t.Fatalf("expected both sessions reasoning and prescription to be marked updated: R=%v P=%v", updR, updP)
	}

	spVI, err := fromSessionPlanRecord(&recs[0], i18n.LocaleVI)
	if err != nil {
		t.Fatalf("fromSessionPlanRecord VI: %v", err)
	}
	if got := spVI.Info().Reasoning; got != "Tập trung sức mạnh thân trên" {
		t.Errorf("VI reasoning = %q", got)
	}
	if got := spVI.Info().Prescription.WarmUps[0].ExerciseName; got != "Xoay cổ chân" {
		t.Errorf("VI warmup name = %q", got)
	}
	if got := spVI.Info().Prescription.MainExercises[0].Notes; got != "Giữ ngực thẳng" {
		t.Errorf("VI main notes = %q", got)
	}

	// Switching back to EN must return original English and trigger 0 translator calls.
	updR2, updP2 := localizeSessionRecordsBatch(context.Background(), recs, i18n.LocaleEN, i18n.LocaleEN, tr)
	if tr.calls != 1 || len(updR2) != 0 || len(updP2) != 0 {
		t.Fatalf("expected 0 extra calls on EN cache hit, calls=%d", tr.calls)
	}
	spEN, err := fromSessionPlanRecord(&recs[0], i18n.LocaleEN)
	if err != nil {
		t.Fatalf("fromSessionPlanRecord EN: %v", err)
	}
	if got := spEN.Info().Prescription.MainExercises[0].ExerciseName; got != "Barbell Squat" {
		t.Errorf("EN main name = %q", got)
	}
}

func TestLocalizeSessionRecordsBatch_LegacyPlainPrescription(t *testing.T) {
	legacyPresc, _ := json.Marshal(roadmap.WorkoutPrescription{
		MainExercises: []roadmap.PrescribedExercise{
			{ExerciseID: "ex-1", ExerciseName: "Bench Press", Notes: "Control descent"},
		},
	})
	recs := []sessionPlanRecord{
		{
			SessionPlanID: "sp-legacy",
			DayPlanID:     toNullString("dp-1"),
			UserID:        "user-1",
			ScheduledDate: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
			Status:        string(roadmap.SessionPlanStatusPending),
			Source:        string(roadmap.SessionPlanSourceScheduled),
			Prescription:  legacyPresc,
			Reasoning:     []byte(`{"en":"Chest day"}`),
		},
	}

	tr := &stubBatchTranslator{
		translations: map[string]string{
			"Chest day":       "Ngày tập ngực",
			"Bench Press":     "Đẩy ngực với thanh tạ đòn",
			"Control descent": "Kiểm soát nhịp hạ tạ",
		},
	}

	_, updP := localizeSessionRecordsBatch(context.Background(), recs, i18n.LocaleEN, i18n.LocaleVI, tr)
	if !updP[0] {
		t.Fatal("expected legacy prescription to be upgraded and translated")
	}

	spVI, err := fromSessionPlanRecord(&recs[0], i18n.LocaleVI)
	if err != nil {
		t.Fatalf("fromSessionPlanRecord: %v", err)
	}
	if got := spVI.Info().Prescription.MainExercises[0].ExerciseName; got != "Đẩy ngực với thanh tạ đòn" {
		t.Errorf("VI legacy exercise name = %q", got)
	}
}
