package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/notification/application/port"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
)

const (
	maxInboundRetries  = 3
	claimMaxRetries    = 3
	claimBaseBackoff   = 100 * time.Millisecond
	saveLogMaxAttempts = 3
	saveLogBaseBackoff = 50 * time.Millisecond
	saveLogTimeout     = 3 * time.Second
)

// calculateRetryProgression computes next retry count, target status, and scheduled next retry time.
func calculateRetryProgression(currentRetry int) (nextCount int, status string, nextRetryAt time.Time) {
	nextCount = currentRetry + 1
	if nextCount >= maxInboundRetries {
		return nextCount, "DEAD_LETTER", time.Time{}
	}
	if nextCount == 1 {
		return nextCount, "FAILED", time.Now().UTC().Add(10 * time.Second)
	}
	return nextCount, "FAILED", time.Now().UTC().Add(30 * time.Second)
}

func saveLogWithRetry(
	ctx context.Context,
	repo port.OutboxLogRepository,
	record *port.OutboxLogRecord,
) error {
	if repo == nil || record == nil {
		return nil
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveLogTimeout)
	defer cancel()

	var lastErr error
	for attempt := 1; attempt <= saveLogMaxAttempts; attempt++ {
		if err := repo.SaveLog(saveCtx, record); err != nil {
			lastErr = err
			if attempt < saveLogMaxAttempts {
				time.Sleep(time.Duration(attempt) * saveLogBaseBackoff)
			}
			continue
		}
		return nil
	}
	return lastErr
}

type cloudEventEnvelope struct {
	ID     string          `json:"id"`
	Source string          `json:"source"`
	Type   string          `json:"type"`
	Time   string          `json:"time"`
	Data   json.RawMessage `json:"data"`
}

// NotificationEventConsumer coordinates Kafka message consumption and delegates
// internal vs external events to specialized handlers.
type NotificationEventConsumer struct {
	reader          sharedKafka.MessageReader
	dlqWriter       sharedKafka.MessageWriter
	selfHandler     *SelfEventHandler
	externalHandler *ExternalEventHandler
}

func NewNotificationEventConsumer(
	reader sharedKafka.MessageReader,
	selfHandler *SelfEventHandler,
	externalHandler *ExternalEventHandler,
) *NotificationEventConsumer {
	return &NotificationEventConsumer{
		reader:          reader,
		selfHandler:     selfHandler,
		externalHandler: externalHandler,
	}
}

// WithDLQWriter attaches an optional dead letter queue writer to route unrecoverable failures.
func (c *NotificationEventConsumer) WithDLQWriter(writer sharedKafka.MessageWriter) *NotificationEventConsumer {
	c.dlqWriter = writer
	return c
}

// Start begins consuming Kafka messages continuously until the context is canceled.
// Flow: Fetch -> Parse & Claim (LogProcessed, retry up to 3x on DB/parse error -> DLQ) ->
// Commit Kafka immediately -> Dispatch once synchronously -> SaveLog.
func (c *NotificationEventConsumer) Start(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "Panic recovered in NotificationEventConsumer.Start", slog.Any("panic", r))
		}
	}()

	if c.reader == nil {
		slog.InfoContext(ctx, "Notification consumer skipping: Kafka reader is nil")
		return
	}

	slog.InfoContext(ctx, "Notification consumer started, listening for events")
	for {
		select {
		case <-ctx.Done():
			slog.InfoContext(ctx, "Notification consumer stopped: context cancelled")
			return
		default:
			msg, err := c.reader.FetchMessage(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				slog.ErrorContext(ctx, "Notification consumer fetch message error", slog.Any("error", err))
				time.Sleep(500 * time.Millisecond)
				continue
			}

			c.handleKafkaMessage(ctx, &msg)
		}
	}
}

func (c *NotificationEventConsumer) handleKafkaMessage(ctx context.Context, msg *kafka.Message) {
	var (
		env     cloudEventEnvelope
		claimed *port.OutboxLogRecord
		lastErr error
	)

	// 1. Parse & Claim in outbox_log (retry up to claimMaxRetries on transient DB/parse errors).
	for attempt := 1; attempt <= claimMaxRetries; attempt++ {
		func() {
			defer func() {
				if r := recover(); r != nil {
					lastErr = fmt.Errorf("panic claiming message: %v", r)
					slog.ErrorContext(ctx, "PANIC RECOVERED in NotificationEventConsumer claim",
						slog.String("topic", msg.Topic),
						slog.Int64("offset", msg.Offset),
						slog.Int("attempt", attempt),
						slog.Any("panic", r),
					)
				}
			}()
			env, claimed, lastErr = c.claimMessage(ctx, msg.Value)
		}()
		if lastErr == nil {
			break
		}
		if ctx.Err() != nil {
			return
		}
		backoff := time.Duration(attempt) * claimBaseBackoff
		slog.WarnContext(ctx, "Notification consumer claim failed, retrying",
			slog.Int("attempt", attempt),
			slog.Int("max_retries", claimMaxRetries),
			slog.Duration("backoff", backoff),
			slog.Any("error", lastErr),
		)
		time.Sleep(backoff)
	}

	if lastErr != nil {
		if !c.routeToDLQ(ctx, msg, lastErr) {
			slog.WarnContext(ctx, "Notification claim failed without DLQ routing; aborting offset commit to preserve At-Least-Once delivery",
				slog.String("topic", msg.Topic),
				slog.Int64("offset", msg.Offset),
			)
			time.Sleep(claimBaseBackoff)
			return
		}
		if commitErr := c.reader.CommitMessages(ctx, *msg); commitErr != nil {
			slog.ErrorContext(ctx, "Notification consumer commit error after DLQ",
				slog.String("topic", msg.Topic),
				slog.Int64("offset", msg.Offset),
				slog.Any("error", commitErr),
			)
		}
		return
	}

	// 2. Commit Kafka offset immediately once claimed in outbox_log (or ignored/duplicate).
	// If CommitMessages fails transiently, log a warning and still proceed to dispatch
	// so the event is not delayed until the 3-minute zombie timeout.
	if commitErr := c.reader.CommitMessages(ctx, *msg); commitErr != nil {
		slog.WarnContext(ctx, "Notification consumer commit error after claim; continuing dispatch",
			slog.String("topic", msg.Topic),
			slog.Int64("offset", msg.Offset),
			slog.Any("error", commitErr),
		)
	}

	if claimed == nil {
		return
	}

	// 3. Dispatch synchronously once; failures are persisted to outbox_log for InboundEventRetryWorker.
	func() {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(ctx, "PANIC RECOVERED in NotificationEventConsumer dispatch",
					slog.String("event_id", env.ID),
					slog.String("event_type", env.Type),
					slog.Any("panic", r),
				)
			}
		}()
		if err := c.dispatchClaimed(ctx, &env, msg.Value, claimed); err != nil {
			slog.WarnContext(ctx, "Notification initial dispatch failed; handed off to InboundEventRetryWorker",
				slog.String("event_id", env.ID),
				slog.String("event_type", env.Type),
				slog.Any("error", err),
			)
		}
	}()
}

