package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/segmentio/kafka-go"
	authv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/event"
	profilev1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/event"
	"github.com/viethung213/gym-companion/internal/nutrition/application/command"
	"github.com/viethung213/gym-companion/internal/nutrition/application/port"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type CloudEventEnvelope struct {
	SpecVersion     string          `json:"specversion"`
	ID              string          `json:"id"`
	Source          string          `json:"source"`
	Type            string          `json:"type"`
	Time            string          `json:"time"`
	DataContentType string          `json:"datacontenttype"`
	Data            json.RawMessage `json:"data"`
}

// todayPlanEnsurer builds today's menu when the profile is ready for one.
type todayPlanEnsurer interface {
	Handle(ctx context.Context, userID string) (*aggregate.NutritionPlan, error)
}

// ProfileEventConsumer seeds meal schedules on registration and builds today's
// menu once a profile change leaves it ready for one.
type ProfileEventConsumer struct {
	reader        *kafka.Reader
	dlqWriter     sharedKafka.MessageWriter
	planRepo      repository.NutritionPlanRepository
	outboxLogRepo port.OutboxLogRepository
	todayPlan     todayPlanEnsurer
}

func (c *ProfileEventConsumer) WithDLQWriter(writer sharedKafka.MessageWriter) *ProfileEventConsumer {
	c.dlqWriter = writer
	return c
}

func NewProfileEventConsumer(
	reader *kafka.Reader,
	planRepo repository.NutritionPlanRepository,
	outboxLogRepo port.OutboxLogRepository,
	todayPlan todayPlanEnsurer,
) *ProfileEventConsumer {
	return &ProfileEventConsumer{
		reader:        reader,
		planRepo:      planRepo,
		outboxLogRepo: outboxLogRepo,
		todayPlan:     todayPlan,
	}
}

func (c *ProfileEventConsumer) Start(ctx context.Context) error {
	if c.reader == nil {
		slog.InfoContext(ctx, "Reader is nil, skipping consumer loop")
		return nil
	}

	slog.InfoContext(ctx, "Started listening to Kafka events (UserRegistered, ProfileUpdated, ProfileCompleted)")
	sharedKafka.RunConsumerLoop(
		ctx,
		c.reader,
		sharedKafka.ConsumerConfig{
			Name:        "NutritionProfileEventConsumer",
			MaxRetries:  3,
			BaseBackoff: 100 * time.Millisecond,
			DLQWriter:   c.dlqWriter,
		},
		func(ctx context.Context, msg *kafka.Message) error {
			return c.ProcessMessage(ctx, *msg)
		},
	)
	return nil
}

