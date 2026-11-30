package port

import (
	"context"

	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

// MatchStarter creates matches for the queue, the bot fallback and invites.
type MatchStarter interface {
	StartPvP(ctx context.Context, player1ID, player2ID string, source valueobject.MatchSource) (*aggregate.SoloMatch, error)
	StartWithBot(ctx context.Context, userID, botUserID string) (*aggregate.SoloMatch, error)
}
