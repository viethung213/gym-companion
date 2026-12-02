package kafka

import (
	"context"
	"errors"
	"fmt"

	"github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/event"
)

// Publisher implements port.BrokerPublisher for Kafka.
type Publisher struct {
	writer        *kafka.Writer
	notifications *kafka.Writer
}

var _ port.BrokerPublisher = (*Publisher)(nil)

// NewPublisher creates a new Kafka publisher instance.
func NewPublisher(writer, notifications *kafka.Writer) *Publisher {
	return &Publisher{
		writer: writer, notifications: notifications,
	}
}

// PublishBatch writes multiple outbox records to Kafka in a single batch.
func (p *Publisher) PublishBatch(ctx context.Context, records []*port.OutboxRecord) error {
	var msgs, notificationMsgs []kafka.Message
	for _, r := range records {
		msg := kafka.Message{
			Key:   []byte(r.PartitionKey),
			Value: r.Payload,
		}
		if r.EventType == event.InviteNotificationEventType {
			notificationMsgs = append(notificationMsgs, msg)
		} else {
			msgs = append(msgs, msg)
		}
	}
	if len(msgs) > 0 {
		if p.writer == nil {
			return errors.New("solo match kafka writer is unavailable")
		}
		if err := p.writer.WriteMessages(ctx, msgs...); err != nil {
			return fmt.Errorf("write solo_match kafka batch messages: %w", err)
		}
	}
	if len(notificationMsgs) > 0 {
		if p.notifications == nil {
			return errors.New("solo notification kafka writer is unavailable")
		}
		if err := p.notifications.WriteMessages(ctx, notificationMsgs...); err != nil {
			return fmt.Errorf("write solo invite notifications: %w", err)
		}
	}

	return nil
}

// Close is a no-op as the shared Kafka connection registry handles writer lifecycle.
func (p *Publisher) Close() error {
	return nil
}
