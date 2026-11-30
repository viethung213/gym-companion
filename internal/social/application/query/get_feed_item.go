package query

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

// GetFeedItemHandler reads one post for its detail page, as the viewer may see it.
type GetFeedItemHandler struct {
	feedItemRepo     repository.FeedItemRepository
	followRepo       repository.FollowRepository
	interactionRepo  repository.InteractionRepository
	userSnapshotRepo repository.UserSnapshotRepository
}

func NewGetFeedItemHandler(
	feedItemRepo repository.FeedItemRepository,
	followRepo repository.FollowRepository,
	interactionRepo repository.InteractionRepository,
	userSnapshotRepo repository.UserSnapshotRepository,
) *GetFeedItemHandler {
	return &GetFeedItemHandler{
		feedItemRepo: feedItemRepo, followRepo: followRepo,
		interactionRepo: interactionRepo, userSnapshotRepo: userSnapshotRepo,
	}
}

// Handle returns derror.ErrPostNotFound both for a missing post and for one the
// viewer may not see, so a hidden post is never revealed.
func (h *GetFeedItemHandler) Handle(ctx context.Context, viewerID, feedItemID string) (*FeedItemDTO, error) {
	item, err := h.feedItemRepo.GetByID(ctx, feedItemID)
	if err != nil {
		return nil, fmt.Errorf("read feed item: %w", err)
	}
	if item == nil {
		return nil, derror.ErrPostNotFound
	}
	if item.UserID() != viewerID {
		switch item.Visibility() {
		case vo.VisibilityPrivate:
			return nil, derror.ErrPostNotFound
		case vo.VisibilityFollowersOnly:
			follows, err := h.followRepo.IsFollowing(ctx, viewerID, item.UserID())
			if err != nil {
				return nil, fmt.Errorf("check follow: %w", err)
			}
			if !follows {
				return nil, derror.ErrPostNotFound
			}
		}
	}

	dto := &FeedItemDTO{
		ID: item.ID(), UserID: item.UserID(), AuthorAvatarURL: entity.DefaultAvatarURL,
		ItemType: item.ItemType().String(), Caption: item.Caption(), MediaURLs: item.MediaURLs(),
		Visibility: item.Visibility().String(), ReactionCount: item.ReactionCount(),
		CommentCount: item.CommentCount(), CreatedAt: item.CreatedAt(), UpdatedAt: item.UpdatedAt(),
		WorkoutData: item.WorkoutData(), Sponsored: SponsoredOf(item, time.Now()),
	}
	if u, err := h.userSnapshotRepo.GetByID(ctx, item.UserID()); err == nil && u != nil {
		dto.AuthorName = u.FullName()
		if u.AvatarURL() != "" {
			dto.AuthorAvatarURL = u.AvatarURL()
		}
	}
	if viewerID != "" {
		reactions, err := h.interactionRepo.GetUserReactions(ctx, viewerID, []string{item.ID()})
		if err == nil {
			if r, ok := reactions[item.ID()]; ok && r != nil {
				dto.UserReaction = r.ReactionType().String()
			}
		}
	}
	return dto, nil
}
