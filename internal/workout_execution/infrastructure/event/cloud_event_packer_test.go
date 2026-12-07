package event_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/event"
	infraEvent "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/event"
)

func TestPackCloudEvent_WorkoutSessionStarted(t *testing.T) {
	now := time.Now().UTC()
	ev := &event.WorkoutSessionStarted{
		SessionID: "sess-1",
		UserID:    "user-1",
		PlanID:    "plan-1",
		StartedAt: now,
	}

	rec, err := infraEvent.PackCloudEvent(ev)
	if err != nil {
		t.Fatalf("PackCloudEvent failed: %v", err)
	}

	if rec.EventID == "" {
		t.Errorf("expected non-empty eventID")
	}
	if rec.EventType != "contracts.core.workout_execution.v1.workoutSessionStarted" {
		t.Errorf("got eventType %s, want contracts.core.workout_execution.v1.workoutSessionStarted", rec.EventType)
	}
	if rec.AggregateType != "WorkoutSession" {
		t.Errorf("got aggType %s, want WorkoutSession", rec.AggregateType)
	}
	if rec.AggregateID != "sess-1" {
		t.Errorf("got aggID %s, want sess-1", rec.AggregateID)
	}
	if rec.PartitionKey != "user-1" {
		t.Errorf("got partitionKey %s, want user-1", rec.PartitionKey)
	}
	if !rec.OccurredAt.Equal(now) {
		t.Errorf("got occurredAt %v, want %v", rec.OccurredAt, now)
	}

	var envelope infraEvent.CloudEventEnvelope
	if err := json.Unmarshal(rec.Payload, &envelope); err != nil {
		t.Fatalf("unmarshal payload failed: %v", err)
	}
	if envelope.SpecVersion != "1.0" {
		t.Errorf("got specversion %s, want 1.0", envelope.SpecVersion)
	}
	if envelope.Source != "services/workout-execution-service" {
		t.Errorf("got source %s, want services/workout-execution-service", envelope.Source)
	}
}

func TestPackCloudEvent_BodyMetricUpdated(t *testing.T) {
	now := time.Date(2026, 4, 15, 10, 30, 0, 0, time.UTC)
	val := event.BodyMetricUpdated{
		UserID:     "user-42",
		WeightKg:   74.5,
		RecordedAt: now,
	}

	tests := []struct {
		name string
		give any
	}{
		{name: "pointer", give: &val},
		{name: "value", give: val},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, err := infraEvent.PackCloudEvent(tt.give)
			if err != nil {
				t.Fatalf("PackCloudEvent failed: %v", err)
			}

			wantEventType := "contracts.core.workout_execution.v1.bodyMetricUpdated"
			if rec.EventType != wantEventType {
				t.Errorf("got eventType %q, want %q", rec.EventType, wantEventType)
			}
			if rec.AggregateType != "BodyMetric" {
				t.Errorf("got aggregateType %q, want %q", rec.AggregateType, "BodyMetric")
			}
			if rec.AggregateID != "user-42" {
				t.Errorf("got aggregateID %q, want %q", rec.AggregateID, "user-42")
			}
			if rec.PartitionKey != "user-42" {
				t.Errorf("got partitionKey %q, want %q", rec.PartitionKey, "user-42")
			}

			var envelope infraEvent.CloudEventEnvelope
			if err := json.Unmarshal(rec.Payload, &envelope); err != nil {
				t.Fatalf("unmarshal envelope: %v", err)
			}

			var data map[string]any
			if err := json.Unmarshal(envelope.Data, &data); err != nil {
				t.Fatalf("unmarshal data: %v", err)
			}

			if got, ok := data["userId"].(string); !ok || got != "user-42" {
				t.Errorf("got data.userId = %v, want %q", data["userId"], "user-42")
			}
			if got, ok := data["weightKg"].(float64); !ok || got != 74.5 {
				t.Errorf("got data.weightKg = %v, want %v", data["weightKg"], 74.5)
			}
			if got, ok := data["recordedAt"].(string); !ok || got != now.Format(time.RFC3339) {
				t.Errorf("got data.recordedAt = %v, want %q", data["recordedAt"], now.Format(time.RFC3339))
			}

			for _, forbidden := range []string{"UserID", "WeightKg", "RecordedAt"} {
				if _, exists := data[forbidden]; exists {
					t.Errorf("unexpected PascalCase key %q in data payload", forbidden)
				}
			}
		})
	}
}

