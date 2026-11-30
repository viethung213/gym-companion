package repository

import (
	"context"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
)

// SponsoredPostRepository stores brand partners' ads (feed items of type SPONSORED).
type SponsoredPostRepository interface {
	Create(ctx context.Context, item *aggregate.FeedItem) error
	GetByID(ctx context.Context, id string) (*aggregate.FeedItem, error)
	// Update saves an ad's edited content and end date.
	Update(ctx context.Context, item *aggregate.FeedItem) error
	// ListSponsoredByUser returns a partner's ads, newest first, ended ones included.
	ListSponsoredByUser(ctx context.Context, userID string) ([]*aggregate.FeedItem, error)
	// ListRunningSponsored returns ads still running at now whose author is still a brand, newest first.
	ListRunningSponsored(ctx context.Context, now time.Time, limit int) ([]*aggregate.FeedItem, error)
}
