package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/viethung213/gym-companion/internal/exercise/application/command"
	workoutexecutionv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/event"
	"google.golang.org/protobuf/encoding/protojson"
)

const motionSpecUpdatedEventType = "contracts.core.workout_execution.v1.motionSpecificationUpdated"

type cloudEventEnvelope struct {
	ID   string          `json:"id"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type MotionSpecConsumer struct {
	handler *command.SetAISupportedHandler
}

func NewMotionSpecConsumer(handler *command.SetAISupportedHandler) *MotionSpecConsumer {
	return &MotionSpecConsumer{handler: handler}
}

func parseMotionSpecPayload(
	payload []byte,
) (exerciseID string, isReady bool, eventID, eventType string, err error) {
	dataBytes := payload
	eventType = motionSpecUpdatedEventType

	// If payload is wrapped in CloudEvent envelope ({"specversion":"1.0", "data":{...}})
	var env cloudEventEnvelope
	if json.Unmarshal(payload, &env) == nil && env.Type != "" {
		// Ignore unrelated events published to the shared topic 'workout_execution.events'
		if env.Type != motionSpecUpdatedEventType {
			return "", false, "", "", nil
		}
		eventID = env.ID
		eventType = env.Type
		if len(env.Data) > 0 {
			dataBytes = env.Data
		}
	}

	var data workoutexecutionv1event.MotionSpecificationUpdated
	unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := unmarshaler.Unmarshal(dataBytes, &data); err != nil {
		return "", false, "", "", fmt.Errorf("unmarshal motion specification payload: %w", err)
	}

	if data.GetExerciseId() == "" {
		return "", false, "", "", errors.New("exerciseId is required in event payload")
	}

	return data.GetExerciseId(), data.GetIsReady(), eventID, eventType, nil
}

func (c *MotionSpecConsumer) ConsumeMotionSpecReady(ctx context.Context, payload []byte) error {
	exerciseID, isReady, eventID, eventType, err := parseMotionSpecPayload(payload)
	if err != nil {
		return err
	}
	if exerciseID == "" {
		// Event was ignored (e.g. non-motionSpecificationUpdated event on shared topic)
		return nil
	}

	slog.InfoContext(ctx, "Updating exercise has_ai_supported",
		slog.String("exercise_id", exerciseID), slog.Bool("has_ai_supported", isReady), slog.String("event_id", eventID))
	_, err = c.handler.Handle(ctx, &command.SetAISupportedCommand{
		ID:        exerciseID,
		Supported: isReady,
		EventID:   eventID,
		EventType: eventType,
		Payload:   payload,
	})
	if err != nil {
		return fmt.Errorf("handle SetAISupportedCommand: %w", err)
	}

	return nil
}
