package command

import (
	"context"
	"log/slog"
	"time"

	domainEvent "github.com/viethung213/gym-companion/internal/workout_execution/domain/event"
)

// checkAndEmitRoomReady checks if both participants are present in the room and emits SoloMatchRoomReady if ready.
func (s *SoloTrackingService) checkAndEmitRoomReady(ctx context.Context, matchID string) (bool, error) {
	if s.liveSync == nil {
		return false, nil
	}
	ready, err := s.liveSync.IsMatchReady(ctx, matchID)
	if err != nil {
		return false, err
	}
	if ready {
		s.emitRoomReadyEvent(ctx, matchID)
	}
	return ready, nil
}

// CheckMatchReady checks if both participants are present in the room and emits SoloMatchRoomReady if ready.
func (s *SoloTrackingService) CheckMatchReady(ctx context.Context, matchID string) (bool, error) {
	return s.checkAndEmitRoomReady(ctx, matchID)
}

// emitRoomReadyEvent emits a SoloMatchRoomReady event to the outbox once per matchID across all instances.
func (s *SoloTrackingService) emitRoomReadyEvent(ctx context.Context, matchID string) {
	if s.eventRecorder == nil || s.liveSync == nil {
		return
	}
	claimed, err := s.liveSync.ClaimRoomReadyEmit(ctx, matchID)
	if err != nil {
		slog.WarnContext(ctx, "failed to claim SoloMatchRoomReady emission",
			slog.String("match_id", matchID),
			slog.Any("err", err),
		)
		return
	}
	if !claimed {
		return
	}
	readyEvt := &domainEvent.SoloMatchRoomReady{
		MatchID:   matchID,
		StartedAt: time.Now().UTC(),
	}
	if err := s.eventRecorder.RecordEvents(ctx, []any{readyEvt}); err != nil {
		if relErr := s.liveSync.ReleaseRoomReadyEmit(ctx, matchID); relErr != nil {
			slog.WarnContext(ctx, "failed to release SoloMatchRoomReady claim after outbox error",
				slog.String("match_id", matchID),
				slog.Any("err", relErr),
			)
		}
		slog.WarnContext(ctx, "failed to write SoloMatchRoomReady event to outbox",
			slog.String("match_id", matchID),
			slog.Any("err", err),
		)
		return
	}
	slog.InfoContext(ctx, "SoloMatchRoomReady event emitted to outbox",
		slog.String("match_id", matchID),
	)
}
