package command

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

func hiddenPostFixture(t *testing.T) (*mockFeedItemRepo, *mockInteractionRepo, *service.FeedAccess) {
	t.Helper()
	feedItemRepo := &mockFeedItemRepo{items: make(map[string]*aggregate.FeedItem)}
	post, err := aggregate.NewPostItem("f-hidden", "u-author", "private", nil, vo.VisibilityPrivate, 0, 0, time.Now(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_ = feedItemRepo.Create(context.Background(), post)
	interactionRepo := &mockInteractionRepo{reactions: make(map[string]*entity.Reaction), comments: make(map[string]*entity.Comment)}
	return feedItemRepo, interactionRepo, service.NewFeedAccess(feedItemRepo, &mockFollowRepo{follows: map[string]*aggregate.Follow{}})
}

func TestReactTargetHandler_HiddenPostWritesNothing(t *testing.T) {
	feedItemRepo, interactionRepo, access := hiddenPostFixture(t)
	pub := &mockEventPublisher{}
	handler := NewReactTargetHandler(interactionRepo, feedItemRepo, access, &mockUserSnapshotRepo{}, pub, &mockTxManager{})
	_, err := handler.Handle(context.Background(), ReactTargetCommand{UserID: "u-viewer", FeedItemID: "f-hidden", ReactionType: "LIKE"})
	if !errors.Is(err, derror.ErrPostNotFound) || len(interactionRepo.reactions) != 0 || len(pub.published) != 0 {
		t.Fatalf("got %v, %d reactions, %d events; want not found without writes", err, len(interactionRepo.reactions), len(pub.published))
	}
}

func TestAddCommentHandler_HiddenPostWritesNothing(t *testing.T) {
	feedItemRepo, interactionRepo, access := hiddenPostFixture(t)
	pub := &mockEventPublisher{}
	handler := NewAddCommentHandler(interactionRepo, feedItemRepo, access, &mockUserSnapshotRepo{}, pub, &mockTxManager{})
	_, err := handler.Handle(context.Background(), AddCommentCommand{UserID: "u-viewer", FeedItemID: "f-hidden", Content: "hi"})
	if !errors.Is(err, derror.ErrPostNotFound) || len(interactionRepo.comments) != 0 || len(pub.published) != 0 {
		t.Fatalf("got %v, %d comments, %d events; want not found without writes", err, len(interactionRepo.comments), len(pub.published))
	}
}

func publicAccess(feedItemRepo *mockFeedItemRepo) *service.FeedAccess {
	return service.NewFeedAccess(feedItemRepo, &mockFollowRepo{follows: map[string]*aggregate.Follow{}})
}
