package command

import (
	"context"
	"fmt"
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
