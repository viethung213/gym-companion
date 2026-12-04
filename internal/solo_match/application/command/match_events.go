package command

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/repository"
)

// botParticipantID returns the bot playing in the match, or "" when both players are human.
func botParticipantID(ctx context.Context, botRepo repository.BotRepository, match *aggregate.SoloMatch) (string, error) {
	if botRepo == nil {
		return "", nil
	}
	for _, p := range match.Participants() {
		isBot, err := botRepo.IsBot(ctx, p.UserID())
		if err != nil {
			return "", fmt.Errorf("check %s is bot: %w", p.UserID(), err)
		}
		if isBot {
			return p.UserID(), nil
		}
	}
	return "", nil
}

func winnerIDOf(match *aggregate.SoloMatch) string {
	if match.WinnerID() == nil {
		return ""
	}
	return *match.WinnerID()
}

// endedAtOf is when the match ended, falling back to fallback for a match the aggregate left open.
func endedAtOf(match *aggregate.SoloMatch, fallback time.Time) time.Time {
	if match.EndedAt() == nil {
		return fallback.UTC()
	}
	return *match.EndedAt()
}

// completedEvent carries the final scores that rating, history and bot cleanup consume.
func completedEvent(match *aggregate.SoloMatch, botUserID string, completedAt time.Time) *event.SoloMatchCompleted {
	p1, p2 := match.Participants()[0], match.Participants()[1]
	return &event.SoloMatchCompleted{
		MatchID:       match.ID(),
		ExerciseID:    match.ExerciseID(),
		ChallengeType: match.ChallengeType().String(),
		WinnerID:      winnerIDOf(match),
		IsDraw:        match.IsDraw(),
		Player1ID:     p1.UserID(),
		Player1Score:  p1.Score().Value(),
		Player2ID:     p2.UserID(),
		Player2Score:  p2.Score().Value(),
		BotUserID:     botUserID,
		CompletedAt:   completedAt,
	}
}

// ignoreLateWorkoutEvent reports whether a workout result or abort arrived after the match ended,
// for example after a cancel; it is dropped instead of retried. A match that has not started yet
// is not ignored, because its room activation may still be on the way.
func ignoreLateWorkoutEvent(ctx context.Context, match *aggregate.SoloMatch, kind, userID string) bool {
	if !match.Status().IsFinal() {
		return false
	}
	slog.InfoContext(ctx, "Ignoring workout event for an ended match",
		slog.String("kind", kind),
		slog.String("match_id", match.ID()),
		slog.String("user_id", userID),
		slog.Any("status", match.Status()))
	return true
}
