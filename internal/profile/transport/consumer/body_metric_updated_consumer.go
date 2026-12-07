package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
	workoutexecutionv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/event"
	"github.com/viethung213/gym-companion/internal/profile/application/command"
	"github.com/viethung213/gym-companion/internal/profile/application/port"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	"google.golang.org/protobuf/encoding/protojson"
)

const bodyMetricUpdatedEventType = "contracts.core.workout_execution.v1.bodyMetricUpdated"

// BodyMetricUpdatedConsumer listens for BodyMetricUpdated events from workout_execution
// and records the updated weight in the user's profile and periodic metrics history.
type BodyMetricUpdatedConsumer struct {
	reader            *kafka.Reader
	dlqWriter         sharedKafka.MessageWriter
	logMetricsHandler *command.LogPeriodicMetricsHandler
	outboxLogRepo     port.OutboxLogRepository
}

// NewBodyMetricUpdatedConsumer constructs a BodyMetricUpdatedConsumer.
func NewBodyMetricUpdatedConsumer(
	reader *kafka.Reader,
	logMetricsHandler *command.LogPeriodicMetricsHandler,
	outboxLogRepo port.OutboxLogRepository,
) *BodyMetricUpdatedConsumer {
	return &BodyMetricUpdatedConsumer{
		reader:            reader,
		logMetricsHandler: logMetricsHandler,
		outboxLogRepo:     outboxLogRepo,
	}
}

// WithDLQWriter configures a dead-letter queue writer for failed messages.
func (c *BodyMetricUpdatedConsumer) WithDLQWriter(
	writer sharedKafka.MessageWriter,
) *BodyMetricUpdatedConsumer {
	c.dlqWriter = writer
	return c
}

// Start runs the Kafka consumer loop until ctx is canceled.
func (c *BodyMetricUpdatedConsumer) Start(ctx context.Context) {
	slog.InfoContext(ctx, "Starting Profile BodyMetricUpdated Kafka Consumer")
	sharedKafka.RunConsumerLoop(
		ctx,
		c.reader,
		sharedKafka.ConsumerConfig{
			Name:        "ProfileBodyMetricUpdatedConsumer",
			MaxRetries:  3,
			BaseBackoff: 100 * time.Millisecond,
			DLQWriter:   c.dlqWriter,
		},
		func(ctx context.Context, msg *kafka.Message) error {
			return c.ProcessMessage(ctx, *msg)
		},
	)
}

// ProcessMessage processes a single Kafka message from workout_execution.events.
//
//nolint:gocritic // kafka.Message is passed by value matching consumer handler contract
func (c *BodyMetricUpdatedConsumer) ProcessMessage(ctx context.Context, msg kafka.Message) error {
	var event CloudEvent
	if err := json.Unmarshal(msg.Value, &event); err != nil {
		return fmt.Errorf("unmarshal cloudevent envelope: %w", err)
	}

	if event.Type != bodyMetricUpdatedEventType {
		return nil
	}

	if c.outboxLogRepo != nil && event.ID != "" {
		processed, err := c.outboxLogRepo.IsProcessed(ctx, event.ID)
		if err != nil {
			slog.WarnContext(ctx, "check outbox log idempotency failed",
				slog.String("event_id", event.ID), slog.Any("error", err))
		} else if processed {
			slog.DebugContext(ctx, "Event already processed in outbox_log, skipping",
				slog.String("event_id", event.ID))
			return nil
		}
	}

	var data workoutexecutionv1event.BodyMetricUpdated
	unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := unmarshaler.Unmarshal(event.Data, &data); err != nil {
		return fmt.Errorf("unmarshal body metric updated payload: %w", err)
	}

	if data.GetUserId() == "" || data.GetWeightKg() <= 0 {
		slog.WarnContext(ctx, "Skipping BodyMetricUpdated event with invalid userId or weightKg",
			slog.String("event_id", event.ID),
			slog.String("user_id", data.GetUserId()),
			slog.Float64("weight_kg", float64(data.GetWeightKg())))
		return nil
	}

	logID := event.ID
	if logID == "" {
		logID = uuid.NewString()
	}

	_, err := c.logMetricsHandler.Handle(ctx, command.LogPeriodicMetricsCommand{
		LogID:    logID,
		UserID:   data.GetUserId(),
		WeightKg: float64(data.GetWeightKg()),
	})
	if err != nil {
		return fmt.Errorf("handle body metric updated for user %s: %w", data.GetUserId(), err)
	}

	if c.outboxLogRepo != nil && event.ID != "" {
		logRecord := &port.OutboxLogRecord{
			ID:           event.ID,
			EventID:      event.ID,
			EventType:    event.Type,
			Payload:      msg.Value,
			PartitionKey: data.GetUserId(),
			Status:       "PROCESSED",
		}
		if logErr := c.outboxLogRepo.SaveLog(ctx, logRecord); logErr != nil {
			slog.WarnContext(ctx, "save outbox log after logging body metric",
				slog.String("event_id", event.ID), slog.Any("error", logErr))
		}
	}

	slog.InfoContext(ctx, "Processed BodyMetricUpdated event",
		slog.String("event_id", event.ID),
		slog.String("user_id", data.GetUserId()),
		slog.Float64("weight_kg", float64(data.GetWeightKg())))
	return nil
}
