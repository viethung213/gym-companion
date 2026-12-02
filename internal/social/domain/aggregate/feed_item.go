package aggregate

import (
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type FeedItem struct {
	id            string
	userID        string
	itemType      vo.ItemType
	caption       string
	mediaURLs     []string
	workoutData   vo.WorkoutMetrics
	sponsored     *vo.SponsoredContent
	visibility    vo.Visibility
	reactionCount int32
	commentCount  int32
	createdAt     time.Time
	updatedAt     time.Time
}

func NewPostItem(
	id string,
	userID string,
	caption string,
	mediaURLs []string,
	visibility vo.Visibility,
	reactionCount int32,
	commentCount int32,
	createdAt time.Time,
	updatedAt time.Time,
) (*FeedItem, error) {
	if strings.TrimSpace(caption) == "" && len(mediaURLs) == 0 {
		return nil, derror.ErrEmptyContent
	}
	if strings.TrimSpace(userID) == "" {
		return nil, derror.ErrUnauthorized
	}

	now := time.Now().UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	if updatedAt.IsZero() {
		updatedAt = now
	}

	copiedURLs := make([]string, len(mediaURLs))
	copy(copiedURLs, mediaURLs)

	return &FeedItem{
		id:            id,
		userID:        userID,
		itemType:      vo.ItemTypePost,
		caption:       caption,
		mediaURLs:     copiedURLs,
		visibility:    visibility,
		reactionCount: reactionCount,
		commentCount:  commentCount,
		createdAt:     createdAt,
		updatedAt:     updatedAt,
	}, nil
}

func NewWorkoutActivityItem(
	id string,
	userID string,
	caption string,
	mediaURLs []string,
	workoutData vo.WorkoutMetrics,
	visibility vo.Visibility,
	reactionCount int32,
	commentCount int32,
	createdAt time.Time,
	updatedAt time.Time,
) (*FeedItem, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, derror.ErrUnauthorized
	}
	if strings.TrimSpace(caption) == "" && len(mediaURLs) == 0 && workoutData.IsZero() {
		return nil, derror.ErrEmptyContent
	}

	now := time.Now().UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	if updatedAt.IsZero() {
		updatedAt = now
	}

	copiedURLs := make([]string, len(mediaURLs))
	copy(copiedURLs, mediaURLs)

	return &FeedItem{
		id:            id,
		userID:        userID,
		itemType:      vo.ItemTypeWorkoutActivity,
		caption:       caption,
		mediaURLs:     copiedURLs,
		workoutData:   workoutData,
		visibility:    visibility,
		reactionCount: reactionCount,
		commentCount:  commentCount,
		createdAt:     createdAt,
		updatedAt:     updatedAt,
	}, nil
}

// NewSponsoredItem is a brand partner's ad: always public, captioned with its title.
func NewSponsoredItem(id, userID string, content *vo.SponsoredContent, now time.Time) (*FeedItem, error) {
	return RestoreSponsoredItem(id, userID, content, 0, 0, now.UTC(), now.UTC())
}

// RestoreSponsoredItem rebuilds a stored ad.
func RestoreSponsoredItem(
	id, userID string,
	content *vo.SponsoredContent,
	reactionCount, commentCount int32,
	createdAt, updatedAt time.Time,
) (*FeedItem, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, derror.ErrUnauthorized
	}
	if content == nil || content.Title() == "" {
		return nil, derror.ErrEmptyContent
	}
	return &FeedItem{
		id:            id,
		userID:        userID,
		itemType:      vo.ItemTypeSponsored,
		caption:       content.Title(),
		sponsored:     content,
		visibility:    vo.VisibilityPublic,
		reactionCount: reactionCount,
		commentCount:  commentCount,
		createdAt:     createdAt,
		updatedAt:     updatedAt,
	}, nil
}

// Sponsored is the ad content; nil for other items.
func (f *FeedItem) Sponsored() *vo.SponsoredContent { return f.sponsored }

// UpdateSponsored replaces an ad's content.
func (f *FeedItem) UpdateSponsored(content *vo.SponsoredContent, now time.Time) error {
	if f.itemType != vo.ItemTypeSponsored || content == nil {
		return derror.ErrPostNotFound
	}
	f.sponsored = content
	f.caption = content.Title()
	f.updatedAt = now.UTC()
	return nil
}

// EndSponsored stops an ad from showing in feeds from now on; it stays on the partner's profile.
func (f *FeedItem) EndSponsored(now time.Time) error {
	if f.itemType != vo.ItemTypeSponsored {
		return derror.ErrPostNotFound
	}
	if f.sponsored.Running(now) {
		f.sponsored = f.sponsored.EndedAt(now)
	}
	f.updatedAt = now.UTC()
	return nil
}

func (f *FeedItem) ID() string            { return f.id }
func (f *FeedItem) UserID() string        { return f.userID }
func (f *FeedItem) ItemType() vo.ItemType { return f.itemType }
func (f *FeedItem) Caption() string       { return f.caption }
func (f *FeedItem) MediaURLs() []string {
	res := make([]string, len(f.mediaURLs))
	copy(res, f.mediaURLs)
	return res
}
func (f *FeedItem) WorkoutData() vo.WorkoutMetrics { return f.workoutData }
func (f *FeedItem) Visibility() vo.Visibility      { return f.visibility }
func (f *FeedItem) ReactionCount() int32           { return f.reactionCount }
func (f *FeedItem) CommentCount() int32            { return f.commentCount }
func (f *FeedItem) CreatedAt() time.Time           { return f.createdAt }
func (f *FeedItem) UpdatedAt() time.Time           { return f.updatedAt }

func (f *FeedItem) IncrementReaction() {
	f.reactionCount++
}

func (f *FeedItem) DecrementReaction() {
	if f.reactionCount > 0 {
		f.reactionCount--
	}
}

func (f *FeedItem) IncrementComment() {
	f.commentCount++
}

func (f *FeedItem) DecrementComment() {
	if f.commentCount > 0 {
		f.commentCount--
	}
}

// VisibleTo applies post privacy before content or interactions are returned.
func (f *FeedItem) VisibleTo(viewerID string, followsAuthor bool) bool {
	if viewerID != "" && f.userID == viewerID {
		return true
	}
	switch f.visibility {
	case vo.VisibilityPublic:
		return true
	case vo.VisibilityFollowersOnly:
		return viewerID != "" && followsAuthor
	default:
		return false
	}
}
