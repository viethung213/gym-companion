package service

import (
	"math"
	"testing"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

func floatPtr(v float64) *float64 { return &v }

func buildTestSquatRuleV2() *vo.ExerciseMotionRule {
	return &vo.ExerciseMotionRule{
		SchemaVersion: "2.0",
		ExerciseID:    "squat",
		Exercise:      "squat",
		ChallengeType: vo.ChallengeTypeReps,
		RepType:       "counted",
		MinConfidence: 0.25,
		PhaseDetection: &vo.PhaseDetectionConfig{
			Metric: "knee_angle",
			Compute: vo.ComputeSpec{
				Joints:       []int{11, 13, 15},
				MirrorJoints: []int{12, 14, 16},
				SideMode:     "best_conf",
				Formula:      "rad2deg(acos(clamp(dot(P[11]-P[13], P[15]-P[13]) / (norm(P[11]-P[13]) * norm(P[15]-P[13]) + 1e-6), -1, 1)))",
			},
			Thresholds: vo.PhaseThresholds{
				Rest:       vo.ThresholdCondition{GT: floatPtr(160)},
				Transition: vo.ThresholdCondition{GT: floatPtr(100), LTE: floatPtr(160)},
				Active:     vo.ThresholdCondition{LTE: floatPtr(100)},
			},
		},
		Prerequisites: []vo.PrerequisiteRule{
			{
				ErrorCode: "ERR_PREREQ_STANDING_UPRIGHT",
				Compute: vo.ComputeSpec{
					Joints:               []int{15, 5},
					MirrorJoints:         []int{16, 6},
					FallbackJoints:       []int{13, 5},
					FallbackMirrorJoints: []int{14, 6},
					SideMode:             "midpoint",
					Formula:              "rad2deg(asin(clamp(abs(P[5].y - P[15].y) / (norm(P[5] - P[15]) + 1e-6), 0, 1)))",
				},
				Compare: vo.ThresholdCondition{GTE: floatPtr(45)},
			},
		},
		Rules: []vo.RuleCriterion{
			{
				Metric:        "squat_depth",
				ErrorCode:     "ERR_SQUAT_DEPTH",
				ApplyInPhases: []string{"active"},
				ApplyForView:  "side",
				Compute: vo.ComputeSpec{
					Joints:       []int{11, 13, 15},
					MirrorJoints: []int{12, 14, 16},
					SideMode:     "best_conf",
					Formula:      "rad2deg(acos(clamp(dot(P[11]-P[13], P[15]-P[13]) / (norm(P[11]-P[13]) * norm(P[15]-P[13]) + 1e-6), -1, 1)))",
				},
				Ranges: []vo.RuleRange{
					{Severity: 0, Min: floatPtr(70), Max: floatPtr(100)},
					{Severity: 1, Min: floatPtr(100), Max: floatPtr(115), ErrorCode: "ERR_SQUAT_DEPTH"},
					{Severity: 2, Min: floatPtr(115), ErrorCode: "ERR_SQUAT_DEPTH"},
				},
			},
			{
				Metric:        "torso_forward_lean",
				ErrorCode:     "ERR_TORSO_FORWARD_LEAN",
				ApplyInPhases: []string{"transition", "active"},
				ApplyForView:  "side",
				Compute: vo.ComputeSpec{
					JointsA:       []int{11, 5},
					JointsB:       []int{15, 13},
					MirrorJointsA: []int{12, 6},
					MirrorJointsB: []int{16, 14},
					SideMode:      "best_conf",
					Formula:       "rad2deg(acos(clamp(dot(P[5]-P[11], P[13]-P[15]) / (norm(P[5]-P[11]) * norm(P[13]-P[15]) + 1e-6), -1, 1)))",
				},
				Ranges: []vo.RuleRange{
					{Severity: 0, Min: floatPtr(0), Max: floatPtr(15)},
					{Severity: 1, Min: floatPtr(15), Max: floatPtr(25), ErrorCode: "ERR_TORSO_FORWARD_LEAN"},
					{Severity: 2, Min: floatPtr(25), ErrorCode: "ERR_TORSO_FORWARD_LEAN"},
				},
			},
		},
	}
}

func makeStandingSquatSkeleton(kneeDeg, torsoLeanFromShinDeg float64) []vo.SkeletonPoint {
	pts := make([]vo.SkeletonPoint, 17)
	for i := 0; i < 17; i++ {
		pts[i] = vo.SkeletonPoint{Index: i, X: 0.5, Y: 0.5, Visibility: 0.95}
	}
	ax, ay := 0.50, 0.90
	kx, ky := 0.54, 0.70
	setPair := func(l, r int, x, y float64) {
		pts[l] = vo.SkeletonPoint{Index: l, X: float32(x), Y: float32(y), Visibility: 0.95}
		pts[r] = vo.SkeletonPoint{Index: r, X: float32(x), Y: float32(y), Visibility: 0.90}
	}
	setPair(15, 16, ax, ay)
	setPair(13, 14, kx, ky)

	vx, vy := ax-kx, ay-ky
	baseAng := math.Atan2(vy, vx)
	hipAng := baseAng - kneeDeg*(math.Pi/180.0)
	hx := kx + 0.22*math.Cos(hipAng)
	hy := ky + 0.22*math.Sin(hipAng)
	setPair(11, 12, hx, hy)

	shinAng := math.Atan2(ky-ay, kx-ax)
	torsoAng := shinAng + torsoLeanFromShinDeg*(math.Pi/180.0)
	sx := hx + 0.28*math.Cos(torsoAng)
	sy := hy + 0.28*math.Sin(torsoAng)
	setPair(5, 6, sx, sy)
	pts[0] = vo.SkeletonPoint{Index: 0, X: float32(sx + 0.02), Y: float32(sy - 0.08), Visibility: 0.95}
	return pts
}

func TestDefaultRuleEvaluator_Guardrails(t *testing.T) {
	eval := NewDefaultRuleEvaluator()
	squatRule := buildTestSquatRuleV2()

	t.Run("nil rule returns ERR_RULE_NOT_CONFIGURED", func(t *testing.T) {
		res := eval.Evaluate(makeStandingSquatSkeleton(170, 5), nil, "side")
		if res.Passed || len(res.DetectedErrors) != 1 || res.DetectedErrors[0] != "ERR_RULE_NOT_CONFIGURED" {
			t.Errorf("got %+v, want ERR_RULE_NOT_CONFIGURED", res)
		}
	})

	t.Run("empty landmarks returns ERR_NO_PERSON_DETECTED", func(t *testing.T) {
		res := eval.Evaluate(nil, squatRule, "side")
		if res.Passed || len(res.DetectedErrors) != 1 || res.DetectedErrors[0] != "ERR_NO_PERSON_DETECTED" {
			t.Errorf("got %+v, want ERR_NO_PERSON_DETECTED", res)
		}
	})

	t.Run("missing shoulder/hip returns ERR_LOW_KEYPOINT_VISIBILITY", func(t *testing.T) {
		pts := []vo.SkeletonPoint{
			{Index: 0, X: 0.5, Y: 0.2, Visibility: 0.99},
			{Index: 5, X: 0.5, Y: 0.3, Visibility: 0.10},
			{Index: 6, X: 0.5, Y: 0.3, Visibility: 0.10},
			{Index: 11, X: 0.5, Y: 0.6, Visibility: 0.10},
			{Index: 12, X: 0.5, Y: 0.6, Visibility: 0.10},
		}
		res := eval.Evaluate(pts, squatRule, "side")
		if res.Passed || len(res.DetectedErrors) != 1 || res.DetectedErrors[0] != "ERR_LOW_KEYPOINT_VISIBILITY" {
			t.Errorf("got %+v, want ERR_LOW_KEYPOINT_VISIBILITY", res)
		}
	})
}

func TestDefaultRuleEvaluator_SquatV2FormAndPrerequisites(t *testing.T) {
	eval := NewDefaultRuleEvaluator()
	squatRule := buildTestSquatRuleV2()

	t.Run("clean active squat passes with score 100", func(t *testing.T) {
		pts := makeStandingSquatSkeleton(88, 5)
		res := eval.Evaluate(pts, squatRule, "side")
		if !res.Passed {
			t.Errorf("expected Passed=true, got errors=%v", res.DetectedErrors)
		}
		if res.FormScore != 100 {
			t.Errorf("got FormScore=%v, want 100", res.FormScore)
		}
		if res.ActivePhase != "active" {
			t.Errorf("got ActivePhase=%q, want active", res.ActivePhase)
		}
		if !res.PrereqsPassed {
			t.Errorf("expected PrereqsPassed=true")
		}
	})

	t.Run("excessive torso forward lean triggers ERR_TORSO_FORWARD_LEAN danger", func(t *testing.T) {
		pts := makeStandingSquatSkeleton(120, 35)
		res := eval.Evaluate(pts, squatRule, "side")
		if res.Passed {
			t.Fatal("expected Passed=false for excessive forward lean")
		}
		if res.WorstSeverity != 2 || res.OverallStatus != "Danger" {
			t.Errorf("got severity=%d status=%q, want 2/Danger", res.WorstSeverity, res.OverallStatus)
		}
		if len(res.DetectedErrors) != 1 || res.DetectedErrors[0] != "ERR_TORSO_FORWARD_LEAN" {
			t.Errorf("got DetectedErrors=%v, want [ERR_TORSO_FORWARD_LEAN]", res.DetectedErrors)
		}
	})

	t.Run("lying horizontal fails ERR_PREREQ_STANDING_UPRIGHT", func(t *testing.T) {
		pts := make([]vo.SkeletonPoint, 17)
		for i := range pts {
			pts[i] = vo.SkeletonPoint{Index: i, X: 0.5, Y: 0.5, Visibility: 0.95}
		}
		pts[5], pts[6] = vo.SkeletonPoint{Index: 5, X: 0.2, Y: 0.5, Visibility: 0.95}, vo.SkeletonPoint{Index: 6, X: 0.2, Y: 0.5, Visibility: 0.95}
		pts[11], pts[12] = vo.SkeletonPoint{Index: 11, X: 0.5, Y: 0.5, Visibility: 0.95}, vo.SkeletonPoint{Index: 12, X: 0.5, Y: 0.5, Visibility: 0.95}
		pts[13], pts[14] = vo.SkeletonPoint{Index: 13, X: 0.65, Y: 0.5, Visibility: 0.95}, vo.SkeletonPoint{Index: 14, X: 0.65, Y: 0.5, Visibility: 0.95}
		pts[15], pts[16] = vo.SkeletonPoint{Index: 15, X: 0.8, Y: 0.5, Visibility: 0.95}, vo.SkeletonPoint{Index: 16, X: 0.8, Y: 0.5, Visibility: 0.95}

		res := eval.Evaluate(pts, squatRule, "side")
		if res.PrereqsPassed {
			t.Fatal("expected PrereqsPassed=false when lying horizontal")
		}
		if res.OverallStatus != "Danger" {
			t.Errorf("got OverallStatus=%q, want Danger", res.OverallStatus)
		}
	})
}

func TestDetectView(t *testing.T) {
	frontLM := map[int]vo.SkeletonPoint{
		5:  {Index: 5, X: 0.35, Y: 0.3, Visibility: 0.9},
		6:  {Index: 6, X: 0.65, Y: 0.3, Visibility: 0.9},
		11: {Index: 11, X: 0.40, Y: 0.6, Visibility: 0.9},
		12: {Index: 12, X: 0.60, Y: 0.6, Visibility: 0.9},
	}
	if got := DetectView(frontLM, 0.25); got != "front" {
		t.Errorf("got %q, want front", got)
	}

	sideLM := map[int]vo.SkeletonPoint{
		5:  {Index: 5, X: 0.50, Y: 0.3, Visibility: 0.9},
		6:  {Index: 6, X: 0.52, Y: 0.3, Visibility: 0.9},
		11: {Index: 11, X: 0.50, Y: 0.6, Visibility: 0.9},
		12: {Index: 12, X: 0.51, Y: 0.6, Visibility: 0.9},
	}
	if got := DetectView(sideLM, 0.25); got != "side" {
		t.Errorf("got %q, want side", got)
	}
}