//nolint:gocritic // kafka.Message is passed by value per kafka consumer library design
func (c *ProfileEventConsumer) ProcessMessage(ctx context.Context, msg kafka.Message) error {
	var env CloudEventEnvelope
	if err := json.Unmarshal(msg.Value, &env); err != nil {
		return fmt.Errorf("unmarshal cloudevent envelope: %w", err)
	}

	// 1. Check Outbox Log Idempotency: skip if already processed
	if c.outboxLogRepo != nil && env.ID != "" {
		processed, err := c.outboxLogRepo.IsProcessed(ctx, env.ID)
		if err != nil {
			slog.WarnContext(ctx, "Warning checking outbox log idempotency", slog.Any("error", err))
		} else if processed {
			slog.DebugContext(ctx, "Event already processed in outbox_log, skipping", slog.String("event_id", env.ID))
			return nil
		}
	}

	defaultSchedules := map[string]string{
		"BREAKFAST": "07:00",
		"LUNCH":     "12:00",
		"SNACK":     "15:30",
		"DINNER":    "19:00",
	}

	var processErr error

	switch env.Type {
	case "contracts.generic.auth.v1.userRegistered", "UserRegistered":
		var data authv1event.UserRegistered
		if err := protojson.Unmarshal(env.Data, &data); err != nil {
			if errLegacy := json.Unmarshal(env.Data, &data); errLegacy != nil {
				processErr = fmt.Errorf("unmarshal UserRegistered data payload: %w", err)
				c.saveLog(ctx, msg.Value, env, "", "FAILED", processErr)
				return processErr
			}
		}

		userID := data.GetUserId()
		if userID == "" {
			return nil
		}

		if err := c.planRepo.SaveUserMealSchedules(ctx, userID, defaultSchedules); err != nil {
			processErr = fmt.Errorf("save default user meal schedules: %w", err)
			c.saveLog(ctx, msg.Value, env, userID, "FAILED", processErr)
			return processErr
		}
		slog.InfoContext(ctx, "Seeded default meal schedule SQL records for new user", slog.String("user_id", userID))
		c.saveLog(ctx, msg.Value, env, userID, "PROCESSED", nil)

	case "contracts.supporting.profile.v1.event.ProfileUpdated", "ProfileUpdated":
		var data profilev1event.ProfileUpdated
		if err := unmarshalPayload(env.Data, &data); err != nil {
			processErr = fmt.Errorf("unmarshal ProfileUpdated payload: %w", err)
			c.saveLog(ctx, msg.Value, env, "", "FAILED", processErr)
			return processErr
		}
		if loc := data.GetPreferredLocale(); loc != "" {
			ctx = i18n.WithLocale(ctx, i18n.Normalize(loc))
		}
		return c.ensureTodayPlan(ctx, msg.Value, env, data.GetUserId())

	case "contracts.supporting.profile.v1.event.ProfileCompleted", "ProfileCompleted":
		var data profilev1event.ProfileCompleted
		if err := unmarshalPayload(env.Data, &data); err != nil {
			processErr = fmt.Errorf("unmarshal ProfileCompleted payload: %w", err)
			c.saveLog(ctx, msg.Value, env, "", "FAILED", processErr)
			return processErr
		}
		return c.ensureTodayPlan(ctx, msg.Value, env, data.GetUserId())
	}

	return nil
}

// ensureTodayPlan builds today's menu after a profile change; a profile not
// ready for one is acknowledged and skipped.
//
//nolint:gocritic // env envelope value object is passed by value per helper design
func (c *ProfileEventConsumer) ensureTodayPlan(ctx context.Context, raw []byte, env CloudEventEnvelope, userID string) error {
	if userID == "" || c.todayPlan == nil {
		return nil
	}
	_, err := c.todayPlan.Handle(ctx, userID)
	switch {
	case errors.Is(err, command.ErrProfileNotReadyForMenu):
		slog.DebugContext(ctx, "Profile not ready for a menu yet", slog.String("user_id", userID))
		c.saveLog(ctx, raw, env, userID, "SKIPPED", nil)
		return nil
	case err != nil:
		slog.ErrorContext(ctx, "Building today's menu failed", slog.String("user_id", userID), slog.Any("error", err))
		c.saveLog(ctx, raw, env, userID, "FAILED", err)
		return err
	}
	c.saveLog(ctx, raw, env, userID, "PROCESSED", nil)
	return nil
}

// unmarshalPayload reads a proto JSON payload, falling back to plain JSON.
func unmarshalPayload(data []byte, msg proto.Message) error {
	if err := protojson.Unmarshal(data, msg); err != nil {
		if legacyErr := json.Unmarshal(data, msg); legacyErr != nil {
			return err
		}
	}
	return nil
}

//nolint:gocritic // env envelope value object is passed by value per helper design
func (c *ProfileEventConsumer) saveLog(ctx context.Context, rawPayload []byte, env CloudEventEnvelope, userID, status string, err error) {
	if c.outboxLogRepo == nil || env.ID == "" {
		return
	}
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	payload := rawPayload
	if len(payload) == 0 {
		payload = env.Data
	}
	logRecord := &port.OutboxLogRecord{
		ID:           env.ID,
		EventID:      env.ID,
		EventType:    env.Type,
		Payload:      payload,
		PartitionKey: userID,
		Status:       status,
		ErrorMessage: errMsg,
	}
	if saveErr := c.outboxLogRepo.SaveLog(ctx, logRecord); saveErr != nil {
		slog.WarnContext(ctx, "Warning: failed to save outbox log for event", slog.String("event_id", env.ID), slog.Any("error", saveErr))
	}
}
