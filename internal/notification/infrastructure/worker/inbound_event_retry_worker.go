package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/viethung213/gym-companion/internal/notification/application/port"
)

// MessageDispatcher dispatches already-claimed inbound CloudEvent records across all notification channels.
type MessageDispatcher interface {
	ProcessClaimedMessage(ctx context.Context, logRec *port.OutboxLogRecord) error
}

type InboundEventRetryWorker struct {
	outboxLogRepo port.OutboxLogRepository
	dispatcher    MessageDispatcher
	interval      time.Duration
}

func NewInboundEventRetryWorker(
	outboxLogRepo port.OutboxLogRepository,
	dispatcher MessageDispatcher,
	interval time.Duration,
) *InboundEventRetryWorker {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	return &InboundEventRetryWorker{
		outboxLogRepo: outboxLogRepo,
		dispatcher:    dispatcher,
		interval:      interval,
	}
}

func (w *InboundEventRetryWorker) Start(ctx context.Context) error {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "Panic recovered in InboundEventRetryWorker", slog.Any("panic", r))
		}
	}()

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	slog.InfoContext(ctx, "Started Notification InboundEventRetryWorker", slog.Duration("interval", w.interval))

	for {
		select {
		case <-ctx.Done():
			slog.InfoContext(ctx, "Stopping Notification InboundEventRetryWorker due to context cancellation")
			return nil
		case <-ticker.C:
			if err := w.processFailedLogs(ctx); err != nil {
				slog.ErrorContext(ctx, "Notification InboundEventRetryWorker processing error", slog.String("error", err.Error()))
			}
		}
	}
}

func (w *InboundEventRetryWorker) processFailedLogs(ctx context.Context) error {
	if w.outboxLogRepo == nil || w.dispatcher == nil {
		return nil
	}

	claimedLogs, err := w.outboxLogRepo.ClaimFailedLogs(ctx, 50)
	if err != nil {
		return err
	}

	if len(claimedLogs) == 0 {
		return nil
	}

	slog.InfoContext(ctx, "Claimed failed inbound events for retry", slog.Int("count", len(claimedLogs)))

	for _, logRec := range claimedLogs {
		if err := w.dispatcher.ProcessClaimedMessage(ctx, logRec); err != nil {
			slog.WarnContext(ctx, "Inbound event retry dispatch failed; outcome saved by dispatcher",
				slog.String("log_id", logRec.ID),
				slog.String("event_id", logRec.EventID),
				slog.Int("prior_retry_count", logRec.RetryCount),
				slog.String("error", err.Error()),
			)
		} else {
			slog.InfoContext(ctx, "Retry SUCCESS for inbound log",
				slog.String("log_id", logRec.ID),
				slog.String("event_id", logRec.EventID),
			)
		}
	}

	return nil
}
