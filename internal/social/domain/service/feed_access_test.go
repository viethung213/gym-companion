package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/service"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type followStub struct {
	repository.FollowRepository
	fans  map[string]bool
	err   error
	calls int
}

func (f *followStub) IsFollowing(_ context.Context, followerID, _ string) (bool, error) {
	f.calls++
	return f.fans[followerID], f.err
}

type feedStub struct {
	repository.FeedItemRepository
	item *aggregate.FeedItem
	err  error
}

func (f feedStub) GetByID(context.Context, string) (*aggregate.FeedItem, error) { return f.item, f.err }

func TestFeedAccessLoad(t *testing.T) {
	private, err := aggregate.NewPostItem("post", "author", "caption", nil, vo.VisibilityPrivate, 0, 0, time.Now(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Run("author loads a private post", func(t *testing.T) {
		got, err := service.NewFeedAccess(feedStub{item: private}, &followStub{}).Load(context.Background(), "author", "post")
		if err != nil || got != private {
			t.Fatalf("got %v, %v; want the post", got, err)
		}
	})
	t.Run("stranger gets not found", func(t *testing.T) {
		got, err := service.NewFeedAccess(feedStub{item: private}, &followStub{}).Load(context.Background(), "stranger", "post")
		if got != nil || !errors.Is(err, derror.ErrPostNotFound) {
			t.Fatalf("got %v, %v; want not found", got, err)
		}
	})
	t.Run("read failure is not hidden as not found", func(t *testing.T) {
		_, err := service.NewFeedAccess(feedStub{err: errors.New("db down")}, &followStub{}).Load(context.Background(), "author", "post")
		if err == nil || errors.Is(err, derror.ErrPostNotFound) {
			t.Fatalf("got %v, want the read error", err)
		}
	})
}

func TestFeedAccessCheck(t *testing.T) {
	post := func(t *testing.T, visibility vo.Visibility) *aggregate.FeedItem {
		t.Helper()
		item, err := aggregate.NewPostItem("post", "author", "caption", nil, visibility, 0, 0, time.Now(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	tests := []struct {
		name       string
		viewer     string
		visibility vo.Visibility
		wantErr    error
		wantCalls  int
	}{
		{name: "author sees a private post", viewer: "author", visibility: vo.VisibilityPrivate},
		{name: "stranger cannot see a private post", viewer: "stranger", visibility: vo.VisibilityPrivate, wantErr: derror.ErrPostNotFound},
		{name: "follower sees a followers-only post", viewer: "fan", visibility: vo.VisibilityFollowersOnly, wantCalls: 1},
		{name: "stranger cannot see a followers-only post", viewer: "stranger", visibility: vo.VisibilityFollowersOnly, wantErr: derror.ErrPostNotFound, wantCalls: 1},
		{name: "anonymous viewer sees a public post", visibility: vo.VisibilityPublic},
		{name: "anonymous viewer cannot see a followers-only post", visibility: vo.VisibilityFollowersOnly, wantErr: derror.ErrPostNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			follows := &followStub{fans: map[string]bool{"fan": true}}
			err := service.NewFeedAccess(feedStub{}, follows).Check(context.Background(), tt.viewer, post(t, tt.visibility))
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("got %v, want %v", err, tt.wantErr)
			}
			if follows.calls != tt.wantCalls {
				t.Fatalf("follow lookups = %d, want %d", follows.calls, tt.wantCalls)
			}
		})
	}
	t.Run("missing post is not found", func(t *testing.T) {
		if err := service.NewFeedAccess(feedStub{}, &followStub{}).Check(context.Background(), "fan", nil); !errors.Is(err, derror.ErrPostNotFound) {
			t.Fatalf("got %v, want not found", err)
		}
	})
	t.Run("follow lookup failure is not hidden as not found", func(t *testing.T) {
		follows := &followStub{err: errors.New("follow storage unavailable")}
		err := service.NewFeedAccess(feedStub{}, follows).Check(context.Background(), "fan", post(t, vo.VisibilityFollowersOnly))
		if err == nil || errors.Is(err, derror.ErrPostNotFound) {
			t.Fatalf("got %v, want the storage error", err)
		}
	})
}
