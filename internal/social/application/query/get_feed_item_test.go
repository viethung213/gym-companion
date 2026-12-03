package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/service"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

// followPairs knows exactly who follows whom.
type followPairs struct {
	*queryMockFollowRepo
	pairs map[string]bool // "follower>following"
}

func (f *followPairs) IsFollowing(_ context.Context, followerID, followingID string) (bool, error) {
	return f.pairs[followerID+">"+followingID], nil
}

func postWith(t *testing.T, id string, visibility vo.Visibility) *aggregate.FeedItem {
	t.Helper()
	now := time.Now().UTC()
	p, err := aggregate.NewPostItem(id, "author", "hello", nil, visibility, 2, 1, now, now)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func feedItemHandler(t *testing.T) *GetFeedItemHandler {
	t.Helper()
	r, _ := entity.NewReaction("r-1", "fan", "public", vo.ReactionTypeFire, time.Now())
	return NewGetFeedItemHandler(
		service.NewFeedAccess(
			&queryMockFeedItemRepo{items: []*aggregate.FeedItem{
				postWith(t, "public", vo.VisibilityPublic),
				postWith(t, "followers", vo.VisibilityFollowersOnly),
				postWith(t, "private", vo.VisibilityPrivate),
			}},
			&followPairs{queryMockFollowRepo: &queryMockFollowRepo{}, pairs: map[string]bool{"fan>author": true}},
		),
		&queryMockInteractionRepo{reactions: []*entity.Reaction{r}},
		&mockUserSnapshotRepo{users: map[string]*entity.UserSnapshot{
			"author": entity.NewUserSnapshot("author", "Author Name", "https://img/a.png", "user", time.Time{}),
		}},
	)
}

func TestGetFeedItem_AnyPostByID(t *testing.T) {
	h := feedItemHandler(t)
	got, err := h.Handle(context.Background(), "fan", "public")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "public" || got.AuthorName != "Author Name" || got.UserReaction != "FIRE" || got.ReactionCount != 2 {
		t.Errorf("item = %+v", got)
	}
}

func TestGetFeedItem_RespectsVisibility(t *testing.T) {
	h := feedItemHandler(t)
	cases := []struct {
		viewer, id string
		visible    bool
	}{
		{"stranger", "public", true},
		{"fan", "followers", true},
		{"stranger", "followers", false},
		{"author", "followers", true},
		{"fan", "private", false},
		{"author", "private", true},
		{"fan", "missing", false},
	}
	for _, c := range cases {
		_, err := h.Handle(context.Background(), c.viewer, c.id)
		if c.visible && err != nil {
			t.Errorf("%s reading %s: %v, want the post", c.viewer, c.id, err)
		}
		if !c.visible && !errors.Is(err, derror.ErrPostNotFound) {
			t.Errorf("%s reading %s: err = %v, want ErrPostNotFound (never leak a hidden post)", c.viewer, c.id, err)
		}
	}
}

func TestGetFeedItem_SponsoredKeepsItsContent(t *testing.T) {
	now := time.Now().UTC()
	ad := testAd(t, "ad-1", "Winter sale", now)
	h := NewGetFeedItemHandler(
		service.NewFeedAccess(&queryMockFeedItemRepo{items: []*aggregate.FeedItem{ad}}, &followPairs{queryMockFollowRepo: &queryMockFollowRepo{}}),
		&queryMockInteractionRepo{},
		&mockUserSnapshotRepo{users: map[string]*entity.UserSnapshot{}},
	)
	got, err := h.Handle(context.Background(), "someone", "ad-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Sponsored == nil || got.Sponsored.Content.Title() != "Winter sale" || !got.Sponsored.Running {
		t.Fatalf("sponsored = %+v, want the running ad content", got.Sponsored)
	}
}
