package port

import (
	"context"
	"time"
)

// BrandEngagementStatsFilter configures filtering, sorting, and pagination
// for brand-level sponsored post engagement statistics.
type BrandEngagementStatsFilter struct {
	Query    string
	FromDate *time.Time
	ToDate   *time.Time
	SortBy   string
	PageSize int
	Page     int
	Now      time.Time
}

// BrandEngagementStatRecord represents aggregated engagement metrics for a single brand.
type BrandEngagementStatRecord struct {
	BrandID              string
	BrandName            string
	AvatarURL            string
	FollowerCount        int32
	TotalSponsoredPosts  int64
	ActiveSponsoredPosts int64
	TotalReactions       int64
	TotalComments        int64
}

// BrandSponsoredPostStatsFilter configures filtering, sorting, and pagination
// for per-post sponsored engagement statistics.
type BrandSponsoredPostStatsFilter struct {
	BrandID     string
	RunningOnly bool
	FromDate    *time.Time
	ToDate      *time.Time
	SortBy      string
	PageSize    int
	Page        int
	Now         time.Time
}

// BrandSponsoredPostStatsSummary holds aggregated totals across all matched sponsored posts.
type BrandSponsoredPostStatsSummary struct {
	TotalPosts     int64
	TotalReactions int64
	TotalComments  int64
}

// BrandSponsoredPostStatRecord represents engagement metrics for a single sponsored post.
type BrandSponsoredPostStatRecord struct {
	FeedItemID    string
	BrandID       string
	BrandName     string
	Title         string
	CoverImageURL string
	PromoCode     string
	Running       bool
	EndsAt        *time.Time
	CreatedAt     time.Time
	ReactionCount int64
	CommentCount  int64
}

// AdminBrandStatsRepository provides read-only aggregation queries for admin
// brand sponsored post analytics within the social schema.
type AdminBrandStatsRepository interface {
	ListBrandEngagementStats(
		ctx context.Context,
		filter *BrandEngagementStatsFilter,
	) ([]BrandEngagementStatRecord, int64, error)
	ListBrandSponsoredPostStats(
		ctx context.Context,
		filter *BrandSponsoredPostStatsFilter,
	) ([]BrandSponsoredPostStatRecord, BrandSponsoredPostStatsSummary, int64, error)
}
