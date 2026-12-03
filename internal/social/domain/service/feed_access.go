package service

import (
	"context"
	"fmt"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

// FeedAccess decides whether a viewer may see a feed item.
type FeedAccess struct {
	feedItems repository.FeedItemRepository
	follows   repository.FollowRepository
}

func NewFeedAccess(feedItems repository.FeedItemRepository, follows repository.FollowRepository) *FeedAccess {
	return &FeedAccess{feedItems: feedItems, follows: follows}
}

// Load reads a feed item the viewer may see; see Check for hidden posts.
func (a *FeedAccess) Load(ctx context.Context, viewerID, feedItemID string) (*aggregate.FeedItem, error) {
	item, err := a.feedItems.GetByID(ctx, feedItemID)
	if err != nil {
		return nil, fmt.Errorf("read feed item: %w", err)
	}
	if err := a.Check(ctx, viewerID, item); err != nil {
		return nil, err
	}
	return item, nil
}

// Check returns derror.ErrPostNotFound both for a missing post and for one the
// viewer may not see, so a hidden post is never revealed.
func (a *FeedAccess) Check(ctx context.Context, viewerID string, item *aggregate.FeedItem) error {
	if item == nil {
		return derror.ErrPostNotFound
	}
	follows := false
	if item.Visibility() == vo.VisibilityFollowersOnly && viewerID != "" && viewerID != item.UserID() {
		var err error
		if follows, err = a.follows.IsFollowing(ctx, viewerID, item.UserID()); err != nil {
			return fmt.Errorf("check follow: %w", err)
		}
	}
	if !item.VisibleTo(viewerID, follows) {
		return derror.ErrPostNotFound
	}
	return nil
}
