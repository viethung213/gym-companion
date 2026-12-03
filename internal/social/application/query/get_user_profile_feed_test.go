package query

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

func TestGetUserProfileFeedHandler(t *testing.T) {
	now := time.Now().UTC()
	p, _ := aggregate.NewPostItem("p-1", "user-target", "Profile post", nil, vo.VisibilityPublic, 1, 0, now, now)

	feedItemRepo := &queryMockFeedItemRepo{items: []*aggregate.FeedItem{p}}
	userSnapshotRepo := &mockUserSnapshotRepo{
		users: map[string]*entity.UserSnapshot{
			"user-target": entity.NewUserSnapshot("user-target", "Target User", "http://avatar.jpg", "user", time.Time{}),
		},
	}

	handler := NewGetUserProfileFeedHandler(feedItemRepo, userSnapshotRepo, &queryMockFollowRepo{})

	res, err := handler.Handle(context.Background(), GetUserProfileFeedQuery{
		TargetUserID:  "user-target",
		CurrentUserID: "user-me",
		PageSize:      10,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(res.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(res.Items))
	}
	if res.Items[0].Caption != "Profile post" {
		t.Errorf("expected 'Profile post', got '%s'", res.Items[0].Caption)
	}
}

func TestProfileFeedFiltersHiddenPosts(t *testing.T) {
	for _, tc := range []struct {
		viewer string
		want   int
	}{{"author", 3}, {"fan", 2}, {"stranger", 1}, {"", 1}} {
		t.Run(tc.viewer, func(t *testing.T) {
			handler := NewGetUserProfileFeedHandler(
				&queryMockFeedItemRepo{items: []*aggregate.FeedItem{postWith(t, "public", vo.VisibilityPublic), postWith(t, "followers", vo.VisibilityFollowersOnly), postWith(t, "private", vo.VisibilityPrivate)}},
				&mockUserSnapshotRepo{},
				&followPairs{queryMockFollowRepo: &queryMockFollowRepo{}, pairs: map[string]bool{"fan>author": true}},
			)
			result, err := handler.Handle(context.Background(), GetUserProfileFeedQuery{TargetUserID: "author", CurrentUserID: tc.viewer})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Items) != tc.want {
				t.Fatalf("got %d visible posts, want %d", len(result.Items), tc.want)
			}
		})
	}
}

type failedProfileFollowRead struct{ *queryMockFollowRepo }

func (f *failedProfileFollowRead) IsFollowing(context.Context, string, string) (bool, error) {
	return false, errors.New("follow storage unavailable")
}

func TestProfileFeedFailsClosedWhenFollowReadFails(t *testing.T) {
	handler := NewGetUserProfileFeedHandler(
		&queryMockFeedItemRepo{items: []*aggregate.FeedItem{postWith(t, "followers", vo.VisibilityFollowersOnly)}},
		&mockUserSnapshotRepo{}, &failedProfileFollowRead{&queryMockFollowRepo{}},
	)
	result, err := handler.Handle(context.Background(), GetUserProfileFeedQuery{TargetUserID: "author", CurrentUserID: "fan"})
	if err == nil || result != nil {
		t.Fatalf("got result %v, error %v; expected no content on failed authorization read", result, err)
	}
}

func TestProfileFeedAsksRepositoryOnlyForVisiblePosts(t *testing.T) {
	public := []vo.Visibility{vo.VisibilityPublic}
	followers := []vo.Visibility{vo.VisibilityPublic, vo.VisibilityFollowersOnly}
	all := []vo.Visibility{vo.VisibilityPublic, vo.VisibilityFollowersOnly, vo.VisibilityPrivate}
	for _, tc := range []struct {
		viewer string
		want   []vo.Visibility
	}{{"author", all}, {"fan", followers}, {"stranger", public}, {"", public}} {
		t.Run(tc.viewer, func(t *testing.T) {
			repo := &queryMockFeedItemRepo{
				items:             []*aggregate.FeedItem{postWith(t, "public", vo.VisibilityPublic)},
				profileNextCursor: "next-page",
			}
			handler := NewGetUserProfileFeedHandler(repo, &mockUserSnapshotRepo{},
				&followPairs{queryMockFollowRepo: &queryMockFollowRepo{}, pairs: map[string]bool{"fan>author": true}})
			result, err := handler.Handle(context.Background(), GetUserProfileFeedQuery{TargetUserID: "author", CurrentUserID: tc.viewer, PageSize: 1})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(repo.visibilities, tc.want) {
				t.Fatalf("repository asked for %v, want %v", repo.visibilities, tc.want)
			}
			if len(result.Items) != 1 || result.NextCursor != "next-page" {
				t.Fatalf("got %d items and cursor %q, want the repository page unchanged", len(result.Items), result.NextCursor)
			}
		})
	}
}
