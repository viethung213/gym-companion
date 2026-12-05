package grpc

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"
	socialv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/service/socialv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/social/application/command"
	"github.com/viethung213/gym-companion/internal/social/application/query"
	"google.golang.org/protobuf/types/known/timestamppb"
)

//nolint:revive // GRPCHandler name is consistent across bounded contexts
type GRPCHandler struct {
	followUserHandler         *command.FollowUserHandler
	unfollowUserHandler       *command.UnfollowUserHandler
	createPostHandler         *command.CreatePostHandler
	deleteFeedItemHandler     *command.DeleteFeedItemHandler
	reactTargetHandler        *command.ReactTargetHandler
	addCommentHandler         *command.AddCommentHandler
	deleteCommentHandler      *command.DeleteCommentHandler
	getActivityFeedHandler    *query.GetActivityFeedHandler
	getUserProfileFeedHandler *query.GetUserProfileFeedHandler
	getSocialSummaryHandler   *query.GetSocialSummaryHandler
	getFollowersHandler       *query.GetFollowersHandler
	getFollowingHandler       *query.GetFollowingHandler
	listCommentsHandler       *query.ListCommentsHandler
	listReactionsHandler      *query.ListReactionsHandler
	searchUsersHandler        *query.SearchUsersHandler
	searchPostsHandler        *query.SearchPostsHandler
	sponsored                 SponsoredHandlers
	adminBrandStats           AdminBrandStatsHandlers
	getFeedItemHandler        *query.GetFeedItemHandler
	imageUploadHandler        *command.CreateImageUploadHandler
}

// optionalViewerID returns the signed-in user's id, or "" for a guest.
func optionalViewerID(ctx context.Context) string {
	if actor, err := middleware.RequireAuthenticated(ctx); err == nil {
		return actor.UserID
	}
	return ""
}

// WithImageUpload enables signed image uploads for posts and ad covers.
func (h *GRPCHandler) WithImageUpload(handler *command.CreateImageUploadHandler) *GRPCHandler {
	h.imageUploadHandler = handler
	return h
}

func (h *GRPCHandler) CreateImageUpload(
	ctx context.Context, req *socialv1message.CreateImageUploadRequest,
) (*socialv1message.CreateImageUploadResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}
	if h.imageUploadHandler == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, "not available")
	}
	upload, public, err := h.imageUploadHandler.Handle(ctx, actor.UserID, req.GetContentType())
	if err != nil {
		return nil, socialError(err)
	}
	return &socialv1message.CreateImageUploadResponse{UploadUrl: upload, PublicUrl: public}, nil
}

// CreateSponsoredImageUpload is the deprecated name of CreateImageUpload.
func (h *GRPCHandler) CreateSponsoredImageUpload(
	ctx context.Context, req *socialv1message.CreateSponsoredImageUploadRequest,
) (*socialv1message.CreateSponsoredImageUploadResponse, error) {
	res, err := h.CreateImageUpload(ctx, &socialv1message.CreateImageUploadRequest{
		FileName: req.GetFileName(), ContentType: req.GetContentType(),
	})
	if err != nil {
		return nil, err
	}
	return &socialv1message.CreateSponsoredImageUploadResponse{UploadUrl: res.GetUploadUrl(), PublicUrl: res.GetPublicUrl()}, nil
}

// WithGetFeedItem enables reading one post by id.
func (h *GRPCHandler) WithGetFeedItem(handler *query.GetFeedItemHandler) *GRPCHandler {
	h.getFeedItemHandler = handler
	return h
}

func (h *GRPCHandler) GetFeedItem(
	ctx context.Context,
	req *socialv1message.GetFeedItemRequest,
) (*socialv1message.GetFeedItemResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}
	if h.getFeedItemHandler == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, "not available")
	}
	item, err := h.getFeedItemHandler.Handle(ctx, actor.UserID, req.GetFeedItemId())
	if err != nil {
		return nil, socialError(err)
	}
	return &socialv1message.GetFeedItemResponse{Item: mapFeedItemDTOToProto(item)}, nil
}

