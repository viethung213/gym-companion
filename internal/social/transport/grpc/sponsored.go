package grpc

import (
	"context"

	"connectrpc.com/connect/v2"
	socialv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/message"
)

func (h *GRPCHandler) CreateSponsoredPost(
	context.Context, *socialv1message.SponsoredPostInput,
) (*socialv1message.CreateSponsoredPostResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "not yet available")
}

func (h *GRPCHandler) UpdateSponsoredPost(
	context.Context, *socialv1message.UpdateSponsoredPostRequest,
) (*socialv1message.UpdateSponsoredPostResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "not yet available")
}

func (h *GRPCHandler) EndSponsoredPost(
	context.Context, *socialv1message.EndSponsoredPostRequest,
) (*socialv1message.EndSponsoredPostResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "not yet available")
}

func (h *GRPCHandler) ListMySponsoredPosts(
	context.Context, *socialv1message.ListMySponsoredPostsRequest,
) (*socialv1message.ListMySponsoredPostsResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "not yet available")
}

func (h *GRPCHandler) CreateSponsoredImageUpload(
	context.Context, *socialv1message.CreateSponsoredImageUploadRequest,
) (*socialv1message.CreateSponsoredImageUploadResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "not yet available")
}
