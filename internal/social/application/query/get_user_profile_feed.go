package query

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type GetUserProfileFeedQuery struct {
	TargetUserID  string
	CurrentUserID string
	PageSize      int
	Cursor        string
}

type GetUserProfileFeedResult struct {
	Items      []*FeedItemDTO
	NextCursor string
}

type GetUserProfileFeedHandler struct {
	feedItemRepo     repository.FeedItemRepository
	userSnapshotRepo repository.UserSnapshotRepository
	followRepo       repository.FollowRepository
}

func NewGetUserProfileFeedHandler(
	feedItemRepo repository.FeedItemRepository,
	userSnapshotRepo repository.UserSnapshotRepository,
	followRepo repository.FollowRepository,
) *GetUserProfileFeedHandler {
	return &GetUserProfileFeedHandler{
		feedItemRepo:     feedItemRepo,
		userSnapshotRepo: userSnapshotRepo,
		followRepo:       followRepo,
	}
}

func (h *GetUserProfileFeedHandler) Handle(ctx context.Context, q GetUserProfileFeedQuery) (*GetUserProfileFeedResult, error) {
	if q.PageSize <= 0 {
		q.PageSize = 20
	}

	follows := false
	if q.CurrentUserID != "" && q.CurrentUserID != q.TargetUserID {
		var followErr error
		follows, followErr = h.followRepo.IsFollowing(ctx, q.CurrentUserID, q.TargetUserID)
		if followErr != nil {
			return nil, fmt.Errorf("check profile visibility: %w", followErr)
		}
	}
	isOwner := q.CurrentUserID != "" && q.CurrentUserID == q.TargetUserID
	visibilities := vo.ViewableVisibilities(isOwner, follows)
	feedItems, nextCursor, err := h.feedItemRepo.GetByUserID(ctx, q.TargetUserID, visibilities, q.PageSize, q.Cursor)
	if err != nil {
		return nil, fmt.Errorf("fetch user feed items: %w", err)
	}

	userInfo, _ := h.userSnapshotRepo.GetByID(ctx, q.TargetUserID)
	authorName := ""
	avatarURL := entity.DefaultAvatarURL
	if userInfo != nil {
		authorName = userInfo.FullName()
		if userInfo.AvatarURL() != "" {
			avatarURL = userInfo.AvatarURL()
		}
	}

	result := make([]*FeedItemDTO, 0, len(feedItems))
	for _, item := range feedItems {
		result = append(result, &FeedItemDTO{
			ID:              item.ID(),
			UserID:          item.UserID(),
			AuthorName:      authorName,
			AuthorAvatarURL: avatarURL,
			ItemType:        item.ItemType().String(),
			Caption:         item.Caption(),
			MediaURLs:       item.MediaURLs(),
			Visibility:      item.Visibility().String(),
			ReactionCount:   item.ReactionCount(),
			CommentCount:    item.CommentCount(),
			CreatedAt:       item.CreatedAt(),
			UpdatedAt:       item.UpdatedAt(),
			WorkoutData:     item.WorkoutData(),
			Sponsored:       SponsoredOf(item, time.Now()),
		})
	}

	return &GetUserProfileFeedResult{
		Items:      result,
		NextCursor: nextCursor,
	}, nil
}
