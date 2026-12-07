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
	keyReactionFlushQueue    = "social:reaction:flush_queue"
	keyReactionPendingPrefix = "social:reaction:pending:"
	keyReactionPendingData   = "social:reaction:pending:%s:%s"
	visibilityLockDuration   = 30 * time.Second
)

// ReactionDebounceBuffer implements port.ReactionDebounceBuffer using Redis ZSET and Key-Value.
type ReactionDebounceBuffer struct {
	client    *redis.Client
	popScript *redis.Script
	ackScript *redis.Script
}

var _ port.ReactionDebounceBuffer = (*ReactionDebounceBuffer)(nil)

// NewReactionDebounceBuffer creates a new ReactionDebounceBuffer.
func NewReactionDebounceBuffer(client *redis.Client) *ReactionDebounceBuffer {
	return &ReactionDebounceBuffer{
		client:    client,
		popScript: redis.NewScript(scriptPopMaturedDebounce),
		ackScript: redis.NewScript(scriptAckDebounce),
	}
}

// BufferReaction stores the target reaction state with a fresh version token
// and updates the flush deadline in the ZSET.
func (b *ReactionDebounceBuffer) BufferReaction(
	ctx context.Context,
	userID, feedItemID, reactionType string,
	holdDuration, ttl time.Duration,
) error {
	if b.client == nil {
		return errors.New("redis client is nil")
	}

	member := userID + ":" + feedItemID
	dataKey := fmt.Sprintf(keyReactionPendingData, userID, feedItemID)
	deadline := time.Now().Add(holdDuration).UnixMilli()
	payload := encodePendingValue(uuid.NewString(), reactionType)

	pipe := b.client.TxPipeline()
	pipe.Set(ctx, dataKey, payload, ttl)
	pipe.ZAdd(ctx, keyReactionFlushQueue, redis.Z{
		Score:  float64(deadline),
		Member: member,
	})

	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("buffer reaction in redis: %w", err)
	}

	return nil
}

// GetPendingReaction retrieves the in-flight reaction from Redis if present.
func (b *ReactionDebounceBuffer) GetPendingReaction(
	ctx context.Context,
	userID, feedItemID string,
) (reactionType string, exists bool, err error) {
	if b.client == nil {
		return "", false, nil
	}

	dataKey := fmt.Sprintf(keyReactionPendingData, userID, feedItemID)
	raw, err := b.client.Get(ctx, dataKey).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get pending reaction: %w", err)
	}

	_, val, ok := decodePendingValue(raw)
	if !ok {
		return "", false, nil
	}
	return val, true, nil
}

// PopMaturedReactions atomically claims matured reaction tasks and reads their
// versioned payloads via Lua script in a single roundtrip.
func (b *ReactionDebounceBuffer) PopMaturedReactions(
	ctx context.Context,
	now time.Time,
	limit int,
) ([]port.ReactionFlushTask, error) {
	if b.client == nil || b.popScript == nil {
		return nil, nil
	}

	maxScore := strconv.FormatInt(now.UnixMilli(), 10)
	lockScore := strconv.FormatInt(now.Add(visibilityLockDuration).UnixMilli(), 10)

	rawResult, err := b.popScript.Run(
		ctx,
		b.client,
		[]string{keyReactionFlushQueue},
		keyReactionPendingPrefix,
		maxScore,
		lockScore,
		limit,
	).Result()
	if err != nil {
		return nil, fmt.Errorf("atomic claim matured reaction tasks: %w", err)
	}

	rawSlice, ok := rawResult.([]interface{})
	if !ok || len(rawSlice) < 2 {
		return nil, nil
	}

	tasks := make([]port.ReactionFlushTask, 0, len(rawSlice)/2)
	for i := 0; i+1 < len(rawSlice); i += 2 {
		member, okMember := rawSlice[i].(string)
		rawVal, okVal := rawSlice[i+1].(string)
		if !okMember || !okVal {
			continue
		}

		parts := strings.SplitN(member, ":", 2)
		if len(parts) != 2 {
			_ = b.client.ZRem(ctx, keyReactionFlushQueue, member).Err()
			continue
		}

		token, reactionType, okDecode := decodePendingValue(rawVal)
		if !okDecode {
			continue
		}
		tasks = append(tasks, port.ReactionFlushTask{
			UserID:       parts[0],
			FeedItemID:   parts[1],
			ReactionType: reactionType,
			Token:        token,
		})
	}

	return tasks, nil
}

// AckReaction conditionally removes the task from the ZSET queue and deletes its
// pending state only if the stored version token still matches.
func (b *ReactionDebounceBuffer) AckReaction(
	ctx context.Context,
	userID, feedItemID, token string,
) error {
	if b.client == nil || b.ackScript == nil {
		return nil
	}

	member := userID + ":" + feedItemID
	dataKey := fmt.Sprintf(keyReactionPendingData, userID, feedItemID)

	if err := b.ackScript.Run(
		ctx,
		b.client,
		[]string{keyReactionFlushQueue, dataKey},
		member,
		token,
	).Err(); err != nil {
		return fmt.Errorf("ack reaction debounce: %w", err)
	}

	return nil
}
