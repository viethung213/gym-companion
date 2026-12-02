package service

import (
	"math"
	"testing"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

func TestFormulaEngine_CompilesRepresentativeV2Formulas(t *testing.T) {
	engine := NewFormulaEngine()

	formulas := []struct {
		name    string
		formula string
	}{
		{"angle_3p_dot", "rad2deg(acos(clamp(dot(P[11]-P[13], P[15]-P[13]) / (norm(P[11]-P[13]) * norm(P[15]-P[13]) + 1e-6), -1, 1)))"},
		{"body_incline_asin", "rad2deg(asin(clamp(abs(P[5].y - P[15].y) / (norm(P[5] - P[15]) + 1e-6), 0, 1)))"},
		{"vector_pair_angle", "rad2deg(acos(clamp(dot(P[5]-P[11], P[13]-P[15]) / (norm(P[5]-P[11]) * norm(P[13]-P[15]) + 1e-6), -1, 1)))"},
		{"distance_ratio", "norm(P[13] - P[14]) / (norm(P[15] - P[16]) + 1e-6)"},
		{"hip_sag_ternary", "(P[11].y > lerp_y(P[5], P[15], P[11].x)) ? max(0, 180 - angle3p(P[5], P[11], P[15])) : 0"},
		{"rep_travel_baseline", "max(0, (P[11].y - baseline_y[11]) / (norm(P[5] - P[11]) + 1e-6))"},
		{"facing_dir_signed", "((P[7].x - P[5].x) * facing_dir) / (norm(P[5] - P[11]) + 1e-6)"},
		{"bilateral_avg", "(angle3p(P[9], P[5], P[11]) + angle3p(P[10], P[6], P[12])) / 2"},
		{"bilateral_min", "min(angle3p(P[11], P[13], P[15]), angle3p(P[12], P[14], P[16]))"},
		{"vertical_vector_literal", "rad2deg(acos(clamp(dot(P[5]-P[11], [0, -1]) / (norm(P[5]-P[11]) + 1e-6), -1, 1)))"},
		{"arm_symmetry_abs_diff", "abs(angle3p(P[11], P[5], P[9]) - angle3p(P[12], P[6], P[10]))"},
	}

	for _, tt := range formulas {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if err := engine.Compile(tt.formula); err != nil {
				t.Errorf("Compile(%q) error = %v", tt.formula, err)
			}
		})
	}
}

