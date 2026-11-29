package service

import (
	"reflect"
	"testing"
)

func TestEvaluateTriggerA_ProgressiveOverload(t *testing.T) {
	e := NewAdaptiveCoachEngine()

	weeks := []WeeklyMetrics{
		{WeekNumber: 1, SCR: 85, AvgDeltaRPE: 0.5, MaxActualRPE: 8, HighRPESessions: 0, TotalSessions: 5},
	}

	d := e.EvaluateTriggerA(weeks)

	if d.Kind != AdaptationIncreaseLoad {
		t.Fatalf("kind=%v, want IncreaseLoad", d.Kind)
	}

	// The numbers come from the backend's progression rules, not a percentage.
	if !reflect.DeepEqual(d.Params, AdaptationParams{}) {
		t.Errorf("params %+v, want none for a progression", d.Params)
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
