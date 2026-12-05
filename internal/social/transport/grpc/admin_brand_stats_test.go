package grpc_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	socialv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/application/query"
	socialGRPC "github.com/viethung213/gym-companion/internal/social/transport/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type stubAdminBrandStatsRepo struct{}

func (stubAdminBrandStatsRepo) ListBrandEngagementStats(
	_ context.Context,
	_ *port.BrandEngagementStatsFilter,
) ([]port.BrandEngagementStatRecord, int64, error) {
	return []port.BrandEngagementStatRecord{
		{
			BrandID:              "brand-1",
			BrandName:            "Gym Brand",
			AvatarURL:            "https://cdn/brand.png",
			FollowerCount:        200,
			TotalSponsoredPosts:  2,
			ActiveSponsoredPosts: 1,
			TotalReactions:       5,
			TotalComments:        4,
		},
	}, 1, nil
}

func (stubAdminBrandStatsRepo) ListBrandSponsoredPostStats(
	_ context.Context,
	_ *port.BrandSponsoredPostStatsFilter,
) ([]port.BrandSponsoredPostStatRecord, port.BrandSponsoredPostStatsSummary, int64, error) {
	endsAt := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	createdAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return []port.BrandSponsoredPostStatRecord{
			{
				FeedItemID:    "post-1",
				BrandID:       "brand-1",
				BrandName:     "Gym Brand",
				Title:         "Winter Sale",
				CoverImageURL: "https://cdn/sale.png",
				PromoCode:     "FIT30",
				Running:       true,
				EndsAt:        &endsAt,
				CreatedAt:     createdAt,
				ReactionCount: 5,
				CommentCount:  4,
			},
		}, port.BrandSponsoredPostStatsSummary{
			TotalPosts:     1,
			TotalReactions: 5,
			TotalComments:  4,
		}, 1, nil
}

func newAdminBrandStatsTestHandler() *socialGRPC.GRPCHandler {
	now := func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) }
	repo := stubAdminBrandStatsRepo{}
	return (&socialGRPC.GRPCHandler{}).WithAdminBrandStats(socialGRPC.AdminBrandStatsHandlers{
		ListBrandEngagement:    query.NewAdminListBrandEngagementStatsHandler(repo, now),
		ListBrandSponsoredPost: query.NewAdminListBrandSponsoredPostStatsHandler(repo, now),
	})
}

func TestAdminBrandStatsRPC_RBAC(t *testing.T) {
	h := newAdminBrandStatsTestHandler()

	tests := []struct {
		name     string
		ctx      context.Context
		wantCode connect.Code
	}{
		{
			name:     "unauthenticated rejected",
			ctx:      context.Background(),
			wantCode: connect.CodeUnauthenticated,
		},
		{
			name:     "user role rejected",
			ctx:      middleware.WithActor(context.Background(), "user-1", "USER"),
			wantCode: connect.CodePermissionDenied,
		},
		{
			name:     "brand role rejected",
			ctx:      middleware.WithActor(context.Background(), "brand-1", "BRAND"),
			wantCode: connect.CodePermissionDenied,
		},
		{
			name:     "admin role allowed",
			ctx:      middleware.WithActor(context.Background(), "admin-1", "Admin"),
			wantCode: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			brandRes, brandErr := h.AdminListBrandEngagementStats(
				tt.ctx,
				&socialv1message.AdminListBrandEngagementStatsRequest{},
			)
			postRes, postErr := h.AdminListBrandSponsoredPostStats(
				tt.ctx,
				&socialv1message.AdminListBrandSponsoredPostStatsRequest{},
			)

			if tt.wantCode != 0 {
				if got := connectCode(brandErr); got != tt.wantCode {
					t.Errorf("AdminListBrandEngagementStats code = %v, want %v", got, tt.wantCode)
				}
				if got := connectCode(postErr); got != tt.wantCode {
					t.Errorf("AdminListBrandSponsoredPostStats code = %v, want %v", got, tt.wantCode)
				}
				return
			}

			if brandErr != nil {
				t.Fatalf("AdminListBrandEngagementStats unexpected error: %v", brandErr)
			}
			if brandRes.GetTotalBrands() != 1 || len(brandRes.GetItems()) != 1 {
				t.Fatalf("brandRes = %v", brandRes)
			}
			item := brandRes.GetItems()[0]
			if item.GetBrandId() != "brand-1" || item.GetAvgReactionsPerPost() != 2.5 || item.GetAvgCommentsPerPost() != 2.0 {
				t.Errorf("brand item = %v", item)
			}

			if postErr != nil {
				t.Fatalf("AdminListBrandSponsoredPostStats unexpected error: %v", postErr)
			}
			if postRes.GetTotalItems() != 1 || postRes.GetSummary().GetTotalPosts() != 1 || len(postRes.GetItems()) != 1 {
				t.Fatalf("postRes = %v", postRes)
			}
			postItem := postRes.GetItems()[0]
			if postItem.GetFeedItemId() != "post-1" || postItem.GetTitle() != "Winter Sale" || !postItem.GetRunning() || postItem.GetEndsAt() == nil {
				t.Errorf("post item = %v", postItem)
			}
		})
	}
}

func TestAdminBrandStatsRPC_InvalidArguments(t *testing.T) {
	h := newAdminBrandStatsTestHandler()
	adminCtx := middleware.WithActor(context.Background(), "admin-1", "ADMIN")

	_, err := h.AdminListBrandEngagementStats(adminCtx, &socialv1message.AdminListBrandEngagementStatsRequest{
		SortBy: "bad_sort",
	})
	if got := connectCode(err); got != connect.CodeInvalidArgument {
		t.Errorf("invalid brand sort code = %v, want InvalidArgument", got)
	}

	later := timestamppb.New(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC))
	earlier := timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	_, err = h.AdminListBrandSponsoredPostStats(adminCtx, &socialv1message.AdminListBrandSponsoredPostStatsRequest{
		FromDate: later,
		ToDate:   earlier,
	})
	if got := connectCode(err); got != connect.CodeInvalidArgument {
		t.Errorf("invalid date range code = %v, want InvalidArgument", got)
	}

	_, err = h.AdminListBrandSponsoredPostStats(adminCtx, &socialv1message.AdminListBrandSponsoredPostStatsRequest{
		BrandId: "not-a-uuid",
	})
	if got := connectCode(err); got != connect.CodeInvalidArgument {
		t.Errorf("invalid brand_id code = %v, want InvalidArgument", got)
	}

	emptyHandler := &socialGRPC.GRPCHandler{}
	_, err = emptyHandler.AdminListBrandEngagementStats(adminCtx, &socialv1message.AdminListBrandEngagementStatsRequest{})
	if got := connectCode(err); got != connect.CodeUnimplemented {
		t.Errorf("unconfigured handler code = %v, want Unimplemented", got)
	}
}
