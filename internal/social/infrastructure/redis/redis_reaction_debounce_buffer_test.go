package redis_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/infrastructure/redis"
)

func TestReactionDebounceBuffer_Lifecycle(t *testing.T) {
	client, cleanup := setupTestRedis(t)
	defer cleanup()

	buf := redis.NewReactionDebounceBuffer(client)
	ctx := context.Background()

	// 1. Initially no pending reaction
	reaction, exists, err := buf.GetPendingReaction(ctx, "u-1", "f-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exists || reaction != "" {
		t.Errorf("got exists=%v, reaction=%q, want false, empty", exists, reaction)
	}

	// 2. Buffer reaction LIKE with 5s hold and 60s TTL
	if err := buf.BufferReaction(ctx, "u-1", "f-1", "LIKE", 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer reaction failed: %v", err)
	}

	// 3. Immediately query pending
	reaction, exists, err = buf.GetPendingReaction(ctx, "u-1", "f-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !exists || reaction != "LIKE" {
		t.Errorf("got exists=%v, reaction=%q, want true, LIKE", exists, reaction)
	}

	// 4. Pop matured with now (should be 0 matured because 5s has not elapsed)
	now := time.Now()
	matured, err := buf.PopMaturedReactions(ctx, now, 10)
	if err != nil {
		t.Fatalf("pop matured failed: %v", err)
	}
	if len(matured) != 0 {
		t.Errorf("expected 0 matured tasks before 5s, got %d", len(matured))
	}

	// 5. Pop matured with now + 6s (task should be matured)
	maturedFuture, err := buf.PopMaturedReactions(ctx, now.Add(6*time.Second), 10)
	if err != nil {
		t.Fatalf("pop matured future failed: %v", err)
	}
	if len(maturedFuture) != 1 {
		t.Fatalf("expected 1 matured task, got %d", len(maturedFuture))
	}
	if maturedFuture[0].UserID != "u-1" || maturedFuture[0].FeedItemID != "f-1" || maturedFuture[0].ReactionType != "LIKE" {
		t.Errorf("unexpected task payload: %+v", maturedFuture[0])
	}
	if maturedFuture[0].Token == "" {
		t.Errorf("expected non-empty token on popped task")
	}

	// 6. Ack task with matching token
	if err := buf.AckReaction(ctx, "u-1", "f-1", maturedFuture[0].Token); err != nil {
		t.Fatalf("ack failed: %v", err)
	}

	// 7. Verify cleaned up
	reaction, exists, err = buf.GetPendingReaction(ctx, "u-1", "f-1")
	if err != nil || exists || reaction != "" {
		t.Errorf("expected clean state after ack, got reaction=%q, exists=%v, err=%v", reaction, exists, err)
	}
}

func TestReactionDebounceBuffer_AckPreservesConcurrentUpdate(t *testing.T) {
	client, cleanup := setupTestRedis(t)
	defer cleanup()

	buf := redis.NewReactionDebounceBuffer(client)
	ctx := context.Background()

	// 1. User buffers LIKE and worker pops it
	if err := buf.BufferReaction(ctx, "u-1", "f-1", "LIKE", 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer LIKE failed: %v", err)
	}
	firstPop, err := buf.PopMaturedReactions(ctx, time.Now().Add(6*time.Second), 10)
	if err != nil || len(firstPop) != 1 {
		t.Fatalf("first pop failed: tasks=%+v, err=%v", firstPop, err)
	}

	// 2. While worker is flushing LIKE, user changes reaction to FIRE
	if err := buf.BufferReaction(ctx, "u-1", "f-1", "FIRE", 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer FIRE failed: %v", err)
	}

	// 3. Worker finishes flushing LIKE and calls Ack with stale token
	if err := buf.AckReaction(ctx, "u-1", "f-1", firstPop[0].Token); err != nil {
		t.Fatalf("stale ack failed: %v", err)
	}

	// 4. FIRE must still be pending in Redis (no lost update)
	reaction, exists, err := buf.GetPendingReaction(ctx, "u-1", "f-1")
	if err != nil {
		t.Fatalf("get pending failed: %v", err)
	}
	if !exists || reaction != "FIRE" {
		t.Fatalf("got exists=%v, reaction=%q, want true, FIRE", exists, reaction)
	}

	// 5. Next matured pop must claim FIRE with a new token and clean up on matching Ack
	secondPop, err := buf.PopMaturedReactions(ctx, time.Now().Add(6*time.Second), 10)
	if err != nil || len(secondPop) != 1 {
		t.Fatalf("second pop failed: tasks=%+v, err=%v", secondPop, err)
	}
	if secondPop[0].ReactionType != "FIRE" {
		t.Errorf("got reaction %q, want FIRE", secondPop[0].ReactionType)
	}
	if secondPop[0].Token == firstPop[0].Token {
		t.Errorf("expected distinct token for updated reaction, got same %q", secondPop[0].Token)
	}

	if err := buf.AckReaction(ctx, "u-1", "f-1", secondPop[0].Token); err != nil {
		t.Fatalf("second ack failed: %v", err)
	}
	if _, exists, _ := buf.GetPendingReaction(ctx, "u-1", "f-1"); exists {
		t.Errorf("expected pending reaction cleaned up after matching ack")
	}
}

