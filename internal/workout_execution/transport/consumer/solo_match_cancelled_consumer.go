package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
)

type soloMatchCancelledData struct {
	MatchID string `json:"matchId"`
	Reason  string `json:"reason,omitempty"`
}

// SoloMatchCancelledConsumer turns SoloMatchCancelled events into CloseSoloMatch commands.
type SoloMatchCancelledConsumer struct {
	closeMatch    *command.CloseSoloMatchHandler
	outboxLogRepo port.OutboxLogRepository
}

func NewSoloMatchCancelledConsumer(
	closeMatch *command.CloseSoloMatchHandler,
	outboxLogRepo port.OutboxLogRepository,
) *SoloMatchCancelledConsumer {
	return &SoloMatchCancelledConsumer{
		closeMatch:    closeMatch,
		outboxLogRepo: outboxLogRepo,
	}
}

func isSoloMatchCancelledEvent(eventType string) bool {
	return strings.HasSuffix(eventType, "soloMatchCancelled") ||
		strings.HasSuffix(eventType, "SoloMatchCancelled") ||
		eventType == "contracts.core.solo_match.v1.soloMatchCancelled"
}

// HandleMessage parses SoloMatchCancelled CloudEvent and performs immediate room and bot cleanup.
func (c *SoloMatchCancelledConsumer) HandleMessage(ctx context.Context, rawPayload []byte) error {
	var env cloudEventEnvelope
	if err := json.Unmarshal(rawPayload, &env); err != nil {
		return fmt.Errorf("solo match cancelled consumer: unmarshal cloudevent: %w", err)
	}

	if !isSoloMatchCancelledEvent(env.Type) {
		return nil
	}

	if c.outboxLogRepo != nil && env.ID != "" {
		processed, err := c.outboxLogRepo.IsProcessed(ctx, env.ID)
		if err != nil {
			slog.WarnContext(ctx, "Warning checking outbox_log idempotency", slog.String("event_id", env.ID), slog.String("error", err.Error()))
		} else if processed {
			return nil
		}
	}

	var data soloMatchCancelledData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return fmt.Errorf("solo match cancelled consumer: unmarshal data payload: %w", err)
	}

	if data.MatchID == "" {
		return nil
	}

	slog.InfoContext(ctx, "Received SoloMatchCancelled, closing match room",
		slog.String("match_id", data.MatchID),
		slog.String("reason", data.Reason),
	)
	if err := c.closeMatch.Handle(ctx, command.CloseSoloMatchCommand{MatchID: data.MatchID, Reason: data.Reason}); err != nil {
		return fmt.Errorf("solo match cancelled consumer: close match %s: %w", data.MatchID, err)
	}

	if c.outboxLogRepo != nil && env.ID != "" {
		logRecord := &port.OutboxLogRecord{
			ID:           env.ID,
			EventID:      env.ID,
			EventType:    env.Type,
			Payload:      rawPayload,
			PartitionKey: data.MatchID,
			Status:       "PROCESSED",
		}
		if saveErr := c.outboxLogRepo.SaveLog(ctx, logRecord); saveErr != nil {
			slog.WarnContext(ctx, "Failed to save outbox log for event", slog.String("event_id", env.ID), slog.String("error", saveErr.Error()))
		}
	}

	return nil
}