func (c *NotificationEventConsumer) routeToDLQ(ctx context.Context, msg *kafka.Message, lastErr error) bool {
	if c.dlqWriter == nil {
		return false
	}
	dlqHeaders := make([]kafka.Header, len(msg.Headers), len(msg.Headers)+4)
	copy(dlqHeaders, msg.Headers)
	dlqHeaders = append(dlqHeaders,
		kafka.Header{Key: "x-original-topic", Value: []byte(msg.Topic)},
		kafka.Header{Key: "x-retry-count", Value: []byte(strconv.Itoa(claimMaxRetries))},
		kafka.Header{Key: "x-error-message", Value: []byte(lastErr.Error())},
		kafka.Header{Key: "x-failed-at", Value: []byte(time.Now().UTC().Format(time.RFC3339))},
	)
	dlqMsg := kafka.Message{
		Key:     msg.Key,
		Value:   msg.Value,
		Headers: dlqHeaders,
	}
	if pubErr := c.dlqWriter.WriteMessages(ctx, dlqMsg); pubErr != nil {
		slog.ErrorContext(ctx, "Notification consumer failed to publish to DLQ topic",
			slog.String("topic", msg.Topic),
			slog.Int64("offset", msg.Offset),
			slog.Any("error", pubErr),
		)
		return false
	}
	return true
}

func (c *NotificationEventConsumer) claimMessage(
	ctx context.Context,
	msgValue []byte,
) (cloudEventEnvelope, *port.OutboxLogRecord, error) {
	var env cloudEventEnvelope
	if err := json.Unmarshal(msgValue, &env); err != nil {
		slog.ErrorContext(ctx, "Unmarshal CloudEvent failed", slog.Any("error", err))
		return env, nil, err
	}

	if c.selfHandler != nil && c.selfHandler.CanHandle(env.Type) {
		claimed, err := c.selfHandler.Claim(ctx, &env, msgValue)
		return env, claimed, err
	}
	if c.externalHandler != nil && c.externalHandler.CanHandle(env.Type) {
		claimed, err := c.externalHandler.Claim(ctx, &env, msgValue)
		return env, claimed, err
	}
	return env, nil, nil
}

func (c *NotificationEventConsumer) dispatchClaimed(
	ctx context.Context,
	env *cloudEventEnvelope,
	msgValue []byte,
	claimed *port.OutboxLogRecord,
) error {
	if c.selfHandler != nil && c.selfHandler.CanHandle(env.Type) {
		return c.selfHandler.DispatchClaimed(ctx, env, msgValue, claimed)
	}
	if c.externalHandler != nil && c.externalHandler.CanHandle(env.Type) {
		return c.externalHandler.DispatchClaimed(ctx, env, msgValue, claimed)
	}
	return nil
}

// SelfHandler returns the handler for events originating from the Notification service itself.
func (c *NotificationEventConsumer) SelfHandler() *SelfEventHandler {
	return c.selfHandler
}

// ExternalHandler returns the handler for domain events originating from other external services.
func (c *NotificationEventConsumer) ExternalHandler() *ExternalEventHandler {
	return c.externalHandler
}

// ProcessMessage claims and dispatches a raw CloudEvent payload.
func (c *NotificationEventConsumer) ProcessMessage(ctx context.Context, msgValue []byte) error {
	env, claimed, err := c.claimMessage(ctx, msgValue)
	if err != nil {
		return err
	}
	if claimed == nil {
		return nil
	}
	return c.dispatchClaimed(ctx, &env, msgValue, claimed)
}

// ProcessClaimedMessage dispatches an outbox_log record already claimed by InboundEventRetryWorker
// without re-running LogProcessed.
func (c *NotificationEventConsumer) ProcessClaimedMessage(ctx context.Context, logRec *port.OutboxLogRecord) error {
	if logRec == nil {
		return nil
	}
	var env cloudEventEnvelope
	if err := json.Unmarshal(logRec.Payload, &env); err != nil {
		slog.ErrorContext(ctx, "Unmarshal claimed CloudEvent failed",
			slog.String("event_id", logRec.EventID),
			slog.Any("error", err),
		)
		return err
	}
	return c.dispatchClaimed(ctx, &env, logRec.Payload, logRec)
}