func TestReactionDebounceBuffer_AckPreventsABA(t *testing.T) {
	client, cleanup := setupTestRedis(t)
	defer cleanup()

	buf := redis.NewReactionDebounceBuffer(client)
	ctx := context.Background()

	// 1. User buffers LIKE, worker pops it
	if err := buf.BufferReaction(ctx, "u-aba", "f-aba", "LIKE", 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer LIKE failed: %v", err)
	}
	popped, err := buf.PopMaturedReactions(ctx, time.Now().Add(6*time.Second), 10)
	if err != nil || len(popped) != 1 {
		t.Fatalf("pop failed: tasks=%+v, err=%v", popped, err)
	}

	// 2. User toggles OFF then back to LIKE (same value, new token)
	if err := buf.BufferReaction(ctx, "u-aba", "f-aba", "", 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer toggle off failed: %v", err)
	}
	if err := buf.BufferReaction(ctx, "u-aba", "f-aba", "LIKE", 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer LIKE again failed: %v", err)
	}

	// 3. Stale Ack from first pop must NOT delete the newer LIKE entry
	if err := buf.AckReaction(ctx, "u-aba", "f-aba", popped[0].Token); err != nil {
		t.Fatalf("stale ack failed: %v", err)
	}
	reaction, exists, err := buf.GetPendingReaction(ctx, "u-aba", "f-aba")
	if err != nil || !exists || reaction != "LIKE" {
		t.Fatalf("got exists=%v, reaction=%q, err=%v, want true, LIKE, nil", exists, reaction, err)
	}
}

func TestReactionDebounceBuffer_ConcurrentWorkers_NoContention(t *testing.T) {
	client, cleanup := setupTestRedis(t)
	defer cleanup()

	buf := redis.NewReactionDebounceBuffer(client)
	ctx := context.Background()

	// Buffer 1 reaction
	if err := buf.BufferReaction(ctx, "u-race", "f-race", "LIKE", 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer failed: %v", err)
	}

	// Simulate 3 backend instances competing to claim the same matured task at the same time
	numWorkers := 3
	var wg sync.WaitGroup
	var mu sync.Mutex
	totalClaimed := 0

	now := time.Now().Add(6 * time.Second)
	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tasks, err := buf.PopMaturedReactions(ctx, now, 10)
			if err != nil {
				t.Errorf("worker pop error: %v", err)
				return
			}
			mu.Lock()
			totalClaimed += len(tasks)
			mu.Unlock()
		}()
	}

	wg.Wait()

	// Exactly 1 worker must have claimed the task! The other 2 must get 0!
	if totalClaimed != 1 {
		t.Errorf("expected exactly 1 worker to claim task, got %d claimed across %d workers", totalClaimed, numWorkers)
	}
}