func TestFormulaEngine_MathAndModes(t *testing.T) {
	engine := NewFormulaEngine()

	lm := map[int]vo.SkeletonPoint{
		5:  {Index: 5, X: 0.5, Y: 0.2, Visibility: 0.9},
		6:  {Index: 6, X: 0.5, Y: 0.2, Visibility: 0.9},
		11: {Index: 11, X: 0.0, Y: 0.0, Visibility: 0.9},
		12: {Index: 12, X: 0.0, Y: 0.0, Visibility: 0.95},
		13: {Index: 13, X: 0.0, Y: 1.0, Visibility: 0.9},
		14: {Index: 14, X: 0.0, Y: 1.0, Visibility: 0.95},
		15: {Index: 15, X: 1.0, Y: 1.0, Visibility: 0.9},
		16: {Index: 16, X: 0.0, Y: 2.0, Visibility: 0.95},
	}

	t.Run("angle3p and best_conf picks right side with higher visibility", func(t *testing.T) {
		spec := vo.ComputeSpec{
			Formula:      "angle3p(P[11], P[13], P[15])",
			Joints:       []int{11, 13, 15},
			MirrorJoints: []int{12, 14, 16},
			SideMode:     "best_conf",
		}
		got, ok := engine.Evaluate(lm, spec, &FormulaContext{ConfThreshold: 0.25})
		if !ok {
			t.Fatal("expected ok=true")
		}
		if math.Abs(got-180.0) > 1e-3 {
			t.Errorf("got %.3f, want 180.0", got)
		}
	})

	t.Run("ternary and lerp_y detect hip sag", func(t *testing.T) {
		plankLM := map[int]vo.SkeletonPoint{
			5:  {Index: 5, X: 0.2, Y: 0.5, Visibility: 0.9},
			11: {Index: 11, X: 0.5, Y: 0.65, Visibility: 0.9},
			15: {Index: 15, X: 0.8, Y: 0.5, Visibility: 0.9},
		}
		spec := vo.ComputeSpec{
			Formula: "(P[11].y > lerp_y(P[5], P[15], P[11].x)) ? max(0, 180 - angle3p(P[5], P[11], P[15])) : 0",
		}
		got, ok := engine.Evaluate(plankLM, spec, &FormulaContext{ConfThreshold: 0.25})
		if !ok {
			t.Fatal("expected ok=true")
		}
		if got <= 10.0 {
			t.Errorf("got sag %.2f, want > 10.0", got)
		}
	})

	t.Run("baseline_y and vector literal [0, -1]", func(t *testing.T) {
		spec := vo.ComputeSpec{
			Formula: "max(0, (P[11].y - baseline_y[11]) / (norm(P[5] - P[11]) + 1e-6))",
		}
		ctx := &FormulaContext{
			ConfThreshold: 0.25,
			BaselinesY:    map[int]float64{11: -0.5},
		}
		got, ok := engine.Evaluate(lm, spec, ctx)
		if !ok || got <= 0 {
			t.Errorf("got (%v, %v), want positive travel", got, ok)
		}

		tiltSpec := vo.ComputeSpec{
			Formula: "rad2deg(acos(clamp(dot(P[5]-P[11], [0, -1]) / (norm(P[5]-P[11]) + 1e-6), -1, 1)))",
		}
		tilt, ok := engine.Evaluate(map[int]vo.SkeletonPoint{
			5:  {Index: 5, X: 0.5, Y: 0.2, Visibility: 0.9},
			11: {Index: 11, X: 0.5, Y: 0.6, Visibility: 0.9},
		}, tiltSpec, &FormulaContext{ConfThreshold: 0.25})
		if !ok || math.Abs(tilt) > 0.2 {
			t.Errorf("got tilt (%v, %v), want ~0", tilt, ok)
		}
	})

	t.Run("fallback_joints used when primary occluded", func(t *testing.T) {
		occluded := map[int]vo.SkeletonPoint{
			5:  {Index: 5, X: 0.5, Y: 0.2, Visibility: 0.9},
			6:  {Index: 6, X: 0.5, Y: 0.2, Visibility: 0.9},
			13: {Index: 13, X: 0.5, Y: 0.7, Visibility: 0.9},
			14: {Index: 14, X: 0.5, Y: 0.7, Visibility: 0.9},
			15: {Index: 15, X: 0.5, Y: 0.9, Visibility: 0.1},
			16: {Index: 16, X: 0.5, Y: 0.9, Visibility: 0.1},
		}
		spec := vo.ComputeSpec{
			Formula:              "rad2deg(asin(clamp(abs(P[5].y - P[15].y) / (norm(P[5] - P[15]) + 1e-6), 0, 1)))",
			Joints:               []int{15, 5},
			MirrorJoints:         []int{16, 6},
			FallbackJoints:       []int{13, 5},
			FallbackMirrorJoints: []int{14, 6},
			SideMode:             "midpoint",
		}
		got, ok := engine.Evaluate(occluded, spec, &FormulaContext{ConfThreshold: 0.25})
		if !ok || math.Abs(got-90.0) > 0.2 {
			t.Errorf("got (%v, %v), want ~90.0 via fallback_joints", got, ok)
		}
	})

	t.Run("disallowed functions and attributes rejected", func(t *testing.T) {
		badFormulas := []string{
			"exec(1)",
			"P[5].z",
			"unknown_var + 1",
			"foo[0]",
			"1 +",
		}
		for _, f := range badFormulas {
			if err := engine.Compile(f); err == nil {
				t.Errorf("expected compile error for %q, got nil", f)
			}
		}
	})
}
