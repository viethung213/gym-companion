package service

import (
	"reflect"
	"testing"
)

func TestEvaluateTriggerA_ProgressiveOverload(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	for _, delta := range []float64{-1.0, -1.5} {
		weeks := []WeeklyMetrics{
			{WeekNumber: 1, SCR: 85, AvgDeltaRPE: delta, MaxActualRPE: 6, HighRPESessions: 0, TotalSessions: 5},
		}

		d := e.EvaluateTriggerA(weeks)

		if d.Kind != AdaptationIncreaseLoad {
			t.Fatalf("delta %.1f: kind=%v, want IncreaseLoad", delta, d.Kind)
		}

		// The numbers come from the backend's progression rules, not a percentage.
		if !reflect.DeepEqual(d.Params, AdaptationParams{}) {
			t.Errorf("delta %.1f: params %+v, want none for a progression", delta, d.Params)
		}
	}
}

func TestEvaluateTriggerA_OnTargetHoldsPlan(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	for _, delta := range []float64{-0.5, 0.0, 0.5, 1.0} {
		weeks := []WeeklyMetrics{
			{WeekNumber: 1, SCR: 100, AvgDeltaRPE: delta, MaxActualRPE: 7.5, HighRPESessions: 0, TotalSessions: 5},
		}
		if d := e.EvaluateTriggerA(weeks); d.Kind != AdaptationNoOp {
			t.Errorf("delta %.1f: kind=%v, want NoOp (on-target week holds the 4-week plan)", delta, d.Kind)
		}
	}
}

func TestEvaluateTriggerA_BoundariesAndPrecedence(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	tests := []struct {
		name  string
		weeks []WeeklyMetrics
		want  AdaptationKind
	}{
		{
			name:  "SCR 79.9 just below 80 holds plan even with easy RPE",
			weeks: []WeeklyMetrics{{WeekNumber: 1, SCR: 79.9, AvgDeltaRPE: -1.5, TotalSessions: 5}},
			want:  AdaptationNoOp,
		},
		{
			name:  "SCR 80.0 with ΔRPE -0.99 holds plan",
			weeks: []WeeklyMetrics{{WeekNumber: 1, SCR: 80.0, AvgDeltaRPE: -0.99, TotalSessions: 5}},
			want:  AdaptationNoOp,
		},
		{
			name:  "SCR 80.0 with exact ΔRPE -1.0 increases load",
			weeks: []WeeklyMetrics{{WeekNumber: 1, SCR: 80.0, AvgDeltaRPE: -1.0, TotalSessions: 5}},
			want:  AdaptationIncreaseLoad,
		},
		{
			name:  "ΔRPE 1.99 and 2 high-RPE sessions stay below deload threshold",
			weeks: []WeeklyMetrics{{WeekNumber: 1, SCR: 100, AvgDeltaRPE: 1.99, HighRPESessions: 2, TotalSessions: 5}},
			want:  AdaptationNoOp,
		},
		{
			name:  "exact ΔRPE 2.0 triggers deload even with 0 high-RPE sessions",
			weeks: []WeeklyMetrics{{WeekNumber: 1, SCR: 100, AvgDeltaRPE: 2.0, HighRPESessions: 0, TotalSessions: 5}},
			want:  AdaptationTriggerDeload,
		},
		{
			name:  "unreported effort ignores ΔRPE -2.0",
			weeks: []WeeklyMetrics{{WeekNumber: 1, SCR: 100, AvgDeltaRPE: -2.0, EffortUnreported: true, TotalSessions: 5}},
			want:  AdaptationNoOp,
		},
		{
			name: "two low-SCR weeks take precedence over high-RPE deload",
			weeks: []WeeklyMetrics{
				{WeekNumber: 1, SCR: 40, TotalSessions: 5},
				{WeekNumber: 2, SCR: 40, AvgDeltaRPE: 2.5, HighRPESessions: 3, TotalSessions: 5},
			},
			want: AdaptationProposeExpressFormat,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := e.EvaluateTriggerA(tt.weeks).Kind; got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEvaluateTriggerA_DeloadOnFatigue(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	weeks := []WeeklyMetrics{
		{WeekNumber: 1, SCR: 90, AvgDeltaRPE: 2.5, TotalSessions: 5},
	}

	d := e.EvaluateTriggerA(weeks)

	if d.Kind != AdaptationTriggerDeload {
		t.Fatalf("kind=%v, want TriggerDeload", d.Kind)
	}

	if d.Params.VolumePctChange != -0.30 || d.Params.WeightPctChange != -0.10 {
		t.Errorf("deload params wrong: %+v", d.Params)
	}
}

func TestEvaluateTriggerA_DeloadOnHighRPESessions(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	weeks := []WeeklyMetrics{
		{WeekNumber: 1, SCR: 100, AvgDeltaRPE: 1.5, HighRPESessions: 3, TotalSessions: 5},
	}

	d := e.EvaluateTriggerA(weeks)

	if d.Kind != AdaptationTriggerDeload {
		t.Fatalf("kind=%v, want TriggerDeload (3 sessions above plan)", d.Kind)
	}
}

func TestEvaluateTriggerA_ReduceOnLowSCR2Weeks(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	weeks := []WeeklyMetrics{
		{WeekNumber: 1, SCR: 40, TotalSessions: 5},
		{WeekNumber: 2, SCR: 45, TotalSessions: 5},
	}

	d := e.EvaluateTriggerA(weeks)

	if d.Kind != AdaptationProposeExpressFormat {
		t.Fatalf("kind=%v, want ProposeExpressFormat", d.Kind)
	}
}

func TestEvaluateTriggerA_NoOpWhenBorderline(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	weeks := []WeeklyMetrics{
		{WeekNumber: 1, SCR: 70, AvgDeltaRPE: -1.5, TotalSessions: 5},
	}

	d := e.EvaluateTriggerA(weeks)

	if d.Kind != AdaptationNoOp {
		t.Errorf("expected NoOp, got %v", d.Kind)
	}
}

func TestEvaluateTriggerA_EmptyReturnsNoOp(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	d := e.EvaluateTriggerA(nil)

	if d.Kind != AdaptationNoOp {
		t.Errorf("expected NoOp, got %v", d.Kind)
	}
}

func TestDetectSignalB4_Plateau(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	weeks := []PlateauInput{
		{WeekNumber: 1, SCR: 85, Best1RM: 100},
		{WeekNumber: 2, SCR: 90, Best1RM: 100.2}, // stagnant (<1%)
	}

	d := e.DetectSignalB4(weeks)

	if d.Kind != AdaptationSignalB4Plateau {
		t.Errorf("expected B4 plateau, got %v", d.Kind)
	}
}

func TestDetectSignalB4_IgnoresLowSCRWeeks(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	weeks := []PlateauInput{
		{WeekNumber: 1, SCR: 50, Best1RM: 100},
		{WeekNumber: 2, SCR: 60, Best1RM: 100},
	}

	d := e.DetectSignalB4(weeks)

	if d.Kind != AdaptationNoOp {
		t.Errorf("expected NoOp (low SCR), got %v", d.Kind)
	}
}
