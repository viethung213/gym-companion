package grpc

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect/v2"
	socialv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/social/application/command"
	"github.com/viethung213/gym-companion/internal/social/application/query"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// SponsoredHandlers are the use cases behind partners' sponsored posts.
type SponsoredHandlers struct {
	Create *command.CreateSponsoredPostHandler
	Update *command.UpdateSponsoredPostHandler
	End    *command.EndSponsoredPostHandler
	List   *query.ListMySponsoredPostsHandler
	Upload *command.CreateSponsoredImageUploadHandler
}

// WithSponsoredPosts enables the sponsored post RPCs.
func (h *GRPCHandler) WithSponsoredPosts(s SponsoredHandlers) *GRPCHandler {
	h.sponsored = s
	return h
}

func sponsoredError(err error) error {
	switch {
	case errors.Is(err, derror.ErrInvalidSponsoredContent):
		return connect.NewError(connect.CodeInvalidArgument, err.Error())
	case errors.Is(err, derror.ErrUnauthorized):
		return connect.NewError(connect.CodePermissionDenied, "only the brand partner who posted it can do this")
	case errors.Is(err, derror.ErrPostNotFound):
		return connect.NewError(connect.CodeNotFound, "sponsored post not found")
	default:
		return connect.NewError(connect.CodeInternal, "sponsored post failed").WithCause(err)
	}
}

func sponsoredInput(in *socialv1message.SponsoredPostInput) *command.SponsoredPostInput {
	out := &command.SponsoredPostInput{
		Title: in.GetTitle(), CoverImageURL: in.GetCoverImageUrl(), CTALabel: in.GetCtaLabel(),
		CTAURL: in.GetCtaUrl(), Description: in.GetDescription(), PromoCode: in.GetPromoCode(),
	}
	if in.GetEndsAt() != nil {
		at := in.GetEndsAt().AsTime()
		out.EndsAt = &at
	}
	return out
}

func sponsoredItem(res *command.CreatePostResult) *socialv1message.FeedItem {
	item := res.Item
	return mapFeedItemDTOToProto(&query.FeedItemDTO{
		ID: item.ID(), UserID: item.UserID(), AuthorName: res.UserName, AuthorAvatarURL: res.UserAvatarURL,
		ItemType: item.ItemType().String(), Caption: item.Caption(), Visibility: item.Visibility().String(),
		ReactionCount: item.ReactionCount(), CommentCount: item.CommentCount(),
		CreatedAt: item.CreatedAt(), UpdatedAt: item.UpdatedAt(),
		Sponsored: query.SponsoredOf(item, time.Now()),
	})
}

func sponsoredProto(s *query.SponsoredDTO) *socialv1message.SponsoredContent {
	c := s.Content
	pb := &socialv1message.SponsoredContent{
		Title: c.Title(), CoverImageUrl: c.CoverImageURL(), CtaLabel: c.CTALabel(), CtaUrl: c.CTAURL(),
		Description: c.Description(), PromoCode: c.PromoCode(), Running: s.Running,
	}
	if at := c.EndsAt(); at != nil {
		pb.EndsAt = timestamppb.New(*at)
	}
	return pb
}

func (h *GRPCHandler) CreateSponsoredPost(
	ctx context.Context, req *socialv1message.CreateSponsoredPostRequest,
) (*socialv1message.CreateSponsoredPostResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}
	res, err := h.sponsored.Create.Handle(ctx, actor.UserID, sponsoredInput(req.GetInput()))
	if err != nil {
		return nil, sponsoredError(err)
	}
	return &socialv1message.CreateSponsoredPostResponse{Item: sponsoredItem(res)}, nil
}

func (h *GRPCHandler) UpdateSponsoredPost(
	ctx context.Context, req *socialv1message.UpdateSponsoredPostRequest,
) (*socialv1message.UpdateSponsoredPostResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}
	res, err := h.sponsored.Update.Handle(ctx, actor.UserID, req.GetFeedItemId(), sponsoredInput(req.GetInput()))
	if err != nil {
		return nil, sponsoredError(err)
	}
	return &socialv1message.UpdateSponsoredPostResponse{Item: sponsoredItem(res)}, nil
}

func (h *GRPCHandler) EndSponsoredPost(
	ctx context.Context, req *socialv1message.EndSponsoredPostRequest,
) (*socialv1message.EndSponsoredPostResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}
	res, err := h.sponsored.End.Handle(ctx, actor.UserID, req.GetFeedItemId())
	if err != nil {
		return nil, sponsoredError(err)
	}
	return &socialv1message.EndSponsoredPostResponse{Item: sponsoredItem(res)}, nil
}

func (h *GRPCHandler) ListMySponsoredPosts(
	ctx context.Context, _ *socialv1message.ListMySponsoredPostsRequest,
) (*socialv1message.ListMySponsoredPostsResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}
	items, err := h.sponsored.List.Handle(ctx, actor.UserID)
	if err != nil {
		return nil, sponsoredError(err)
	}
	out := make([]*socialv1message.FeedItem, 0, len(items))
	for _, it := range items {
		out = append(out, mapFeedItemDTOToProto(it))
	}
	return &socialv1message.ListMySponsoredPostsResponse{Items: out}, nil
}

func (h *GRPCHandler) CreateSponsoredImageUpload(
	ctx context.Context, req *socialv1message.CreateSponsoredImageUploadRequest,
) (*socialv1message.CreateSponsoredImageUploadResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}
	upload, public, err := h.sponsored.Upload.Handle(ctx, actor.UserID, req.GetFileName(), req.GetContentType())
	if err != nil {
		return nil, sponsoredError(err)
	}
	return &socialv1message.CreateSponsoredImageUploadResponse{UploadUrl: upload, PublicUrl: public}, nil
}
