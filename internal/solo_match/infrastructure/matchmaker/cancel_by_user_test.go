package matchmaker_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/matchmaker"
)

func TestRedisMatchmakerAdapter_CancelWithoutTicketID(t *testing.T) {
	ctx := context.Background()
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer rdb.Close()
	adapter := newTestAdapter(rdb, nil, nil, mockTestExerciseProvider{}, &mockEventPublisher{}, time.Hour, time.Hour)
	defer func() { _ = adapter.Close() }()

	for _, member := range []string{"ticket_1:alice", "ticket_2:bob"} {
		if err := rdb.ZAdd(ctx, matchmaker.RedisQueueKey, redis.Z{Score: 1, Member: member}).Err(); err != nil {
			t.Fatal(err)
		}
	}
	if err := adapter.Cancel(ctx, "", "alice"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	left, err := rdb.ZRange(ctx, matchmaker.RedisQueueKey, 0, -1).Result()
	if err != nil || !slices.Equal(left, []string{"ticket_2:bob"}) {
		t.Fatalf("queue %v, err %v, want only bob", left, err)
	}
}
