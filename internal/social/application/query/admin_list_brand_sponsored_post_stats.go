package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

const (
	SponsoredPostSortByCreatedAt     = "created_at"
	SponsoredPostSortByReactionCount = "reaction_count"
	SponsoredPostSortByCommentCount  = "comment_count"
)

// AdminListBrandSponsoredPostStatsQuery holds query parameters for per-post sponsored stats.
type AdminListBrandSponsoredPostStatsQuery struct {
	BrandID     string
	RunningOnly bool
	FromDate    *time.Time
	ToDate      *time.Time
	SortBy      string
	PageSize    int
	Page        int
}

// BrandSponsoredPostStatsSummaryDTO holds aggregated totals for the matched sponsored posts.
type BrandSponsoredPostStatsSummaryDTO struct {
	TotalPosts     int64
	TotalReactions int64
	TotalComments  int64
}

// BrandSponsoredPostStatDTO holds detailed engagement stats for a single sponsored post.
type BrandSponsoredPostStatDTO struct {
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

// AdminListBrandSponsoredPostStatsResult is the paginated response for sponsored post stats.
type AdminListBrandSponsoredPostStatsResult struct {
	Summary    BrandSponsoredPostStatsSummaryDTO
	TotalItems int64
	Items      []BrandSponsoredPostStatDTO
}

// AdminListBrandSponsoredPostStatsHandler handles admin sponsored post statistics queries.
type AdminListBrandSponsoredPostStatsHandler struct {
	repo port.AdminBrandStatsRepository
	now  func() time.Time
}

// NewAdminListBrandSponsoredPostStatsHandler constructs a new handler.
func NewAdminListBrandSponsoredPostStatsHandler(
	repo port.AdminBrandStatsRepository,
	now func() time.Time,
) *AdminListBrandSponsoredPostStatsHandler {
	if now == nil {
		now = time.Now
	}
	return &AdminListBrandSponsoredPostStatsHandler{
		repo: repo,
		now:  now,
	}
}

// Handle validates the query and returns paginated sponsored post statistics with summary.
func (h *AdminListBrandSponsoredPostStatsHandler) Handle(
	ctx context.Context,
	q AdminListBrandSponsoredPostStatsQuery,
) (*AdminListBrandSponsoredPostStatsResult, error) {
	brandID := strings.TrimSpace(q.BrandID)
	if brandID != "" {
		if err := uuid.Validate(brandID); err != nil {
			return nil, derror.ErrInvalidUserID
		}
	}

	sortBy, err := validateSponsoredPostSortBy(q.SortBy)
	if err != nil {
		return nil, err
	}
	if dateErr := validateDateRange(q.FromDate, q.ToDate); dateErr != nil {
		return nil, dateErr
	}

	page, pageSize := normalizeAdminPagination(q.Page, q.PageSize)

	records, summary, totalItems, err := h.repo.ListBrandSponsoredPostStats(
		ctx,
		&port.BrandSponsoredPostStatsFilter{
			BrandID:     brandID,
			RunningOnly: q.RunningOnly,
			FromDate:    q.FromDate,
			ToDate:      q.ToDate,
			SortBy:      sortBy,
			PageSize:    pageSize,
			Page:        page,
			Now:         h.now().UTC(),
		},
	)
	if err != nil {
		return nil, fmt.Errorf("list brand sponsored post stats: %w", err)
	}

	var items []BrandSponsoredPostStatDTO
	if len(records) > 0 {
		items = make([]BrandSponsoredPostStatDTO, len(records))
		for i := range records {
			rec := &records[i]
			items[i] = BrandSponsoredPostStatDTO{
				FeedItemID:    rec.FeedItemID,
				BrandID:       rec.BrandID,
				BrandName:     rec.BrandName,
				Title:         rec.Title,
				CoverImageURL: rec.CoverImageURL,
				PromoCode:     rec.PromoCode,
				Running:       rec.Running,
				EndsAt:        rec.EndsAt,
				CreatedAt:     rec.CreatedAt,
				ReactionCount: rec.ReactionCount,
				CommentCount:  rec.CommentCount,
			}
		}
	}

	return &AdminListBrandSponsoredPostStatsResult{
		Summary: BrandSponsoredPostStatsSummaryDTO{
			TotalPosts:     summary.TotalPosts,
			TotalReactions: summary.TotalReactions,
			TotalComments:  summary.TotalComments,
		},
		TotalItems: totalItems,
		Items:      items,
	}, nil
}

func validateSponsoredPostSortBy(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return SponsoredPostSortByCreatedAt, nil
	}
	switch s {
	case SponsoredPostSortByCreatedAt,
		SponsoredPostSortByReactionCount,
		SponsoredPostSortByCommentCount:
		return s, nil
	default:
		return "", fmt.Errorf("%w: %s", derror.ErrInvalidSortBy, s)
	}
}
