package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

const (
	defaultAdminStatsPageSize = 20
	maxAdminStatsPageSize     = 100

	BrandSortByTotalReactions      = "total_reactions"
	BrandSortByTotalComments       = "total_comments"
	BrandSortByTotalSponsoredPosts = "total_sponsored_posts"
	BrandSortByFollowers           = "followers"
)

// AdminListBrandEngagementStatsQuery holds query parameters for brand engagement stats.
type AdminListBrandEngagementStatsQuery struct {
	Query    string
	FromDate *time.Time
	ToDate   *time.Time
	SortBy   string
	PageSize int
	Page     int
}

// BrandEngagementStatDTO holds aggregated engagement stats for one brand.
type BrandEngagementStatDTO struct {
	BrandID              string
	BrandName            string
	AvatarURL            string
	FollowerCount        int32
	TotalSponsoredPosts  int64
	ActiveSponsoredPosts int64
	TotalReactions       int64
	TotalComments        int64
	AvgReactionsPerPost  float64
	AvgCommentsPerPost   float64
}

// AdminListBrandEngagementStatsResult is the paginated response for brand engagement stats.
type AdminListBrandEngagementStatsResult struct {
	TotalBrands int64
	Items       []BrandEngagementStatDTO
}

// AdminListBrandEngagementStatsHandler handles admin brand engagement statistics queries.
type AdminListBrandEngagementStatsHandler struct {
	repo port.AdminBrandStatsRepository
	now  func() time.Time
}

// NewAdminListBrandEngagementStatsHandler constructs a new handler.
func NewAdminListBrandEngagementStatsHandler(
	repo port.AdminBrandStatsRepository,
	now func() time.Time,
) *AdminListBrandEngagementStatsHandler {
	if now == nil {
		now = time.Now
	}
	return &AdminListBrandEngagementStatsHandler{
		repo: repo,
		now:  now,
	}
}

// Handle validates the query and returns paginated brand engagement statistics.
func (h *AdminListBrandEngagementStatsHandler) Handle(
	ctx context.Context,
	q AdminListBrandEngagementStatsQuery,
) (*AdminListBrandEngagementStatsResult, error) {
	sortBy, err := validateBrandStatsSortBy(q.SortBy)
	if err != nil {
		return nil, err
	}
	if dateErr := validateDateRange(q.FromDate, q.ToDate); dateErr != nil {
		return nil, dateErr
	}

	page, pageSize := normalizeAdminPagination(q.Page, q.PageSize)

	records, totalBrands, err := h.repo.ListBrandEngagementStats(ctx, &port.BrandEngagementStatsFilter{
		Query:    strings.TrimSpace(q.Query),
		FromDate: q.FromDate,
		ToDate:   q.ToDate,
		SortBy:   sortBy,
		PageSize: pageSize,
		Page:     page,
		Now:      h.now().UTC(),
	})
	if err != nil {
		return nil, fmt.Errorf("list brand engagement stats: %w", err)
	}

	var items []BrandEngagementStatDTO
	if len(records) > 0 {
		items = make([]BrandEngagementStatDTO, len(records))
		for i, rec := range records {
			var avgReactions, avgComments float64
			if rec.TotalSponsoredPosts > 0 {
				avgReactions = float64(rec.TotalReactions) / float64(rec.TotalSponsoredPosts)
				avgComments = float64(rec.TotalComments) / float64(rec.TotalSponsoredPosts)
			}
			items[i] = BrandEngagementStatDTO{
				BrandID:              rec.BrandID,
				BrandName:            rec.BrandName,
				AvatarURL:            rec.AvatarURL,
				FollowerCount:        rec.FollowerCount,
				TotalSponsoredPosts:  rec.TotalSponsoredPosts,
				ActiveSponsoredPosts: rec.ActiveSponsoredPosts,
				TotalReactions:       rec.TotalReactions,
				TotalComments:        rec.TotalComments,
				AvgReactionsPerPost:  avgReactions,
				AvgCommentsPerPost:   avgComments,
			}
		}
	}

	return &AdminListBrandEngagementStatsResult{
		TotalBrands: totalBrands,
		Items:       items,
	}, nil
}

func validateBrandStatsSortBy(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return BrandSortByTotalReactions, nil
	}
	switch s {
	case BrandSortByTotalReactions,
		BrandSortByTotalComments,
		BrandSortByTotalSponsoredPosts,
		BrandSortByFollowers:
		return s, nil
	default:
		return "", fmt.Errorf("%w: %s", derror.ErrInvalidSortBy, s)
	}
}

func validateDateRange(fromDate, toDate *time.Time) error {
	if fromDate != nil && toDate != nil && fromDate.After(*toDate) {
		return derror.ErrInvalidDateRange
	}
	return nil
}

func normalizeAdminPagination(page, pageSize int) (normPage, normPageSize int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultAdminStatsPageSize
	} else if pageSize > maxAdminStatsPageSize {
		pageSize = maxAdminStatsPageSize
	}
	return page, pageSize
}
