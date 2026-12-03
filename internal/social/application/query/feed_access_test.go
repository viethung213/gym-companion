package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/service"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

func TestListInteractionsRespectPostVisibility(t *testing.T) {
	post := func(id string, visibility vo.Visibility) *aggregate.FeedItem {
		item, err := aggregate.NewPostItem(id, "u-author", "caption", nil, visibility, 0, 0, time.Now(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	feedItemRepo := &queryMockFeedItemRepo{items: []*aggregate.FeedItem{post("public", vo.VisibilityPublic), post("followers", vo.VisibilityFollowersOnly)}}
	access := service.NewFeedAccess(feedItemRepo, &queryMockFollowRepo{})
	comments := NewListCommentsHandler(&queryMockInteractionRepo{}, access, &mockUserSnapshotRepo{})
	reactions := NewListReactionsHandler(&queryMockInteractionRepo{}, access, &mockUserSnapshotRepo{})

	t.Run("anonymous viewer lists comments of a public post", func(t *testing.T) {
		if _, err := comments.Handle(context.Background(), ListCommentsQuery{FeedItemID: "public"}); err != nil {
			t.Fatalf("got %v, want comments", err)
		}
	})
	t.Run("anonymous viewer cannot list comments of a followers-only post", func(t *testing.T) {
		if _, err := comments.Handle(context.Background(), ListCommentsQuery{FeedItemID: "followers"}); !errors.Is(err, derror.ErrPostNotFound) {
			t.Fatalf("got %v, want not found", err)
		}
	})
	t.Run("follower lists reactions of a followers-only post", func(t *testing.T) {
		if _, err := reactions.Handle(context.Background(), ListReactionsQuery{FeedItemID: "followers", ViewerID: "u-fan"}); err != nil {
			t.Fatalf("got %v, want reactions", err)
		}
	})
	t.Run("anonymous viewer cannot list reactions of a followers-only post", func(t *testing.T) {
		if _, err := reactions.Handle(context.Background(), ListReactionsQuery{FeedItemID: "followers"}); !errors.Is(err, derror.ErrPostNotFound) {
			t.Fatalf("got %v, want not found", err)
		}
	})
}

func publicPostAccess(t *testing.T, id string) *service.FeedAccess {
	t.Helper()
	post, err := aggregate.NewPostItem(id, "u-author", "caption", nil, vo.VisibilityPublic, 0, 0, time.Now(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return service.NewFeedAccess(&queryMockFeedItemRepo{items: []*aggregate.FeedItem{post}}, &queryMockFollowRepo{})
}
