package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/segmentio/kafka-go"
	authv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/event"
	"github.com/viethung213/gym-companion/internal/profile/application/port"
	"github.com/viethung213/gym-companion/internal/profile/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/profile/domain/repository"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	"google.golang.org/protobuf/encoding/protojson"
)

type CloudEvent struct {
	SpecVersion     string          `json:"specversion"`
	ID              string          `json:"id"`
	Source          string          `json:"source"`
	Type            string          `json:"type"`
	Time            string          `json:"time"`
	DataContentType string          `json:"datacontenttype"`
	Data            json.RawMessage `json:"data"`
}

type UserRegisteredConsumer struct {
	reader        *kafka.Reader
	dlqWriter     sharedKafka.MessageWriter
	userRepo      repository.UserProfileRepository
	outboxLogRepo port.OutboxLogRepository
	txManager     port.TransactionManager
}

func (c *UserRegisteredConsumer) WithDLQWriter(writer sharedKafka.MessageWriter) *UserRegisteredConsumer {
	c.dlqWriter = writer
	return c
}

func NewUserRegisteredConsumer(
	reader *kafka.Reader,
	userRepo repository.UserProfileRepository,
	outboxLogRepo port.OutboxLogRepository,
	txManager port.TransactionManager,
) *UserRegisteredConsumer {
	return &UserRegisteredConsumer{
		reader:        reader,
		userRepo:      userRepo,
		outboxLogRepo: outboxLogRepo,
		txManager:     txManager,
	}
}

func (c *UserRegisteredConsumer) Start(ctx context.Context) {
	slog.InfoContext(ctx, "Starting Profile UserRegistered Kafka Consumer with Outbox Log & 3-Attempt Retry")
	sharedKafka.RunConsumerLoop(
		ctx,
		c.reader,
		sharedKafka.ConsumerConfig{
			Name:        "ProfileUserRegisteredConsumer",
			MaxRetries:  3,
			BaseBackoff: 100 * time.Millisecond,
			DLQWriter:   c.dlqWriter,
		},
		func(ctx context.Context, msg *kafka.Message) error {
			return c.ProcessMessage(ctx, *msg)
		},
	)
}

//nolint:gocritic // kafka.Message is passed by value matching consumer handler contract
func (c *UserRegisteredConsumer) ProcessMessage(ctx context.Context, msg kafka.Message) error {
	var event CloudEvent
	if err := json.Unmarshal(msg.Value, &event); err != nil {
		return fmt.Errorf("unmarshal cloudevent envelope: %w", err)
	}

	if event.Type != "contracts.generic.auth.v1.userRegistered" && event.Type != "UserRegistered" {
		// Ignore unrelated events on topic
		return nil
	}

	slog.InfoContext(ctx, "Profile UserRegisteredConsumer received event", slog.String("event_id", event.ID), slog.String("event_type", event.Type))

	// 1. Check Outbox Log Idempotency: skip if already processed
	if c.outboxLogRepo != nil && event.ID != "" {
		processed, err := c.outboxLogRepo.IsProcessed(ctx, event.ID)
		if err != nil {
			slog.WarnContext(ctx, "Error checking outbox log idempotency", slog.String("error", err.Error()))
		} else if processed {
			slog.DebugContext(ctx, "Event already processed in outbox_log, skipping (idempotent)", slog.String("event_id", event.ID))
			return nil
		}
	}

	var data authv1event.UserRegistered
	if err := protojson.Unmarshal(event.Data, &data); err != nil {
		// Fallback to standard json unmarshal if payload isn't strict proto json
		if errLegacy := json.Unmarshal(event.Data, &data); errLegacy != nil {
			return fmt.Errorf("unmarshal UserRegistered data payload: %w", err)
		}
	}

	if data.GetUserId() == "" {
		return nil
	}

	// 2. Retry mechanism up to 3 attempts with incremental backoff
	const maxRetries = 3
	var processErr error

	for attempt := 1; attempt <= maxRetries; attempt++ {
		processErr = c.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
			// Name and avatar only: onboarding asks for everything else. The
			// athlete may already have saved onboarding data; that row is kept.
			blankProfile, createErr := aggregate.NewBlankUserProfile(data.GetUserId(), time.Now())
			if createErr != nil {
				return fmt.Errorf("create blank profile: %w", createErr)
			}
			blankProfile.SetIdentity(data.GetFullName(), data.GetAvatarUrl())
			if saveErr := c.userRepo.CreateIfAbsent(txCtx, blankProfile); saveErr != nil {
				return fmt.Errorf("save blank profile: %w", saveErr)
			}

			// Record processed event in outbox_log for idempotency
			if c.outboxLogRepo != nil && event.ID != "" {
				logRecord := &port.OutboxLogRecord{
					ID:           event.ID,
					EventID:      event.ID,
					EventType:    event.Type,
					Payload:      msg.Value,
					PartitionKey: data.GetUserId(),
					Status:       "PROCESSED",
				}
				if logErr := c.outboxLogRepo.SaveLog(txCtx, logRecord); logErr != nil {
					return fmt.Errorf("save outbox log: %w", logErr)
				}
			}

			return nil
		})

		if processErr == nil {
			slog.InfoContext(ctx, "Successfully processed UserRegistered event",
				slog.Int("attempt", attempt), slog.Int("max_retries", maxRetries), slog.String("user_id", data.GetUserId()))
			return nil
		}

		slog.WarnContext(ctx, "Failed to process UserRegistered event",
			slog.Int("attempt", attempt), slog.Int("max_retries", maxRetries),
			slog.String("user_id", data.GetUserId()), slog.String("error", processErr.Error()))
		time.Sleep(time.Duration(attempt*100) * time.Millisecond)
	}

	// 3. Mark failed event in outbox_log if all retries failed
	if c.outboxLogRepo != nil && event.ID != "" {
		_ = c.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
			return c.outboxLogRepo.SaveLog(txCtx, &port.OutboxLogRecord{
				ID:           event.ID,
				EventID:      event.ID,
				EventType:    event.Type,
				Payload:      msg.Value,
				PartitionKey: data.GetUserId(),
				Status:       "FAILED",
				ErrorMessage: processErr.Error(),
			})
		})
	}

	return fmt.Errorf("failed to process UserRegistered event after %d attempts: %w", maxRetries, processErr)
}