func TestPackCloudEvent_MotionSpecificationUpdated(t *testing.T) {
	now := time.Date(2026, 4, 15, 11, 0, 0, 0, time.UTC)
	val := event.MotionSpecificationUpdated{
		ExerciseID:             "ex-101",
		OnnxPoseURL:            "https://cdn.example.com/pose.onnx",
		OnnxReidURL:            "https://cdn.example.com/reid.onnx",
		LocalRulesURL:          "https://cdn.example.com/rules.json",
		DialogueEngineURL:      "https://cdn.example.com/dialogue.json",
		RecommendedCameraAngle: "side_45",
		IsReady:                true,
		UpdatedAt:              now,
	}

	tests := []struct {
		name string
		give any
	}{
		{name: "pointer", give: &val},
		{name: "value", give: val},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, err := infraEvent.PackCloudEvent(tt.give)
			if err != nil {
				t.Fatalf("PackCloudEvent failed: %v", err)
			}

			wantEventType := "contracts.core.workout_execution.v1.motionSpecificationUpdated"
			if rec.EventType != wantEventType {
				t.Errorf("got eventType %q, want %q", rec.EventType, wantEventType)
			}
			if rec.AggregateType != "MotionSpecification" {
				t.Errorf("got aggregateType %q, want %q", rec.AggregateType, "MotionSpecification")
			}
			if rec.AggregateID != "ex-101" {
				t.Errorf("got aggregateID %q, want %q", rec.AggregateID, "ex-101")
			}
			if rec.PartitionKey != "ex-101" {
				t.Errorf("got partitionKey %q, want %q", rec.PartitionKey, "ex-101")
			}

			var envelope infraEvent.CloudEventEnvelope
			if err := json.Unmarshal(rec.Payload, &envelope); err != nil {
				t.Fatalf("unmarshal envelope: %v", err)
			}

			var data map[string]any
			if err := json.Unmarshal(envelope.Data, &data); err != nil {
				t.Fatalf("unmarshal data: %v", err)
			}

			wantStrings := map[string]string{
				"exerciseId":             "ex-101",
				"onnxPoseUrl":            "https://cdn.example.com/pose.onnx",
				"onnxReidUrl":            "https://cdn.example.com/reid.onnx",
				"localRulesUrl":          "https://cdn.example.com/rules.json",
				"dialogueEngineUrl":      "https://cdn.example.com/dialogue.json",
				"recommendedCameraAngle": "side_45",
				"updatedAt":              now.Format(time.RFC3339),
			}
			for key, want := range wantStrings {
				if got, ok := data[key].(string); !ok || got != want {
					t.Errorf("got data.%s = %v, want %q", key, data[key], want)
				}
			}
			if got, ok := data["isReady"].(bool); !ok || !got {
				t.Errorf("got data.isReady = %v, want true", data["isReady"])
			}

			forbiddenKeys := []string{
				"ExerciseID",
				"OnnxPoseURL",
				"OnnxReidURL",
				"LocalRulesURL",
				"DialogueEngineURL",
				"RecommendedCameraAngle",
				"IsReady",
				"UpdatedAt",
			}
			for _, forbidden := range forbiddenKeys {
				if _, exists := data[forbidden]; exists {
					t.Errorf("unexpected PascalCase key %q in data payload", forbidden)
				}
			}
		})
	}
}
