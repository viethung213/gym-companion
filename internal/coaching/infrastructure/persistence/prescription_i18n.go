package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

type jsonPrescribedExerciseDTO struct {
	ExerciseID       string              `json:"exercise_id"`
	ExerciseName     string              `json:"exercise_name"`
	ExerciseNameI18n *i18n.LocalizedText `json:"exercise_name_i18n,omitempty"`
	TargetSets       int32               `json:"target_sets"`
	TargetReps       int32               `json:"target_reps"`
	TargetWeight     float32             `json:"target_weight"`
	DurationSeconds  int32               `json:"duration_seconds"`
	Notes            string              `json:"notes"`
	NotesI18n        *i18n.LocalizedText `json:"notes_i18n,omitempty"`
	RestSetSec       int32               `json:"rest_set_sec"`
	RestExerciseSec  int32               `json:"rest_exercise_sec"`
	TargetRPE        float32             `json:"target_rpe"`
}

type jsonWorkoutPrescriptionDTO struct {
	WarmUps       []jsonPrescribedExerciseDTO `json:"warm_ups"`
	MainExercises []jsonPrescribedExerciseDTO `json:"main_exercises"`
	CoolDowns     []jsonPrescribedExerciseDTO `json:"cool_downs"`
}

func marshalLocalizedPrescription(p roadmap.WorkoutPrescription, locale i18n.Locale) ([]byte, error) {
	locale = i18n.Normalize(string(locale))
	mapSlice := func(in []roadmap.PrescribedExercise) []jsonPrescribedExerciseDTO {
		if in == nil {
			return nil
		}
		out := make([]jsonPrescribedExerciseDTO, 0, len(in))
		for _, e := range in {
			dto := jsonPrescribedExerciseDTO{
				ExerciseID:      e.ExerciseID,
				ExerciseName:    e.ExerciseName,
				TargetSets:      e.TargetSets,
				TargetReps:      e.TargetReps,
				TargetWeight:    e.TargetWeight,
				DurationSeconds: e.DurationSeconds,
				Notes:           e.Notes,
				RestSetSec:      e.RestSetSec,
				RestExerciseSec: e.RestExerciseSec,
				TargetRPE:       e.TargetRPE,
			}
			if strings.TrimSpace(e.ExerciseName) != "" {
				loc := i18n.SingleLocaleText(locale, e.ExerciseName)
				dto.ExerciseNameI18n = &loc
			}
			if strings.TrimSpace(e.Notes) != "" {
				loc := i18n.SingleLocaleText(locale, e.Notes)
				dto.NotesI18n = &loc
			}
			out = append(out, dto)
		}
		return out
	}

	dto := jsonWorkoutPrescriptionDTO{
		WarmUps:       mapSlice(p.WarmUps),
		MainExercises: mapSlice(p.MainExercises),
		CoolDowns:     mapSlice(p.CoolDowns),
	}
	b, err := json.Marshal(dto)
	if err != nil {
		return nil, fmt.Errorf("marshal localized prescription: %w", err)
	}
	return b, nil
}

func unmarshalLocalizedPrescription(raw []byte, locale i18n.Locale) (roadmap.WorkoutPrescription, error) {
	if len(raw) == 0 {
		return roadmap.WorkoutPrescription{}, nil
	}
	var dto jsonWorkoutPrescriptionDTO
	if err := json.Unmarshal(raw, &dto); err != nil {
		return roadmap.WorkoutPrescription{}, fmt.Errorf("unmarshal prescription: %w", err)
	}
	locale = i18n.Normalize(string(locale))
	mapSlice := func(in []jsonPrescribedExerciseDTO) []roadmap.PrescribedExercise {
		if in == nil {
			return nil
		}
		out := make([]roadmap.PrescribedExercise, 0, len(in))
		for _, e := range in {
			name := e.ExerciseName
			if e.ExerciseNameI18n != nil {
				if resolved := e.ExerciseNameI18n.Resolve(locale); resolved != "" {
					name = resolved
				}
			}
			notes := e.Notes
			if e.NotesI18n != nil {
				if resolved := e.NotesI18n.Resolve(locale); resolved != "" {
					notes = resolved
				}
			}
			out = append(out, roadmap.PrescribedExercise{
				ExerciseID:      e.ExerciseID,
				ExerciseName:    name,
				TargetSets:      e.TargetSets,
				TargetReps:      e.TargetReps,
				TargetWeight:    e.TargetWeight,
				DurationSeconds: e.DurationSeconds,
				Notes:           notes,
				RestSetSec:      e.RestSetSec,
				RestExerciseSec: e.RestExerciseSec,
				TargetRPE:       e.TargetRPE,
			})
		}
		return out
	}

	return roadmap.WorkoutPrescription{
		WarmUps:       mapSlice(dto.WarmUps),
		MainExercises: mapSlice(dto.MainExercises),
		CoolDowns:     mapSlice(dto.CoolDowns),
	}, nil
}

// localizeSessionRecordsBatch ensures every session's reasoning and prescription
// (exercise names + notes) contain targetLocale using the shared BatchLocalizer.
func localizeSessionRecordsBatch(
	ctx context.Context,
	sRecs []sessionPlanRecord,
	sourceLocale i18n.Locale,
	targetLocale i18n.Locale,
	translator i18n.TextTranslator,
) (updatedReasoning, updatedPrescription map[int]bool) {
	updatedReasoning = make(map[int]bool)
	updatedPrescription = make(map[int]bool)
	if len(sRecs) == 0 || translator == nil {
		return updatedReasoning, updatedPrescription
	}

	reasonings := make([]i18n.LocalizedText, len(sRecs))
	prescriptions := make([]*jsonWorkoutPrescriptionDTO, len(sRecs))
	batch := i18n.NewBatchLocalizer(sourceLocale, targetLocale, translator)

	for i := range sRecs {
		idx := i
		reasonings[idx] = i18n.ParseLocalizedText(sRecs[idx].Reasoning)
		batch.AddValue(&reasonings[idx], func() { updatedReasoning[idx] = true })

		if len(sRecs[idx].Prescription) == 0 {
			continue
		}
		var dto jsonWorkoutPrescriptionDTO
		if err := json.Unmarshal(sRecs[idx].Prescription, &dto); err != nil {
			continue
		}
		prescriptions[idx] = &dto
		markPresc := func() { updatedPrescription[idx] = true }
		for _, group := range [][]jsonPrescribedExerciseDTO{dto.WarmUps, dto.MainExercises, dto.CoolDowns} {
			for j := range group {
				batch.AddText(&group[j].ExerciseNameI18n, group[j].ExerciseName, markPresc)
				batch.AddText(&group[j].NotesI18n, group[j].Notes, markPresc)
			}
		}
	}

	if !batch.Execute(ctx) {
		return updatedReasoning, updatedPrescription
	}

	for idx := range updatedReasoning {
		if b, err := reasonings[idx].MarshalJSONB(); err == nil {
			sRecs[idx].Reasoning = b
		}
	}
	for idx := range updatedPrescription {
		if b, err := json.Marshal(prescriptions[idx]); err == nil {
			sRecs[idx].Prescription = b
		}
	}

	return updatedReasoning, updatedPrescription
}
