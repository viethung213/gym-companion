package grpc

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"
	socialv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/service/socialv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/social/application/query"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var _ socialv1serviceconnect.AdminSocialServiceHandler = (*GRPCHandler)(nil)

// AdminBrandStatsHandlers holds the query handlers for AdminSocialService.
type AdminBrandStatsHandlers struct {
	ListBrandEngagement    *query.AdminListBrandEngagementStatsHandler
	ListBrandSponsoredPost *query.AdminListBrandSponsoredPostStatsHandler
}

// WithAdminBrandStats enables the AdminSocialService RPCs.
func (h *GRPCHandler) WithAdminBrandStats(handlers AdminBrandStatsHandlers) *GRPCHandler {
	h.adminBrandStats = handlers
	return h
}

// AdminListBrandEngagementStats returns aggregated engagement stats per brand.
func (h *GRPCHandler) AdminListBrandEngagementStats(
	ctx context.Context,
	req *socialv1message.AdminListBrandEngagementStatsRequest,
) (*socialv1message.AdminListBrandEngagementStatsResponse, error) {
	if err := requireAdminActor(ctx); err != nil {
		return nil, err
	}
	if h.adminBrandStats.ListBrandEngagement == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, "not available")
	}

	res, err := h.adminBrandStats.ListBrandEngagement.Handle(ctx, query.AdminListBrandEngagementStatsQuery{
		Query:    req.GetQuery(),
		FromDate: protoTimestampPtr(req.GetFromDate()),
		ToDate:   protoTimestampPtr(req.GetToDate()),
		SortBy:   req.GetSortBy(),
		PageSize: int(req.GetPageSize()),
		Page:     int(req.GetPage()),
	})
	if err != nil {
		return nil, socialError(err)
	}

	items := make([]*socialv1message.BrandEngagementStatItem, len(res.Items))
	for i, it := range res.Items {
		items[i] = &socialv1message.BrandEngagementStatItem{
			BrandId:              it.BrandID,
			BrandName:            it.BrandName,
			AvatarUrl:            it.AvatarURL,
			FollowerCount:        it.FollowerCount,
			TotalSponsoredPosts:  it.TotalSponsoredPosts,
			ActiveSponsoredPosts: it.ActiveSponsoredPosts,
			TotalReactions:       it.TotalReactions,
			TotalComments:        it.TotalComments,
			AvgReactionsPerPost:  it.AvgReactionsPerPost,
			AvgCommentsPerPost:   it.AvgCommentsPerPost,
		}
	}

	return &socialv1message.AdminListBrandEngagementStatsResponse{
		TotalBrands: res.TotalBrands,
		Items:       items,
	}, nil
}

// AdminListBrandSponsoredPostStats returns per-post engagement stats for brand sponsored posts.
func (h *GRPCHandler) AdminListBrandSponsoredPostStats(
	ctx context.Context,
	req *socialv1message.AdminListBrandSponsoredPostStatsRequest,
) (*socialv1message.AdminListBrandSponsoredPostStatsResponse, error) {
	if err := requireAdminActor(ctx); err != nil {
		return nil, err
	}
	if h.adminBrandStats.ListBrandSponsoredPost == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, "not available")
	}

	res, err := h.adminBrandStats.ListBrandSponsoredPost.Handle(ctx, query.AdminListBrandSponsoredPostStatsQuery{
		BrandID:     req.GetBrandId(),
		RunningOnly: req.GetRunningOnly(),
		FromDate:    protoTimestampPtr(req.GetFromDate()),
		ToDate:      protoTimestampPtr(req.GetToDate()),
		SortBy:      req.GetSortBy(),
		PageSize:    int(req.GetPageSize()),
		Page:        int(req.GetPage()),
	})
	if err != nil {
		return nil, socialError(err)
	}

	items := make([]*socialv1message.BrandSponsoredPostStatItem, len(res.Items))
	for i := range res.Items {
		it := &res.Items[i]
		pbItem := &socialv1message.BrandSponsoredPostStatItem{
			FeedItemId:    it.FeedItemID,
			BrandId:       it.BrandID,
			BrandName:     it.BrandName,
			Title:         it.Title,
			CoverImageUrl: it.CoverImageURL,
			PromoCode:     it.PromoCode,
			Running:       it.Running,
			CreatedAt:     timestamppb.New(it.CreatedAt),
			ReactionCount: it.ReactionCount,
			CommentCount:  it.CommentCount,
		}
		if it.EndsAt != nil {
			pbItem.EndsAt = timestamppb.New(*it.EndsAt)
		}
		items[i] = pbItem
	}

	return &socialv1message.AdminListBrandSponsoredPostStatsResponse{
		Summary: &socialv1message.BrandSponsoredPostStatsSummary{
			TotalPosts:     res.Summary.TotalPosts,
			TotalReactions: res.Summary.TotalReactions,
			TotalComments:  res.Summary.TotalComments,
		},
		TotalItems: res.TotalItems,
		Items:      items,
	}, nil
}

func requireAdminActor(ctx context.Context) error {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}
	if !actor.IsAdmin() {
		return connect.NewError(connect.CodePermissionDenied, "admin access required")
	}
	return nil
}

func protoTimestampPtr(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	t := ts.AsTime().UTC()
	return &t
}
