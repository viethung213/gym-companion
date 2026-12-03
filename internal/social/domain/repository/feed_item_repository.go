package repository

import (
	"context"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type SearchPostsFilter struct {
	ViewerID string
	AuthorID string
	Query    string
	ItemType string
	Limit    int
	Cursor   string
}

type FeedItemRepository interface {
	Create(ctx context.Context, item *aggregate.FeedItem) error
	GetByID(ctx context.Context, id string) (*aggregate.FeedItem, error)
	GetByIDs(ctx context.Context, ids []string) ([]*aggregate.FeedItem, error)
	Delete(ctx context.Context, id, userID string) error
	GetByUserID(ctx context.Context, userID string, visibilities []vo.Visibility, limit int, cursor string) ([]*aggregate.FeedItem, string, error)
	GetByAuthorIDs(ctx context.Context, viewerID string, authorIDs []string, limit int, cursor string) ([]*aggregate.FeedItem, string, error)
	GetTrendingCandidateIDs(ctx context.Context, limit, hours int) ([]string, error)
	GetPublicFeedItems(ctx context.Context, limit int, cursor string) ([]*aggregate.FeedItem, string, error)
	CountByUserID(ctx context.Context, userID string) (int32, error)
	UpdateReactionCount(ctx context.Context, id string, delta int) error
	UpdateCommentCount(ctx context.Context, id string, delta int) error
	SearchPosts(ctx context.Context, filter SearchPostsFilter) ([]*aggregate.FeedItem, string, int32, error)
}
