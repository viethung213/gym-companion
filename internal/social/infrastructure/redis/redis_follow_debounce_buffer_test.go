package redis_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/infrastructure/redis"
)

func TestFollowDebounceBuffer_Lifecycle(t *testing.T) {
	client, cleanup := setupTestRedis(t)
	defer cleanup()

	buf := redis.NewFollowDebounceBuffer(client)
	ctx := context.Background()

	// 1. Initially no pending follow
	isFollowing, exists, err := buf.GetPendingFollow(ctx, "u-follower", "u-following")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exists || isFollowing {
		t.Errorf("got exists=%v, isFollowing=%v, want false, false", exists, isFollowing)
	}

	// 2. Buffer follow (true)
	if err := buf.BufferFollow(ctx, "u-follower", "u-following", true, 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer follow failed: %v", err)
	}

	// 3. Immediately query pending
	isFollowing, exists, err = buf.GetPendingFollow(ctx, "u-follower", "u-following")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !exists || !isFollowing {
		t.Errorf("got exists=%v, isFollowing=%v, want true, true", exists, isFollowing)
	}

	// 4. Update follow to unfollow (false) before deadline expires
	if err := buf.BufferFollow(ctx, "u-follower", "u-following", false, 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer unfollow failed: %v", err)
	}

	// 5. Query updated pending
	isFollowing, exists, err = buf.GetPendingFollow(ctx, "u-follower", "u-following")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !exists || isFollowing {
		t.Errorf("got exists=%v, isFollowing=%v, want true, false", exists, isFollowing)
	}

	// 6. Pop matured after 6s
	matured, err := buf.PopMaturedFollows(ctx, time.Now().Add(6*time.Second), 10)
	if err != nil {
		t.Fatalf("pop matured failed: %v", err)
	}
	if len(matured) != 1 || matured[0].IsFollowing != false {
		t.Fatalf("expected 1 task with IsFollowing=false, got %+v", matured)
	}
	if matured[0].Token == "" {
		t.Errorf("expected non-empty token on popped task")
	}

	// 7. Ack task with matching token
	if err := buf.AckFollow(ctx, "u-follower", "u-following", matured[0].Token); err != nil {
		t.Fatalf("ack failed: %v", err)
	}

	// 8. Verify cleaned up
	_, exists, _ = buf.GetPendingFollow(ctx, "u-follower", "u-following")
	if exists {
		t.Errorf("expected cleaned up after ack")
	}
}

func TestFollowDebounceBuffer_AckPreservesConcurrentUpdate(t *testing.T) {
	client, cleanup := setupTestRedis(t)
	defer cleanup()

	buf := redis.NewFollowDebounceBuffer(client)
	ctx := context.Background()

	// 1. User buffers Follow (true), worker pops it
	if err := buf.BufferFollow(ctx, "u-f1", "u-f2", true, 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer follow failed: %v", err)
	}
	firstPop, err := buf.PopMaturedFollows(ctx, time.Now().Add(6*time.Second), 10)
	if err != nil || len(firstPop) != 1 {
		t.Fatalf("first pop failed: tasks=%+v, err=%v", firstPop, err)
	}

	// 2. While worker is flushing Follow, user clicks Unfollow (false)
	if err := buf.BufferFollow(ctx, "u-f1", "u-f2", false, 5*time.Second, 60*time.Second); err != nil {
		t.Fatalf("buffer unfollow failed: %v", err)
	}

	// 3. Worker finishes flushing Follow and calls Ack with stale token
	if err := buf.AckFollow(ctx, "u-f1", "u-f2", firstPop[0].Token); err != nil {
		t.Fatalf("stale ack failed: %v", err)
	}

	// 4. Unfollow (false) must still be pending in Redis
	isFollowing, exists, err := buf.GetPendingFollow(ctx, "u-f1", "u-f2")
	if err != nil {
		t.Fatalf("get pending failed: %v", err)
	}
	if !exists || isFollowing {
		t.Fatalf("got exists=%v, isFollowing=%v, want true, false", exists, isFollowing)
	}

	// 5. Next matured pop claims Unfollow with a new token and cleans up on matching Ack
	secondPop, err := buf.PopMaturedFollows(ctx, time.Now().Add(6*time.Second), 10)
	if err != nil || len(secondPop) != 1 {
		t.Fatalf("second pop failed: tasks=%+v, err=%v", secondPop, err)
	}
	if secondPop[0].IsFollowing != false {
		t.Errorf("got IsFollowing=%v, want false", secondPop[0].IsFollowing)
	}
	if secondPop[0].Token == firstPop[0].Token {
		t.Errorf("expected distinct token for updated follow, got same %q", secondPop[0].Token)
	}

	if err := buf.AckFollow(ctx, "u-f1", "u-f2", secondPop[0].Token); err != nil {
		t.Fatalf("second ack failed: %v", err)
	}
	if _, exists, _ := buf.GetPendingFollow(ctx, "u-f1", "u-f2"); exists {
		t.Errorf("expected pending follow cleaned up after matching ack")
	}
}

func TestFollowDebounceBuffer_ConcurrentWorkers_NoContention(t *testing.T) {
	client, cleanup := setupTestRedis(t)
	defer cleanup()

	buf := redis.NewFollowDebounceBuffer(client)
	ctx := context.Background()

	// Buffer 1 follow task
	if err := buf.BufferFollow(ctx, "u-f-race", "u-t-race", true, 5*time.Second, 60*time.Second); err != nil {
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
			tasks, err := buf.PopMaturedFollows(ctx, now, 10)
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