var _ socialv1serviceconnect.SocialServiceHandler = (*GRPCHandler)(nil)

func NewGRPCHandler(
	followUserHandler *command.FollowUserHandler,
	unfollowUserHandler *command.UnfollowUserHandler,
	createPostHandler *command.CreatePostHandler,
	deleteFeedItemHandler *command.DeleteFeedItemHandler,
	reactTargetHandler *command.ReactTargetHandler,
	addCommentHandler *command.AddCommentHandler,
	deleteCommentHandler *command.DeleteCommentHandler,
	getActivityFeedHandler *query.GetActivityFeedHandler,
	getUserProfileFeedHandler *query.GetUserProfileFeedHandler,
	getSocialSummaryHandler *query.GetSocialSummaryHandler,
	getFollowersHandler *query.GetFollowersHandler,
	getFollowingHandler *query.GetFollowingHandler,
	listCommentsHandler *query.ListCommentsHandler,
	listReactionsHandler *query.ListReactionsHandler,
	searchUsersHandler *query.SearchUsersHandler,
	searchPostsHandler *query.SearchPostsHandler,
) *GRPCHandler {
	return &GRPCHandler{
		followUserHandler:         followUserHandler,
		unfollowUserHandler:       unfollowUserHandler,
		createPostHandler:         createPostHandler,
		deleteFeedItemHandler:     deleteFeedItemHandler,
		reactTargetHandler:        reactTargetHandler,
		addCommentHandler:         addCommentHandler,
		deleteCommentHandler:      deleteCommentHandler,
		getActivityFeedHandler:    getActivityFeedHandler,
		getUserProfileFeedHandler: getUserProfileFeedHandler,
		getSocialSummaryHandler:   getSocialSummaryHandler,
		getFollowersHandler:       getFollowersHandler,
		getFollowingHandler:       getFollowingHandler,
		listCommentsHandler:       listCommentsHandler,
		listReactionsHandler:      listReactionsHandler,
		searchUsersHandler:        searchUsersHandler,
		searchPostsHandler:        searchPostsHandler,
	}
}

