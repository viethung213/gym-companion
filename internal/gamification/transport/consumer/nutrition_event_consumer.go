package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	appService "github.com/viethung213/gym-companion/internal/gamification/application/service"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
)

type NutritionPayload struct {
	UserID       string `json:"userId"`
	ActivityDate string `json:"activityDate"`
	MealLogID    string `json:"mealLogId"`
	LoggedAt     string `json:"loggedAt"`
}

type NutritionActivityHandler interface {
	Handle(ctx context.Context, cmd command.ProcessNutritionActivityCommand) error
}

type NutritionEventConsumer struct {
	reader        *kafka.Reader
	dlqWriter     sharedKafka.MessageWriter
	handler       NutritionActivityHandler
	outboxLogRepo port.OutboxLogRepository
	inbox         appService.ActivityInbox
	onQueued      func()
}

func (c *NutritionEventConsumer) WithDLQWriter(writer sharedKafka.MessageWriter) *NutritionEventConsumer {
	c.dlqWriter = writer
	return c
}

func NewNutritionEventConsumer(
	reader *kafka.Reader,
	handler NutritionActivityHandler,
	outboxLogRepo port.OutboxLogRepository,
) *NutritionEventConsumer {
	return &NutritionEventConsumer{
		reader:        reader,
		handler:       handler,
		outboxLogRepo: outboxLogRepo,
	}
}

func (c *NutritionEventConsumer) Start(ctx context.Context) {
	runConsumerLoop(ctx, "NutritionEvent", c.reader, c.dlqWriter, c.ProcessMessage)
}

func (c *NutritionEventConsumer) ProcessMessage(ctx context.Context, msg *kafka.Message) error {
	return processIdempotentCloudEvent(
		ctx,
		msg,
		c.outboxLogRepo,
		func(eventType string) bool {
			eventType = strings.ToLower(eventType)
			return eventType == "contracts.core.nutrition.v1.event.meallogged" ||
				eventType == "contracts.core.nutrition.v1.meallogged"
		},
		func(ctx context.Context, ce *CloudEvent, msg *kafka.Message) error {
			var payload NutritionPayload
			if err := json.Unmarshal(ce.Data, &payload); err != nil {
				return fmt.Errorf("unmarshal nutrition payload: %w", err)
			}

			userID := payload.UserID
			if userID == "" {
				userID = string(msg.Key)
			}
			at, err := nutritionActivityTime(payload, ce.Time)
			if err != nil {
				return err
			}

			cmd := command.ProcessNutritionActivityCommand{
				UserID: userID, ActivityDate: at.UTC().Format(time.DateOnly), RecordedAt: at.UTC(),
			}
			if c.inbox != nil {
				id := payload.MealLogID
				if id == "" {
					id = ce.ID
				}
				if id == "" || userID == "" {
					return errors.New("nutrition event is missing identity")
				}
				return enqueueActivity(ctx, c.inbox, appService.PendingNutrition(id, &cmd), c.onQueued)
			}
			if c.handler == nil {
				return nil
			}
			return c.handler.Handle(ctx, cmd)
		},
	)
}

func nutritionActivityTime(payload NutritionPayload, envelopeTime string) (time.Time, error) {
	if payload.LoggedAt != "" {
		at, err := time.Parse(time.RFC3339Nano, payload.LoggedAt)
		if err != nil {
			return time.Time{}, fmt.Errorf("parse meal logged_at: %w", err)
		}
		return at, nil
	}
	if payload.ActivityDate != "" {
		at, err := time.Parse(time.DateOnly, payload.ActivityDate)
		if err != nil {
			return time.Time{}, fmt.Errorf("parse legacy nutrition activity date: %w", err)
		}
		return at, nil
	}
	at, err := time.Parse(time.RFC3339Nano, envelopeTime)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse nutrition event time: %w", err)
	}
	return at, nil
}
