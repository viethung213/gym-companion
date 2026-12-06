package consumer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	appService "github.com/viethung213/gym-companion/internal/gamification/application/service"
	workoutexecutionv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/event"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	"google.golang.org/protobuf/encoding/protojson"
)

type WorkoutEventConsumer struct {
	reader        *kafka.Reader
	dlqWriter     sharedKafka.MessageWriter
	coordinator   *appService.ActivityIngestionCoordinator
	outboxLogRepo port.OutboxLogRepository
	inbox         appService.ActivityInbox
	onQueued      func()
}

func (c *WorkoutEventConsumer) WithDLQWriter(writer sharedKafka.MessageWriter) *WorkoutEventConsumer {
	c.dlqWriter = writer
	return c
}

func NewWorkoutEventConsumer(
	reader *kafka.Reader,
	coordinator *appService.ActivityIngestionCoordinator,
	outboxLogRepo port.OutboxLogRepository,
) *WorkoutEventConsumer {
	return &WorkoutEventConsumer{
		reader:        reader,
		coordinator:   coordinator,
		outboxLogRepo: outboxLogRepo,
	}
}

func (c *WorkoutEventConsumer) Start(ctx context.Context) {
	runConsumerLoop(ctx, "WorkoutEvent", c.reader, c.dlqWriter, c.ProcessMessage)
}

func (c *WorkoutEventConsumer) ProcessMessage(ctx context.Context, msg *kafka.Message) error {
	return processIdempotentCloudEvent(
		ctx,
		msg,
		c.outboxLogRepo,
		func(eventType string) bool {
			return strings.Contains(eventType, "workoutSessionCompleted") ||
				strings.Contains(eventType, "WorkoutSessionCompleted")
		},
		func(ctx context.Context, ce *CloudEvent, _ *kafka.Message) error {
			var protoEv workoutexecutionv1event.WorkoutSessionCompleted
			if err := protojson.Unmarshal(ce.Data, &protoEv); err != nil {
				return fmt.Errorf("unmarshal proto WorkoutSessionCompleted: %w", err)
			}

			completedAt := protoEv.GetCompletedAt().AsTime()
			if protoEv.GetCompletedAt() == nil {
				var err error
				completedAt, err = time.Parse(time.RFC3339Nano, ce.Time)
				if err != nil {
					return fmt.Errorf("parse workout completion time: %w", err)
				}
			}

			cmd := &command.ProcessWorkoutXpCommand{
				UserID:           protoEv.GetUserId(),
				SessionID:        protoEv.GetSessionId(),
				ActivityDate:     completedAt.UTC().Format("2006-01-02"),
				TotalSets:        protoEv.GetTotalSets(),
				TotalVolumeKg:    float64(protoEv.GetTotalVolume()),
				AverageFormScore: protoEv.AverageFormScore,
				HasNewPR:         false,
				CompletedAt:      completedAt,
			}
			if c.inbox != nil {
				if cmd.SessionID == "" || cmd.UserID == "" {
					return errors.New("workout event is missing identity")
				}
				return enqueueActivity(ctx, c.inbox, appService.PendingWorkout(cmd), c.onQueued)
			}
			return c.coordinator.IngestWorkoutSession(ctx, cmd)
		},
	)
}
