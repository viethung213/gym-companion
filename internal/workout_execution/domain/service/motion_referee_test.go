package service

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

func makeTestRepRuleV2(restGT, activeLTE float64) *vo.ExerciseMotionRule {
	return &vo.ExerciseMotionRule{
		SchemaVersion: "2.0",
		ExerciseID:    "squat",
		ChallengeType: vo.ChallengeTypeReps,
		RepType:       "counted",
		MinConfidence: 0.25,
		PhaseDetection: &vo.PhaseDetectionConfig{
			Metric: "knee_angle",
			Compute: vo.ComputeSpec{
				Formula: "angle3p(P[11], P[13], P[15])",
			},
			Thresholds: vo.PhaseThresholds{
				Rest:       vo.ThresholdCondition{GT: floatPtr(restGT)},
				Transition: vo.ThresholdCondition{GT: floatPtr(activeLTE), LTE: floatPtr(restGT)},
				Active:     vo.ThresholdCondition{LTE: floatPtr(activeLTE)},
			},
		},
		Rules: []vo.RuleCriterion{
			{
				Metric:    "squat_depth",
				ErrorCode: "ERR_SQUAT_DEPTH",
				Compute:   vo.ComputeSpec{Formula: "angle3p(P[11], P[13], P[15])"},
			},
		},
	}
}

func makeTestDurationRuleV2() *vo.ExerciseMotionRule {
	return &vo.ExerciseMotionRule{
		SchemaVersion: "2.0",
		ExerciseID:    "plank",
		ChallengeType: vo.ChallengeTypeDuration,
		RepType:       "timed",
		MinConfidence: 0.25,
		PhaseDetection: &vo.PhaseDetectionConfig{
			Metric: "body_alignment_angle",
			Compute: vo.ComputeSpec{
				Formula: "min(angle3p(P[5], P[11], P[13]), angle3p(P[11], P[13], P[15]))",
			},
			Thresholds: vo.PhaseThresholds{
				Rest:       vo.ThresholdCondition{LT: floatPtr(130)},
				Transition: vo.ThresholdCondition{GTE: floatPtr(130), LT: floatPtr(155)},
				Active:     vo.ThresholdCondition{GTE: floatPtr(155)},
			},
		},
		Rules: []vo.RuleCriterion{
			{
				Metric:    "hip_sag_angle",
				ErrorCode: "ERR_HIP_SAG_ANGLE",
				Compute:   vo.ComputeSpec{Formula: "0"},
			},
		},
	}
}

func TestMotionRefereeSession_DurationChallenge(t *testing.T) {
	rule := makeTestDurationRuleV2()

	t.Run("accumulates hold time on Correct and Warning, stops on 5s Danger", func(t *testing.T) {
		session, err := NewMotionRefereeSession("plank", vo.ChallengeTypeDuration, 0, rule)
		if err != nil {
			t.Fatalf("NewMotionRefereeSession error = %v", err)
		}

		// 2s of clean active plank
		for i := 0; i < 4; i++ {
			session.ProcessFrame(vo.EvaluationResult{
				Passed:             true,
				FormScore:          100,
				CalculatedAngle:    172,
				HasCalculatedAngle: true,
				OverallStatus:      "Correct",
				WorstSeverity:      0,
				PrereqsPassed:      true,
			}, 500*time.Millisecond)
		}
		if session.ConfirmedValue() != 2 {
			t.Errorf("got ConfirmedValue=%d, want 2", session.ConfirmedValue())
		}

		// 1s of Warning (severity 1) still accumulates time like AI v2.0
		for i := 0; i < 2; i++ {
			session.ProcessFrame(vo.EvaluationResult{
				Passed:             false,
				FormScore:          90,
				DetectedErrors:     []string{"ERR_HIP_SAG_ANGLE"},
				CalculatedAngle:    165,
				HasCalculatedAngle: true,
				OverallStatus:      "Warning",
				WorstSeverity:      1,
				PrereqsPassed:      true,
			}, 500*time.Millisecond)
		}
		if session.ConfirmedValue() != 3 {
			t.Errorf("got ConfirmedValue=%d after warning, want 3", session.ConfirmedValue())
		}

		// 5s of sustained Danger terminates session with FORM_VIOLATION_5S
		for i := 0; i < 10; i++ {
			session.ProcessFrame(vo.EvaluationResult{
				Passed:             false,
				FormScore:          60,
				DetectedErrors:     []string{"ERR_HIP_SAG_ANGLE"},
				CalculatedAngle:    160,
				HasCalculatedAngle: true,
				OverallStatus:      "Danger",
				WorstSeverity:      2,
				PrereqsPassed:      true,
			}, 500*time.Millisecond)
		}
		if !session.IsCompleted() {
			t.Fatal("expected session completed after 5s Danger violation")
		}
		if session.CompletionReason() != "FORM_VIOLATION_5S" {
			t.Errorf("got CompletionReason=%q, want FORM_VIOLATION_5S", session.CompletionReason())
		}
		if session.Status() != ParticipantStatusSpectating {
			t.Errorf("got Status=%q, want SPECTATING", session.Status())
		}
	})
}

