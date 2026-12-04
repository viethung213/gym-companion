package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
)

type soloMatchRoomReadyData struct {
	MatchID   string `json:"matchId"`
	StartedAt string `json:"startedAt,omitempty"`
}

// SoloMatchRoomReadyConsumer listens to SoloMatchRoomReady events from workout_execution
// and activates the match from PENDING_READY to IN_PROGRESS.
type SoloMatchRoomReadyConsumer struct {
	handler       *command.ActivateMatchRoomHandler
	outboxLogRepo port.OutboxLogRepository
}

// NewSoloMatchRoomReadyConsumer constructs a new SoloMatchRoomReadyConsumer.
func NewSoloMatchRoomReadyConsumer(
	handler *command.ActivateMatchRoomHandler,
	outboxLogRepo port.OutboxLogRepository,
) *SoloMatchRoomReadyConsumer {
	return &SoloMatchRoomReadyConsumer{
		handler:       handler,
		outboxLogRepo: outboxLogRepo,
	}
}

func isSoloMatchRoomReadyEvent(eventType string) bool {
	return strings.HasSuffix(eventType, "soloMatchRoomReady") ||
		strings.HasSuffix(eventType, "SoloMatchRoomReady") ||
		eventType == "contracts.core.workout_execution.v1.soloMatchRoomReady"
}

// HandleMessage parses SoloMatchRoomReady CloudEvent and transitions match to IN_PROGRESS.
// Enforces Terminal State Rule: If match was already CANCELLED, it is NEVER reactivated.
func (c *SoloMatchRoomReadyConsumer) HandleMessage(ctx context.Context, rawPayload []byte) error {
	var env cloudEventEnvelope
	if err := json.Unmarshal(rawPayload, &env); err != nil {
		return fmt.Errorf("solo match room ready consumer: unmarshal cloudevent: %w", err)
	}

	if !isSoloMatchRoomReadyEvent(env.Type) {
		return nil
	}

	if c.outboxLogRepo != nil && env.ID != "" {
		processed, err := c.outboxLogRepo.IsProcessed(ctx, env.ID)
		if err != nil {
			slog.WarnContext(ctx, "OutboxLog IsProcessed error", slog.String("event_id", env.ID), slog.String("error", err.Error()))
		} else if processed {
			slog.DebugContext(ctx, "Event already processed, skipping (Idempotent)", slog.String("event_id", env.ID))
			return nil
		}
	}

	var data soloMatchRoomReadyData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return fmt.Errorf("solo match room ready consumer: unmarshal data: %w", err)
	}

	if data.MatchID == "" {
		return nil
	}

	var startedAt time.Time
	if data.StartedAt != "" {
		if parsed, err := time.Parse(time.RFC3339, data.StartedAt); err == nil {
			startedAt = parsed
		}
	}

	procErr := c.handler.Handle(ctx, command.ActivateMatchRoomCommand{MatchID: data.MatchID, StartedAt: startedAt})

	if c.outboxLogRepo != nil && env.ID != "" {
		status := "PROCESSED"
		errMsg := ""
		if procErr != nil {
			status = "FAILED"
			errMsg = procErr.Error()
		}
		if saveErr := c.outboxLogRepo.Save(ctx, env.ID, env.Type, rawPayload, data.MatchID, status, errMsg); saveErr != nil {
			slog.WarnContext(ctx, "Failed to save outbox log for event", slog.String("event_id", env.ID), slog.String("error", saveErr.Error()))
		}
	}

	return procErr
}
