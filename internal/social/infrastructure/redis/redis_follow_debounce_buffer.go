package redis

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/social/application/port"
)

const (
	keyFollowFlushQueue          = "social:follow:flush_queue"
	keyFollowPendingPrefix       = "social:follow:pending:"
	keyFollowPendingData         = "social:follow:pending:%s:%s"
	followVisibilityLockDuration = 30 * time.Second
)

// FollowDebounceBuffer implements port.FollowDebounceBuffer using Redis ZSET and Key-Value.
type FollowDebounceBuffer struct {
	client    *redis.Client
	popScript *redis.Script
	ackScript *redis.Script
}

var _ port.FollowDebounceBuffer = (*FollowDebounceBuffer)(nil)

// NewFollowDebounceBuffer creates a new FollowDebounceBuffer.
func NewFollowDebounceBuffer(client *redis.Client) *FollowDebounceBuffer {
	return &FollowDebounceBuffer{
		client:    client,
		popScript: redis.NewScript(scriptPopMaturedDebounce),
		ackScript: redis.NewScript(scriptAckDebounce),
	}
}

// BufferFollow stores the target follow state with a fresh version token
// and updates the flush deadline in the ZSET.
func (b *FollowDebounceBuffer) BufferFollow(
	ctx context.Context,
	followerID, followingID string,
	isFollowing bool,
	holdDuration, ttl time.Duration,
) error {
	if b.client == nil {
		return errors.New("redis client is nil")
	}

	member := followerID + ":" + followingID
	dataKey := fmt.Sprintf(keyFollowPendingData, followerID, followingID)
	deadline := time.Now().Add(holdDuration).UnixMilli()

	val := "0"
	if isFollowing {
		val = "1"
	}
	payload := encodePendingValue(uuid.NewString(), val)

	pipe := b.client.TxPipeline()
	pipe.Set(ctx, dataKey, payload, ttl)
	pipe.ZAdd(ctx, keyFollowFlushQueue, redis.Z{
		Score:  float64(deadline),
		Member: member,
	})

	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("buffer follow in redis: %w", err)
	}

	return nil
}

// GetPendingFollow retrieves the in-flight follow status from Redis if present.
func (b *FollowDebounceBuffer) GetPendingFollow(
	ctx context.Context,
	followerID, followingID string,
) (isFollowing, exists bool, err error) {
	if b.client == nil {
		return false, false, nil
	}

	dataKey := fmt.Sprintf(keyFollowPendingData, followerID, followingID)
	raw, err := b.client.Get(ctx, dataKey).Result()
	if errors.Is(err, redis.Nil) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("get pending follow: %w", err)
	}

	_, val, ok := decodePendingValue(raw)
	if !ok {
		return false, false, nil
	}
	return val == "1", true, nil
}

// PopMaturedFollows atomically claims matured follow tasks and reads their
// versioned payloads via Lua script in a single roundtrip.
func (b *FollowDebounceBuffer) PopMaturedFollows(
	ctx context.Context,
	now time.Time,
	limit int,
) ([]port.FollowFlushTask, error) {
	if b.client == nil || b.popScript == nil {
		return nil, nil
	}

	maxScore := strconv.FormatInt(now.UnixMilli(), 10)
	lockScore := strconv.FormatInt(now.Add(followVisibilityLockDuration).UnixMilli(), 10)

	rawResult, err := b.popScript.Run(
		ctx,
		b.client,
		[]string{keyFollowFlushQueue},
		keyFollowPendingPrefix,
		maxScore,
		lockScore,
		limit,
	).Result()
	if err != nil {
		return nil, fmt.Errorf("atomic claim matured follow tasks: %w", err)
	}

	rawSlice, ok := rawResult.([]interface{})
	if !ok || len(rawSlice) < 2 {
		return nil, nil
	}

	tasks := make([]port.FollowFlushTask, 0, len(rawSlice)/2)
	for i := 0; i+1 < len(rawSlice); i += 2 {
		member, okMember := rawSlice[i].(string)
		rawVal, okVal := rawSlice[i+1].(string)
		if !okMember || !okVal {
			continue
		}

		parts := strings.SplitN(member, ":", 2)
		if len(parts) != 2 {
			_ = b.client.ZRem(ctx, keyFollowFlushQueue, member).Err()
			continue
		}

		token, val, okDecode := decodePendingValue(rawVal)
		if !okDecode {
			continue
		}
		tasks = append(tasks, port.FollowFlushTask{
			FollowerID:  parts[0],
			FollowingID: parts[1],
			IsFollowing: val == "1",
			Token:       token,
		})
	}

	return tasks, nil
}

// AckFollow conditionally removes the task from the ZSET queue and deletes its
// pending state only if the stored version token still matches.
func (b *FollowDebounceBuffer) AckFollow(
	ctx context.Context,
	followerID, followingID, token string,
) error {
	if b.client == nil || b.ackScript == nil {
		return nil
	}

	member := followerID + ":" + followingID
	dataKey := fmt.Sprintf(keyFollowPendingData, followerID, followingID)

	if err := b.ackScript.Run(
		ctx,
		b.client,
		[]string{keyFollowFlushQueue, dataKey},
		member,
		token,
	).Err(); err != nil {
		return fmt.Errorf("ack follow debounce: %w", err)
	}

	return nil
}