func TestMotionRefereeSession_RepChallenge(t *testing.T) {
	rule := makeTestRepRuleV2(160, 100)

	t.Run("counts valid sequential rep REST -> TRANSITION -> ACTIVE -> TRANSITION -> REST", func(t *testing.T) {
		session, err := NewMotionRefereeSession("squat", vo.ChallengeTypeReps, 5*time.Minute, rule)
		if err != nil {
			t.Fatalf("NewMotionRefereeSession error = %v", err)
		}

		angles := []float32{175, 140, 120, 90, 85, 125, 145, 170}
		for _, ang := range angles {
			session.ProcessFrame(vo.EvaluationResult{
				Passed:             true,
				FormScore:          100,
				CalculatedAngle:    ang,
				HasCalculatedAngle: true,
				OverallStatus:      "Correct",
				PrereqsPassed:      true,
			}, 100*time.Millisecond)
		}
		if session.ConfirmedValue() != 1 {
			t.Errorf("got ConfirmedValue=%d, want 1", session.ConfirmedValue())
		}
	})

	t.Run("does not count rep if prerequisites failed", func(t *testing.T) {
		session, err := NewMotionRefereeSession("squat", vo.ChallengeTypeReps, 5*time.Minute, rule)
		if err != nil {
			t.Fatalf("NewMotionRefereeSession error = %v", err)
		}

		angles := []float32{175, 140, 90, 140, 175}
		for _, ang := range angles {
			session.ProcessFrame(vo.EvaluationResult{
				Passed:             false,
				FormScore:          60,
				DetectedErrors:     []string{"ERR_PREREQ_STANDING_UPRIGHT"},
				CalculatedAngle:    ang,
				HasCalculatedAngle: true,
				OverallStatus:      "Danger",
				WorstSeverity:      2,
				PrereqsPassed:      false,
			}, 100*time.Millisecond)
		}
		if session.ConfirmedValue() != 0 {
			t.Errorf("got ConfirmedValue=%d, want 0 when prereqs failed", session.ConfirmedValue())
		}
	})

	t.Run("enforces required_rep_travel when configured", func(t *testing.T) {
		travelRule := makeTestRepRuleV2(160, 100)
		jointIdx := 11
		travelRule.RequiredRepTravel = &vo.RepTravelRule{
			ErrorCode: "ERR_INSUFFICIENT_HIP_DROP",
			Compute: vo.ComputeSpec{
				Joint:   &jointIdx,
				Formula: "max(0, (P[11].y - baseline_y[11]) / (norm(P[5] - P[11]) + 1e-6))",
			},
			Compare: vo.ThresholdCondition{GTE: floatPtr(0.15)},
		}

		session, err := NewMotionRefereeSession("chair_dips", vo.ChallengeTypeReps, 5*time.Minute, travelRule)
		if err != nil {
			t.Fatalf("NewMotionRefereeSession error = %v", err)
		}
		engine := NewFormulaEngine()

		// Establish rest baseline at Y=0.50 (torso=0.30)
		restLM := []vo.SkeletonPoint{
			{Index: 5, X: 0.5, Y: 0.20, Visibility: 0.95},
			{Index: 11, X: 0.5, Y: 0.50, Visibility: 0.95},
		}
		session.UpdateLandmarksState(restLM, engine)

		// Attempt rep WITHOUT hip drop (Y stays 0.51 -> travel = 0.033 < 0.15)
		angles := []float32{175, 130, 90, 130, 175}
		for _, ang := range angles {
			session.UpdateLandmarksState([]vo.SkeletonPoint{
				{Index: 5, X: 0.5, Y: 0.21, Visibility: 0.95},
				{Index: 11, X: 0.5, Y: 0.51, Visibility: 0.95},
			}, engine)
			session.ProcessFrame(vo.EvaluationResult{
				Passed:             true,
				FormScore:          100,
				CalculatedAngle:    ang,
				HasCalculatedAngle: true,
				OverallStatus:      "Correct",
				PrereqsPassed:      true,
			}, 100*time.Millisecond)
		}
		if session.ConfirmedValue() != 0 {
			t.Errorf("got ConfirmedValue=%d without rep travel, want 0", session.ConfirmedValue())
		}

		// Perform rep WITH sufficient hip drop (Y drops to 0.60 -> travel = 0.33 >= 0.15)
		for _, ang := range angles {
			hipY := float32(0.50)
			if ang <= 130 {
				hipY = 0.60
			}
			session.UpdateLandmarksState([]vo.SkeletonPoint{
				{Index: 5, X: 0.5, Y: hipY - 0.30, Visibility: 0.95},
				{Index: 11, X: 0.5, Y: hipY, Visibility: 0.95},
			}, engine)
			session.ProcessFrame(vo.EvaluationResult{
				Passed:             true,
				FormScore:          100,
				CalculatedAngle:    ang,
				HasCalculatedAngle: true,
				OverallStatus:      "Correct",
				PrereqsPassed:      true,
			}, 100*time.Millisecond)
		}
		if session.ConfirmedValue() != 1 {
			t.Errorf("got ConfirmedValue=%d with valid rep travel, want 1", session.ConfirmedValue())
		}
	})

	t.Run("persistence filter suppresses 1-2 frame glitches", func(t *testing.T) {
		session, err := NewMotionRefereeSession("squat", vo.ChallengeTypeReps, 5*time.Minute, rule)
		if err != nil {
			t.Fatalf("NewMotionRefereeSession error = %v", err)
		}

		// 2 frames (66ms < 150ms, < 3 frames) -> suppressed
		for i := 0; i < 2; i++ {
			session.ProcessFrame(vo.EvaluationResult{
				Passed:             false,
				FormScore:          80,
				DetectedErrors:     []string{"ERR_TORSO_FORWARD_LEAN"},
				CalculatedAngle:    120,
				HasCalculatedAngle: true,
				OverallStatus:      "Danger",
				WorstSeverity:      2,
				PrereqsPassed:      true,
			}, 33*time.Millisecond)
		}
		if len(session.ConfirmedErrors()) != 0 {
			t.Errorf("expected glitch suppressed, got %v", session.ConfirmedErrors())
		}

		// 3rd consecutive frame -> confirmed
		session.ProcessFrame(vo.EvaluationResult{
			Passed:             false,
			FormScore:          80,
			DetectedErrors:     []string{"ERR_TORSO_FORWARD_LEAN"},
			CalculatedAngle:    120,
			HasCalculatedAngle: true,
			OverallStatus:      "Danger",
			WorstSeverity:      2,
			PrereqsPassed:      true,
		}, 33*time.Millisecond)
		if len(session.ConfirmedErrors()) != 1 || session.ConfirmedErrors()[0] != "ERR_TORSO_FORWARD_LEAN" {
			t.Errorf("expected ERR_TORSO_FORWARD_LEAN confirmed, got %v", session.ConfirmedErrors())
		}
	})
}
