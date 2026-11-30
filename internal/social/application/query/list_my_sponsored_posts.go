package query

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/repository"
)

// ListMySponsoredPostsHandler lists a partner's ads for its workspace, ended ones included.
type ListMySponsoredPostsHandler struct {
	repo  repository.SponsoredPostRepository
	users repository.UserSnapshotRepository
	now   func() time.Time
}

func NewListMySponsoredPostsHandler(
	repo repository.SponsoredPostRepository, users repository.UserSnapshotRepository, now func() time.Time,
) *ListMySponsoredPostsHandler {
	return &ListMySponsoredPostsHandler{repo: repo, users: users, now: now}
}

func (h *ListMySponsoredPostsHandler) Handle(ctx context.Context, userID string) ([]*FeedItemDTO, error) {
	items, err := h.repo.ListSponsoredByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list sponsored posts: %w", err)
	}
	var name, avatar string
	if u, err := h.users.GetByID(ctx, userID); err == nil && u != nil {
		name, avatar = u.FullName(), u.AvatarURL()
	}
	now := h.now()
	out := make([]*FeedItemDTO, 0, len(items))
	for _, item := range items {
		out = append(out, &FeedItemDTO{
			ID:              item.ID(),
			UserID:          item.UserID(),
			AuthorName:      name,
			AuthorAvatarURL: avatar,
			ItemType:        item.ItemType().String(),
			Caption:         item.Caption(),
			Visibility:      item.Visibility().String(),
			ReactionCount:   item.ReactionCount(),
			CommentCount:    item.CommentCount(),
			CreatedAt:       item.CreatedAt(),
			UpdatedAt:       item.UpdatedAt(),
			Sponsored:       SponsoredOf(item, now),
		})
	}
	return out, nil
}
