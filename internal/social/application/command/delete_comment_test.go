package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

func TestDeleteCommentHandler(t *testing.T) {
	feedItemRepo := &mockFeedItemRepo{items: make(map[string]*aggregate.FeedItem)}
	p, _ := aggregate.NewPostItem("f-1", "u-author", "Test post", nil, vo.VisibilityPublic, 0, 1, time.Time{}, time.Time{})
	_ = feedItemRepo.Create(context.Background(), p)

	interactionRepo := &mockInteractionRepo{
		reactions: make(map[string]*entity.Reaction),
		comments:  make(map[string]*entity.Comment),
	}
	c, _ := entity.NewComment("c-1", "u-commenter", "f-1", nil, "Great!", time.Time{}, time.Time{})
	interactionRepo.comments["c-1"] = c

	tx := &mockTxManager{}
	handler := NewDeleteCommentHandler(interactionRepo, feedItemRepo, tx)

	// 1. Stranger tries to delete -> ErrUnauthorized
	err := handler.Handle(context.Background(), DeleteCommentCommand{
		CommentID: "c-1",
		UserID:    "u-stranger",
	})
	if !errors.Is(err, derror.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}

	// 2. Post owner deletes comment -> Allowed!
	err = handler.Handle(context.Background(), DeleteCommentCommand{
		CommentID: "c-1",
		UserID:    "u-author",
	})
	if err != nil {
		t.Fatalf("expected post owner deletion to succeed, got %v", err)
	}
	if p.CommentCount() != 0 {
		t.Errorf("expected comment count 0, got %d", p.CommentCount())
	}

	// 3. Deleting non-existent comment -> ErrCommentNotFound
	err = handler.Handle(context.Background(), DeleteCommentCommand{
		CommentID: "c-1",
		UserID:    "u-author",
	})
	if !errors.Is(err, derror.ErrCommentNotFound) {
		t.Errorf("expected ErrCommentNotFound, got %v", err)
	}

	// 4. Validation: empty comment id
	err = handler.Handle(context.Background(), DeleteCommentCommand{
		CommentID: "",
		UserID:    "u-author",
	})
	if !errors.Is(err, derror.ErrCommentNotFound) {
		t.Errorf("expected ErrCommentNotFound on empty comment id, got %v", err)
	}

	// 5. Validation: empty user id
	err = handler.Handle(context.Background(), DeleteCommentCommand{
		CommentID: "c-valid",
		UserID:    "",
	})
	if !errors.Is(err, derror.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized on empty user id, got %v", err)
	}
}

func TestDeleteCommentHandler_ParentWithRepliesDecrementsSubtreeCount(t *testing.T) {
	feedItemRepo := &mockFeedItemRepo{items: make(map[string]*aggregate.FeedItem)}
	post, _ := aggregate.NewPostItem("f-1", "u-author", "Test post", nil, vo.VisibilityPublic, 0, 5, time.Time{}, time.Time{})
	_ = feedItemRepo.Create(context.Background(), post)

	interactionRepo := &mockInteractionRepo{
		reactions: make(map[string]*entity.Reaction),
		comments:  make(map[string]*entity.Comment),
	}

	parentID := "c-parent"
	reply1ID := "c-reply-1"
	parent, _ := entity.NewComment(parentID, "u-commenter", "f-1", nil, "Parent", time.Time{}, time.Time{})
	reply1, _ := entity.NewComment(reply1ID, "u-replier-1", "f-1", &parentID, "Reply 1", time.Time{}, time.Time{})
	reply2, _ := entity.NewComment("c-reply-2", "u-replier-2", "f-1", &parentID, "Reply 2", time.Time{}, time.Time{})
	nestedReply, _ := entity.NewComment("c-nested", "u-replier-3", "f-1", &reply1ID, "Nested reply", time.Time{}, time.Time{})
	otherComment, _ := entity.NewComment("c-other", "u-other", "f-1", nil, "Other", time.Time{}, time.Time{})

	for _, c := range []*entity.Comment{parent, reply1, reply2, nestedReply, otherComment} {
		interactionRepo.comments[c.ID()] = c
	}

	handler := NewDeleteCommentHandler(interactionRepo, feedItemRepo, &mockTxManager{})

	err := handler.Handle(context.Background(), DeleteCommentCommand{
		CommentID: parentID,
		UserID:    "u-commenter",
	})
	if err != nil {
		t.Fatalf("Handle() unexpected error = %v", err)
	}
	if got, want := post.CommentCount(), int32(1); got != want {
		t.Errorf("post.CommentCount() = %d, want %d", got, want)
	}
	if got, want := len(interactionRepo.comments), 1; got != want {
		t.Errorf("remaining comments = %d, want %d", got, want)
	}
	if _, ok := interactionRepo.comments["c-other"]; !ok {
		t.Error("expected unrelated comment c-other to remain")
	}
}
