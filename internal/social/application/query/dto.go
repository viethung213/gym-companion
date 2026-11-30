package query

import (
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type FeedItemDTO struct {
	ID              string
	UserID          string
	AuthorName      string
	AuthorAvatarURL string
	ItemType        string // "POST" | "WORKOUT_ACTIVITY"
	Caption         string
	MediaURLs       []string
	Visibility      string
	ReactionCount   int32
	CommentCount    int32
	UserReaction    string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	WorkoutData     vo.WorkoutMetrics
	// Sponsored is set for a partner's ad (ItemType "SPONSORED").
	Sponsored *SponsoredDTO
}

// SponsoredDTO is an ad's content and whether feeds still show it.
type SponsoredDTO struct {
	Content *vo.SponsoredContent
	Running bool
}

// SponsoredOf returns the ad part of an item, nil for other items.
func SponsoredOf(item *aggregate.FeedItem, now time.Time) *SponsoredDTO {
	if item.ItemType() != vo.ItemTypeSponsored {
		return nil
	}
	return &SponsoredDTO{Content: item.Sponsored(), Running: item.Sponsored().Running(now)}
}

type CommentItemDTO struct {
	ID              string
	UserID          string
	AuthorName      string
	AuthorAvatarURL string
	FeedItemID      string
	ParentID        *string
	Content         string
	CreatedAt       time.Time
}

type SocialSummaryDTO struct {
	UserID         string
	FullName       string
	AvatarURL      string
	Role           string
	FollowerCount  int32
	FollowingCount int32
	PostCount      int32
	IsFollowing    bool
}

type UserSocialSummaryDTO struct {
	UserID      string
	FullName    string
	AvatarURL   string
	IsFollowing bool
}

type ReactionItemDTO struct {
	UserID          string
	AuthorName      string
	AuthorAvatarURL string
	ReactionType    string
	CreatedAt       time.Time
}