func (h *GRPCHandler) FollowUser(
	ctx context.Context,
	req *socialv1message.FollowUserRequest,
) (*socialv1message.FollowUserResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}

	err = h.followUserHandler.Handle(ctx, command.FollowUserCommand{
		FollowerID:  actor.UserID,
		FollowingID: req.GetFollowingId(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	return &socialv1message.FollowUserResponse{
		Success: true,
		Message: "Followed successfully",
	}, nil
}

func (h *GRPCHandler) UnfollowUser(
	ctx context.Context,
	req *socialv1message.UnfollowUserRequest,
) (*socialv1message.UnfollowUserResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}

	err = h.unfollowUserHandler.Handle(ctx, command.UnfollowUserCommand{
		FollowerID:  actor.UserID,
		FollowingID: req.GetFollowingId(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	return &socialv1message.UnfollowUserResponse{
		Success: true,
		Message: "Unfollowed successfully",
	}, nil
}

func (h *GRPCHandler) GetFollowers(
	ctx context.Context,
	req *socialv1message.GetFollowersRequest,
) (*socialv1message.GetFollowersResponse, error) {
	targetUserID := req.GetUserId()
	currentUserID := optionalViewerID(ctx)
	if targetUserID == "" {
		targetUserID = currentUserID
	}
	if targetUserID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "user_id required or authentication required")
	}

	res, err := h.getFollowersHandler.Handle(ctx, query.GetFollowersQuery{
		UserID:        targetUserID,
		CurrentUserID: currentUserID,
		PageSize:      int(req.GetPageSize()),
		Cursor:        req.GetCursor(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	pbFollowers := make([]*socialv1message.UserSocialSummary, len(res.Followers))
	for i, f := range res.Followers {
		pbFollowers[i] = &socialv1message.UserSocialSummary{
			UserId:      f.UserID,
			FullName:    f.FullName,
			AvatarUrl:   f.AvatarURL,
			IsFollowing: f.IsFollowing,
		}
	}

	return &socialv1message.GetFollowersResponse{
		Followers:  pbFollowers,
		NextCursor: res.NextCursor,
		TotalCount: res.TotalCount,
	}, nil
}

func (h *GRPCHandler) GetFollowing(
	ctx context.Context,
	req *socialv1message.GetFollowingRequest,
) (*socialv1message.GetFollowingResponse, error) {
	targetUserID := req.GetUserId()
	currentUserID := optionalViewerID(ctx)
	if targetUserID == "" {
		targetUserID = currentUserID
	}
	if targetUserID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "user_id required or authentication required")
	}

	res, err := h.getFollowingHandler.Handle(ctx, query.GetFollowingQuery{
		UserID:        targetUserID,
		CurrentUserID: currentUserID,
		PageSize:      int(req.GetPageSize()),
		Cursor:        req.GetCursor(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	pbFollowing := make([]*socialv1message.UserSocialSummary, len(res.Following))
	for i, f := range res.Following {
		pbFollowing[i] = &socialv1message.UserSocialSummary{
			UserId:      f.UserID,
			FullName:    f.FullName,
			AvatarUrl:   f.AvatarURL,
			IsFollowing: f.IsFollowing,
		}
	}

	return &socialv1message.GetFollowingResponse{
		Following:  pbFollowing,
		NextCursor: res.NextCursor,
		TotalCount: res.TotalCount,
	}, nil
}

func (h *GRPCHandler) GetSocialSummary(
	ctx context.Context,
	req *socialv1message.GetSocialSummaryRequest,
) (*socialv1message.GetSocialSummaryResponse, error) {
	targetUserID := req.GetUserId()
	currentUserID := optionalViewerID(ctx)
	if targetUserID == "" {
		targetUserID = currentUserID
	}
	if targetUserID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "user_id required or authentication required")
	}

	res, err := h.getSocialSummaryHandler.Handle(ctx, query.GetSocialSummaryQuery{
		TargetUserID:  targetUserID,
		CurrentUserID: currentUserID,
	})
	if err != nil {
		return nil, socialError(err)
	}

	return &socialv1message.GetSocialSummaryResponse{
		UserId:         res.UserID,
		FullName:       res.FullName,
		AvatarUrl:      res.AvatarURL,
		Role:           res.Role,
		FollowerCount:  res.FollowerCount,
		FollowingCount: res.FollowingCount,
		PostCount:      res.PostCount,
		IsFollowing:    res.IsFollowing,
	}, nil
}

func (h *GRPCHandler) SearchUsers(
	ctx context.Context,
	req *socialv1message.SearchUsersRequest,
) (*socialv1message.SearchUsersResponse, error) {
	currentUserID := optionalViewerID(ctx)

	res, err := h.searchUsersHandler.Handle(ctx, query.SearchUsersQuery{
		CurrentUserID: currentUserID,
		Query:         req.GetQuery(),
		Role:          req.GetRole(),
		PageSize:      int(req.GetPageSize()),
		Cursor:        req.GetCursor(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	pbUsers := make([]*socialv1message.DiscoverUserItem, len(res.Users))
	for i, u := range res.Users {
		pbUsers[i] = &socialv1message.DiscoverUserItem{
			UserId:        u.UserID,
			FullName:      u.FullName,
			AvatarUrl:     u.AvatarURL,
			Role:          u.Role,
			IsFollowing:   u.IsFollowing,
			FollowerCount: u.FollowerCount,
		}
	}

	return &socialv1message.SearchUsersResponse{
		Users:      pbUsers,
		NextCursor: res.NextCursor,
		TotalCount: res.TotalCount,
	}, nil
}

func (h *GRPCHandler) CreatePost(
	ctx context.Context,
	req *socialv1message.CreatePostRequest,
) (*socialv1message.CreatePostResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}

	res, err := h.createPostHandler.Handle(ctx, command.CreatePostCommand{
		UserID:     actor.UserID,
		Caption:    req.GetCaption(),
		MediaURLs:  req.GetMediaUrls(),
		Visibility: req.GetVisibility(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	item := res.Item
	return &socialv1message.CreatePostResponse{
		Item: &socialv1message.FeedItem{
			Id:              item.ID(),
			UserId:          item.UserID(),
			AuthorName:      res.UserName,
			AuthorAvatarUrl: res.UserAvatarURL,
			ItemType:        socialv1message.FeedItemType_FEED_ITEM_TYPE_POST,
			Caption:         item.Caption(),
			MediaUrls:       item.MediaURLs(),
			Visibility:      item.Visibility().String(),
			ReactionCount:   item.ReactionCount(),
			CommentCount:    item.CommentCount(),
			UserReaction:    "",
			CreatedAt:       timestamppb.New(item.CreatedAt()),
			UpdatedAt:       timestamppb.New(item.UpdatedAt()),
		},
	}, nil
}

func (h *GRPCHandler) DeleteFeedItem(
	ctx context.Context,
	req *socialv1message.DeleteFeedItemRequest,
) (*socialv1message.DeleteFeedItemResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}

	err = h.deleteFeedItemHandler.Handle(ctx, command.DeleteFeedItemCommand{
		FeedItemID: req.GetFeedItemId(),
		UserID:     actor.UserID,
	})
	if err != nil {
		return nil, socialError(err)
	}

	return &socialv1message.DeleteFeedItemResponse{Success: true}, nil
}

func mapFeedItemDTOToProto(item *query.FeedItemDTO) *socialv1message.FeedItem {
	itemType := socialv1message.FeedItemType_FEED_ITEM_TYPE_POST
	switch item.ItemType {
	case "WORKOUT_ACTIVITY":
		itemType = socialv1message.FeedItemType_FEED_ITEM_TYPE_WORKOUT_ACTIVITY
	case "SPONSORED":
		itemType = socialv1message.FeedItemType_FEED_ITEM_TYPE_SPONSORED
	}

	pbItem := &socialv1message.FeedItem{
		Id:              item.ID,
		UserId:          item.UserID,
		AuthorName:      item.AuthorName,
		AuthorAvatarUrl: item.AuthorAvatarURL,
		ItemType:        itemType,
		Caption:         item.Caption,
		MediaUrls:       item.MediaURLs,
		Visibility:      item.Visibility,
		ReactionCount:   item.ReactionCount,
		CommentCount:    item.CommentCount,
		UserReaction:    item.UserReaction,
		CreatedAt:       timestamppb.New(item.CreatedAt),
		UpdatedAt:       timestamppb.New(item.UpdatedAt),
	}

	if item.Sponsored != nil {
		pbItem.Sponsored = sponsoredProto(item.Sponsored)
	}

	if item.ItemType == "WORKOUT_ACTIVITY" && !item.WorkoutData.IsZero() {
		pbItem.WorkoutData = &socialv1message.WorkoutMetricsSummary{
			SessionId:       item.WorkoutData.SessionID(),
			WorkoutTitle:    item.WorkoutData.WorkoutTitle(),
			DurationSeconds: item.WorkoutData.DurationSeconds(),
			TotalVolumeKg:   float32(item.WorkoutData.TotalVolumeKg()),
			ExerciseCount:   item.WorkoutData.ExerciseCount(),
			TotalSets:       item.WorkoutData.TotalSets(),
		}
	}

	return pbItem
}

func (h *GRPCHandler) GetActivityFeed(
	ctx context.Context,
	req *socialv1message.GetActivityFeedRequest,
) (*socialv1message.GetActivityFeedResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}

	res, err := h.getActivityFeedHandler.Handle(ctx, query.GetActivityFeedQuery{
		CurrentUserID: actor.UserID,
		PageSize:      int(req.GetPageSize()),
		Cursor:        req.GetCursor(),
		FeedMode:      req.GetFeedMode(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	pbItems := make([]*socialv1message.FeedItem, 0, len(res.Items))
	for _, item := range res.Items {
		pbItems = append(pbItems, mapFeedItemDTOToProto(item))
	}

	return &socialv1message.GetActivityFeedResponse{
		Items:      pbItems,
		NextCursor: res.NextCursor,
	}, nil
}

func (h *GRPCHandler) GetUserProfileFeed(
	ctx context.Context,
	req *socialv1message.GetUserProfileFeedRequest,
) (*socialv1message.GetUserProfileFeedResponse, error) {
	currentUserID := optionalViewerID(ctx)

	targetUserID := req.GetUserId()
	if targetUserID == "" {
		targetUserID = currentUserID
	}
	if targetUserID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "user_id required or authentication required")
	}

	res, err := h.getUserProfileFeedHandler.Handle(ctx, query.GetUserProfileFeedQuery{
		TargetUserID:  targetUserID,
		CurrentUserID: currentUserID,
		PageSize:      int(req.GetPageSize()),
		Cursor:        req.GetCursor(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	pbItems := make([]*socialv1message.FeedItem, 0, len(res.Items))
	for _, item := range res.Items {
		pbItems = append(pbItems, mapFeedItemDTOToProto(item))
	}

	return &socialv1message.GetUserProfileFeedResponse{
		Items:      pbItems,
		NextCursor: res.NextCursor,
	}, nil
}

func (h *GRPCHandler) SearchPosts(
	ctx context.Context,
	req *socialv1message.SearchPostsRequest,
) (*socialv1message.SearchPostsResponse, error) {
	currentUserID := optionalViewerID(ctx)

	itemTypeStr := ""
	switch req.GetItemType() {
	case socialv1message.FeedItemType_FEED_ITEM_TYPE_POST:
		itemTypeStr = "POST"
	case socialv1message.FeedItemType_FEED_ITEM_TYPE_WORKOUT_ACTIVITY:
		itemTypeStr = "WORKOUT_ACTIVITY"
	}

	authorID := ""
	if req.UserId != nil {
		authorID = req.GetUserId()
	}

	res, err := h.searchPostsHandler.Handle(ctx, query.SearchPostsQuery{
		ViewerID: currentUserID,
		AuthorID: authorID,
		Query:    req.GetQuery(),
		ItemType: itemTypeStr,
		PageSize: int(req.GetPageSize()),
		Cursor:   req.GetCursor(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	items := make([]*socialv1message.FeedItem, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, mapFeedItemDTOToProto(it))
	}

	return &socialv1message.SearchPostsResponse{
		Items:      items,
		NextCursor: res.NextCursor,
		TotalCount: res.TotalCount,
	}, nil
}

func (h *GRPCHandler) ReactTarget(
	ctx context.Context,
	req *socialv1message.ReactTargetRequest,
) (*socialv1message.ReactTargetResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}

	if req.GetReactionType() < socialv1message.ReactionType_REACTION_TYPE_LIKE || req.GetReactionType() > socialv1message.ReactionType_REACTION_TYPE_CLAP {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid reaction type")
	}
	reactionTypeStr := req.GetReactionType().String()
	// Strip "REACTION_TYPE_" prefix if present
	if len(reactionTypeStr) > 14 && reactionTypeStr[:14] == "REACTION_TYPE_" {
		reactionTypeStr = reactionTypeStr[14:]
	}

	res, err := h.reactTargetHandler.Handle(ctx, command.ReactTargetCommand{
		UserID:       actor.UserID,
		FeedItemID:   req.GetFeedItemId(),
		ReactionType: reactionTypeStr,
	})
	if err != nil {
		return nil, socialError(err)
	}

	return &socialv1message.ReactTargetResponse{
		Success:         true,
		CurrentReaction: res.CurrentReaction,
	}, nil
}

func (h *GRPCHandler) ListReactions(
	ctx context.Context,
	req *socialv1message.ListReactionsRequest,
) (*socialv1message.ListReactionsResponse, error) {
	if strings.TrimSpace(req.GetFeedItemId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "feed_item_id required")
	}

	res, err := h.listReactionsHandler.Handle(ctx, query.ListReactionsQuery{
		ViewerID:   optionalViewerID(ctx),
		FeedItemID: req.GetFeedItemId(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	pbReactions := make([]*socialv1message.ReactionItem, 0, len(res.Reactions))
	for _, r := range res.Reactions {
		reactionTypeEnum := socialv1message.ReactionType_REACTION_TYPE_UNSPECIFIED
		switch r.ReactionType {
		case "LIKE":
			reactionTypeEnum = socialv1message.ReactionType_REACTION_TYPE_LIKE
		case "FIRE":
			reactionTypeEnum = socialv1message.ReactionType_REACTION_TYPE_FIRE
		case "MUSCLE":
			reactionTypeEnum = socialv1message.ReactionType_REACTION_TYPE_MUSCLE
		case "CLAP":
			reactionTypeEnum = socialv1message.ReactionType_REACTION_TYPE_CLAP
		}

		pbReactions = append(pbReactions, &socialv1message.ReactionItem{
			UserId:          r.UserID,
			AuthorName:      r.AuthorName,
			AuthorAvatarUrl: r.AuthorAvatarURL,
			ReactionType:    reactionTypeEnum,
			CreatedAt:       timestamppb.New(r.CreatedAt),
		})
	}

	return &socialv1message.ListReactionsResponse{
		Reactions:  pbReactions,
		TotalCount: res.TotalCount,
	}, nil
}

func (h *GRPCHandler) AddComment(
	ctx context.Context,
	req *socialv1message.AddCommentRequest,
) (*socialv1message.AddCommentResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}

	var parentID *string
	if req.ParentId != nil && *req.ParentId != "" {
		parentID = req.ParentId
	}

	res, err := h.addCommentHandler.Handle(ctx, command.AddCommentCommand{
		UserID:     actor.UserID,
		FeedItemID: req.GetFeedItemId(),
		Content:    req.GetContent(),
		ParentID:   parentID,
	})
	if err != nil {
		return nil, socialError(err)
	}

	c := res.Comment
	return &socialv1message.AddCommentResponse{
		Comment: &socialv1message.CommentItem{
			Id:              c.ID(),
			UserId:          c.UserID(),
			AuthorName:      res.UserName,
			AuthorAvatarUrl: res.UserAvatarURL,
			FeedItemId:      c.FeedItemID(),
			ParentId:        c.ParentID(),
			Content:         c.Content(),
			CreatedAt:       timestamppb.New(c.CreatedAt()),
		},
	}, nil
}

func (h *GRPCHandler) ListComments(
	ctx context.Context,
	req *socialv1message.ListCommentsRequest,
) (*socialv1message.ListCommentsResponse, error) {

	res, err := h.listCommentsHandler.Handle(ctx, query.ListCommentsQuery{
		ViewerID:   optionalViewerID(ctx),
		FeedItemID: req.GetFeedItemId(),
		PageSize:   int(req.GetPageSize()),
		Cursor:     req.GetCursor(),
	})
	if err != nil {
		return nil, socialError(err)
	}

	pbComments := make([]*socialv1message.CommentItem, 0, len(res.Comments))
	for _, c := range res.Comments {
		pbComments = append(pbComments, &socialv1message.CommentItem{
			Id:              c.ID,
			UserId:          c.UserID,
			AuthorName:      c.AuthorName,
			AuthorAvatarUrl: c.AuthorAvatarURL,
			FeedItemId:      c.FeedItemID,
			ParentId:        c.ParentID,
			Content:         c.Content,
			CreatedAt:       timestamppb.New(c.CreatedAt),
		})
	}

	return &socialv1message.ListCommentsResponse{
		Comments:   pbComments,
		NextCursor: res.NextCursor,
		TotalCount: res.TotalCount,
	}, nil
}

func (h *GRPCHandler) DeleteComment(
	ctx context.Context,
	req *socialv1message.DeleteCommentRequest,
) (*socialv1message.DeleteCommentResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "authentication required")
	}

	err = h.deleteCommentHandler.Handle(ctx, command.DeleteCommentCommand{
		CommentID: req.GetCommentId(),
		UserID:    actor.UserID,
	})
	if err != nil {
		return nil, socialError(err)
	}

	return &socialv1message.DeleteCommentResponse{Success: true}, nil
}
