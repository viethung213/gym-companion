package port

import (
	"context"

	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
)

// InviteStore keeps open invites. An invite lives until it is claimed, cancelled or expires.
type InviteStore interface {
	// Create returns the current invite unless force is set, and reports any replaced code.
	Create(ctx context.Context, inv *entity.Invite, force bool) (*entity.Invite, string, error)
	// Get returns nil, nil when the code is unknown, used or expired.
	Get(ctx context.Context, code string) (*entity.Invite, error)
	// OpenByInviter returns the inviter's open invite, or nil, nil.
	OpenByInviter(ctx context.Context, inviterID string) (*entity.Invite, error)
	// Result returns ownership and the outcome until the retention window ends.
	Result(ctx context.Context, code string) (*entity.InviteResult, error)
	// ClaimForMatch consumes the invite and records the exact prospective match.
	ClaimForMatch(ctx context.Context, code, inviterID, acceptorID, matchID string) (*entity.Invite, error)
	// Finish transitions the exact claimed match to its terminal outcome.
	Finish(ctx context.Context, code, matchID string, outcome entity.InviteOutcome) (bool, error)
	// Cancel removes the invite only if it is still the inviter's open invite.
	Cancel(ctx context.Context, code, inviterID string) (bool, error)
	// PublishInviteEvent tells whoever watches the invite what happened.
	PublishInviteEvent(ctx context.Context, code, payload string) error
	// SubscribeInvite listens to an invite's events until the returned func is called.
	SubscribeInvite(ctx context.Context, code string) (<-chan string, func(), error)
}
