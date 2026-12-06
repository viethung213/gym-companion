package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	appService "github.com/viethung213/gym-companion/internal/gamification/application/service"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
)

const (
	consumerMaxRetries  = 3
	consumerBaseBackoff = 100 * time.Millisecond
)

var errActivityInboxUnavailable = errors.New("streak activity inbox unavailable")

func enqueueActivity(
	ctx context.Context, inbox appService.ActivityInbox, activity appService.PendingActivity, onQueued func(),
) error {
	if err := inbox.Put(ctx, activity); err != nil {
		return fmt.Errorf("%w: %w", errActivityInboxUnavailable, err)
	}
	if onQueued != nil {
		onQueued()
	}
	return nil
}

type CloudEvent struct {
	SpecVersion     string          `json:"specversion"`
	ID              string          `json:"id"`
	Source          string          `json:"source"`
	Type            string          `json:"type"`
	Time            string          `json:"time"`
	DataContentType string          `json:"datacontenttype"`
	Data            json.RawMessage `json:"data"`
}

func runConsumerLoop(
	ctx context.Context,
	name string,
	reader *kafka.Reader,
	dlqWriter sharedKafka.MessageWriter,
	processFn func(ctx context.Context, msg *kafka.Message) error,
) {
	sharedKafka.RunConsumerLoop(
		ctx,
		reader,
		sharedKafka.ConsumerConfig{
			Name:                  name,
			MaxRetries:            consumerMaxRetries,
			BaseBackoff:           consumerBaseBackoff,
			DLQWriter:             dlqWriter,
			KeepPending:           func(err error) bool { return errors.Is(err, errActivityInboxUnavailable) },
			PreservePendingOffset: true,
		},
		processFn,
	)
}

func processIdempotentCloudEvent(
	ctx context.Context,
	msg *kafka.Message,
	outboxLogRepo port.OutboxLogRepository,
	matchType func(eventType string) bool,
	handleData func(ctx context.Context, ce *CloudEvent, msg *kafka.Message) error,
) error {
	if msg == nil {
		return errors.New("kafka message is nil")
	}

	var ce CloudEvent
	if err := json.Unmarshal(msg.Value, &ce); err != nil {
		return fmt.Errorf("unmarshal cloudevent envelope: %w", err)
	}

	if !matchType(ce.Type) {
		return nil
	}

	if outboxLogRepo != nil && ce.ID != "" {
		processed, err := outboxLogRepo.IsProcessed(ctx, ce.ID)
		if err != nil {
			slog.WarnContext(ctx, "check outbox log processed failed", "event_id", ce.ID, "error", err)
		} else if processed {
			return nil
		}
	}

	if err := handleData(ctx, &ce, msg); err != nil {
		if outboxLogRepo != nil && ce.ID != "" {
			if logErr := outboxLogRepo.SaveLog(ctx, &port.OutboxLogRecord{
				EventID:      ce.ID,
				EventType:    ce.Type,
				Payload:      msg.Value,
				PartitionKey: string(msg.Key),
				Status:       "FAILED",
				ErrorMessage: err.Error(),
			}); logErr != nil {
				slog.WarnContext(ctx, "save failed outbox log error", "event_id", ce.ID, "error", logErr)
			}
		}
		return err
	}

	if outboxLogRepo != nil && ce.ID != "" {
		if logErr := outboxLogRepo.SaveLog(ctx, &port.OutboxLogRecord{
			EventID:      ce.ID,
			EventType:    ce.Type,
			Payload:      msg.Value,
			PartitionKey: string(msg.Key),
			Status:       "PROCESSED",
		}); logErr != nil {
			slog.WarnContext(ctx, "save processed outbox log error", "event_id", ce.ID, "error", logErr)
		}
	}

	return nil
}
