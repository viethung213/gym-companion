package query_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/application/query"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

type mockAdminBrandStatsRepo struct {
	lastBrandFilter port.BrandEngagementStatsFilter
	brandRecords    []port.BrandEngagementStatRecord
	brandTotal      int64
	brandErr        error

	lastPostFilter port.BrandSponsoredPostStatsFilter
	postRecords    []port.BrandSponsoredPostStatRecord
	postSummary    port.BrandSponsoredPostStatsSummary
	postTotal      int64
	postErr        error
}

func (m *mockAdminBrandStatsRepo) ListBrandEngagementStats(
	_ context.Context,
	filter *port.BrandEngagementStatsFilter,
) ([]port.BrandEngagementStatRecord, int64, error) {
	m.lastBrandFilter = *filter
	if m.brandErr != nil {
		return nil, 0, m.brandErr
	}
	return m.brandRecords, m.brandTotal, nil
}

func (m *mockAdminBrandStatsRepo) ListBrandSponsoredPostStats(
	_ context.Context,
	filter *port.BrandSponsoredPostStatsFilter,
) ([]port.BrandSponsoredPostStatRecord, port.BrandSponsoredPostStatsSummary, int64, error) {
	m.lastPostFilter = *filter
	if m.postErr != nil {
		return nil, port.BrandSponsoredPostStatsSummary{}, 0, m.postErr
	}
	return m.postRecords, m.postSummary, m.postTotal, nil
}

func TestAdminListBrandEngagementStats_ValidationAndAverages(t *testing.T) {
	fixedNow := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	from := fixedNow.Add(-24 * time.Hour)
	to := fixedNow

	repo := &mockAdminBrandStatsRepo{
		brandTotal: 2,
		brandRecords: []port.BrandEngagementStatRecord{
			{
				BrandID:              "brand-1",
				BrandName:            "FitWear",
				AvatarURL:            "https://cdn/1.png",
				FollowerCount:        120,
				TotalSponsoredPosts:  4,
				ActiveSponsoredPosts: 2,
				TotalReactions:       10,
				TotalComments:        6,
			},
			{
				BrandID:              "brand-2",
				BrandName:            "ZeroPostsBrand",
				FollowerCount:        50,
				TotalSponsoredPosts:  0,
				ActiveSponsoredPosts: 0,
				TotalReactions:       0,
				TotalComments:        0,
			},
		},
	}

	handler := query.NewAdminListBrandEngagementStatsHandler(repo, func() time.Time { return fixedNow })

	res, err := handler.Handle(context.Background(), query.AdminListBrandEngagementStatsQuery{
		Query:    "  Fit  ",
		FromDate: &from,
		ToDate:   &to,
		PageSize: 500, // should clamp to 100
		Page:     0,   // should default to 1
	})
	if err != nil {
		t.Fatalf("Handle() unexpected error: %v", err)
	}
	if repo.lastBrandFilter.SortBy != query.BrandSortByTotalReactions {
		t.Errorf("got sortBy %q, want %q", repo.lastBrandFilter.SortBy, query.BrandSortByTotalReactions)
	}
	if repo.lastBrandFilter.Page != 1 || repo.lastBrandFilter.PageSize != 100 {
		t.Errorf("got page=%d pageSize=%d, want page=1 pageSize=100", repo.lastBrandFilter.Page, repo.lastBrandFilter.PageSize)
	}
	if repo.lastBrandFilter.Query != "Fit" {
		t.Errorf("got trimmed query %q, want %q", repo.lastBrandFilter.Query, "Fit")
	}
	if res.TotalBrands != 2 || len(res.Items) != 2 {
		t.Fatalf("got total=%d len=%d, want 2/2", res.TotalBrands, len(res.Items))
	}

	first := res.Items[0]
	if first.AvgReactionsPerPost != 2.5 || first.AvgCommentsPerPost != 1.5 {
		t.Errorf("got avgs (%.2f, %.2f), want (2.50, 1.50)", first.AvgReactionsPerPost, first.AvgCommentsPerPost)
	}

	second := res.Items[1]
	if second.AvgReactionsPerPost != 0 || second.AvgCommentsPerPost != 0 ||
		math.IsNaN(second.AvgReactionsPerPost) || math.IsInf(second.AvgReactionsPerPost, 0) {
		t.Errorf("zero-post brand avgs = (%v, %v), want (0, 0)", second.AvgReactionsPerPost, second.AvgCommentsPerPost)
	}
}

