package consumer

import (
	"context"
	"fmt"
	"strings"

	"github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	workoutexecutionv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/event"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	"google.golang.org/protobuf/encoding/protojson"
)

// WorkoutShareHandler rewards a shared workout.
type WorkoutShareHandler interface {
	Handle(ctx context.Context, cmd *command.RewardWorkoutShareCommand) error
}

// WorkoutShareConsumer turns WorkoutSessionShared events into share rewards.
type WorkoutShareConsumer struct {
	reader        *kafka.Reader
	dlqWriter     sharedKafka.MessageWriter
	handler       WorkoutShareHandler
	outboxLogRepo port.OutboxLogRepository
}

// WithDLQWriter sets the dead-letter writer.
func (c *WorkoutShareConsumer) WithDLQWriter(writer sharedKafka.MessageWriter) *WorkoutShareConsumer {
	c.dlqWriter = writer
	return c
}

// NewWorkoutShareConsumer builds the consumer.
func NewWorkoutShareConsumer(
	reader *kafka.Reader,
	handler WorkoutShareHandler,
	outboxLogRepo port.OutboxLogRepository,
) *WorkoutShareConsumer {
	return &WorkoutShareConsumer{reader: reader, handler: handler, outboxLogRepo: outboxLogRepo}
}

// Start runs the consume loop until ctx ends.
func (c *WorkoutShareConsumer) Start(ctx context.Context) {
	runConsumerLoop(ctx, "WorkoutShare", c.reader, c.dlqWriter, c.ProcessMessage)
}

// ProcessMessage handles one Kafka message.
func (c *WorkoutShareConsumer) ProcessMessage(ctx context.Context, msg *kafka.Message) error {
	return processIdempotentCloudEvent(
		ctx,
		msg,
		c.outboxLogRepo,
		func(eventType string) bool {
			return strings.Contains(eventType, "workoutSessionShared") ||
				strings.Contains(eventType, "WorkoutSessionShared")
		},
		func(ctx context.Context, ce *CloudEvent, _ *kafka.Message) error {
			var protoEv workoutexecutionv1event.WorkoutSessionShared
			if err := protojson.Unmarshal(ce.Data, &protoEv); err != nil {
				return fmt.Errorf("unmarshal proto WorkoutSessionShared: %w", err)
			}
			if c.handler == nil {
				return nil
			}
			cmd := &command.RewardWorkoutShareCommand{
				UserID:    protoEv.GetUserId(),
				SessionID: protoEv.GetSessionId(),
			}
			if protoEv.SharedAt != nil {
				cmd.SharedAt = protoEv.SharedAt.AsTime()
			}
			return c.handler.Handle(ctx, cmd)
		},
	)
}