func TestAdminListBrandEngagementStats_SortAndErrors(t *testing.T) {
	t1 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(-time.Hour)

	tests := []struct {
		name    string
		give    query.AdminListBrandEngagementStatsQuery
		repoErr error
		wantErr error
		wantBy  string
		wantSz  int
	}{
		{
			name:   "default sort and page size",
			give:   query.AdminListBrandEngagementStatsQuery{},
			wantBy: query.BrandSortByTotalReactions,
			wantSz: 20,
		},
		{
			name:   "sort by total_comments",
			give:   query.AdminListBrandEngagementStatsQuery{SortBy: "total_comments", PageSize: 10, Page: 2},
			wantBy: "total_comments",
			wantSz: 10,
		},
		{
			name:   "sort by total_sponsored_posts",
			give:   query.AdminListBrandEngagementStatsQuery{SortBy: "total_sponsored_posts"},
			wantBy: "total_sponsored_posts",
			wantSz: 20,
		},
		{
			name:   "sort by followers",
			give:   query.AdminListBrandEngagementStatsQuery{SortBy: "followers"},
			wantBy: "followers",
			wantSz: 20,
		},
		{
			name:    "invalid sort_by",
			give:    query.AdminListBrandEngagementStatsQuery{SortBy: "invalid_col"},
			wantErr: derror.ErrInvalidSortBy,
		},
		{
			name:    "invalid date range",
			give:    query.AdminListBrandEngagementStatsQuery{FromDate: &t1, ToDate: &t2},
			wantErr: derror.ErrInvalidDateRange,
		},
		{
			name:    "repo error propagated",
			give:    query.AdminListBrandEngagementStatsQuery{},
			repoErr: errors.New("db down"),
			wantErr: errors.New("db down"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mockAdminBrandStatsRepo{brandErr: tt.repoErr}
			h := query.NewAdminListBrandEngagementStatsHandler(repo, nil)

			_, err := h.Handle(context.Background(), tt.give)
			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("got nil error, want %v", tt.wantErr)
				}
				if tt.repoErr == nil && !errors.Is(err, tt.wantErr) {
					t.Errorf("got error %v, want errors.Is(_, %v)", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if repo.lastBrandFilter.SortBy != tt.wantBy {
				t.Errorf("got sortBy %q, want %q", repo.lastBrandFilter.SortBy, tt.wantBy)
			}
			if repo.lastBrandFilter.PageSize != tt.wantSz {
				t.Errorf("got pageSize %d, want %d", repo.lastBrandFilter.PageSize, tt.wantSz)
			}
		})
	}
}

func TestAdminListBrandSponsoredPostStats_Validation(t *testing.T) {
	t1 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(-time.Hour)

	tests := []struct {
		name    string
		give    query.AdminListBrandSponsoredPostStatsQuery
		wantErr error
		wantBy  string
	}{
		{
			name:   "default sort created_at",
			give:   query.AdminListBrandSponsoredPostStatsQuery{BrandID: "  11111111-1111-1111-1111-111111111111  ", RunningOnly: true},
			wantBy: query.SponsoredPostSortByCreatedAt,
		},
		{
			name:    "invalid brand_id uuid",
			give:    query.AdminListBrandSponsoredPostStatsQuery{BrandID: "not-a-uuid"},
			wantErr: derror.ErrInvalidUserID,
		},
		{
			name:   "sort by reaction_count",
			give:   query.AdminListBrandSponsoredPostStatsQuery{SortBy: "reaction_count"},
			wantBy: "reaction_count",
		},
		{
			name:   "sort by comment_count",
			give:   query.AdminListBrandSponsoredPostStatsQuery{SortBy: "comment_count"},
			wantBy: "comment_count",
		},
		{
			name:    "invalid sort_by",
			give:    query.AdminListBrandSponsoredPostStatsQuery{SortBy: "followers"},
			wantErr: derror.ErrInvalidSortBy,
		},
		{
			name:    "invalid date range",
			give:    query.AdminListBrandSponsoredPostStatsQuery{FromDate: &t1, ToDate: &t2},
			wantErr: derror.ErrInvalidDateRange,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mockAdminBrandStatsRepo{
				postTotal: 1,
				postSummary: port.BrandSponsoredPostStatsSummary{
					TotalPosts:     1,
					TotalReactions: 3,
					TotalComments:  4,
				},
				postRecords: []port.BrandSponsoredPostStatRecord{
					{
						FeedItemID:    "post-1",
						BrandID:       "brand-1",
						BrandName:     "FitWear",
						Title:         "Summer Promo",
						Running:       true,
						ReactionCount: 3,
						CommentCount:  4,
					},
				},
			}
			h := query.NewAdminListBrandSponsoredPostStatsHandler(repo, func() time.Time { return t1 })

			res, err := h.Handle(context.Background(), tt.give)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("got error %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if repo.lastPostFilter.SortBy != tt.wantBy {
				t.Errorf("got sortBy %q, want %q", repo.lastPostFilter.SortBy, tt.wantBy)
			}
			if res.TotalItems != 1 || res.Summary.TotalPosts != 1 || len(res.Items) != 1 {
				t.Errorf("got result %+v, want 1 item and summary total_posts=1", res)
			}
		})
	}
}
