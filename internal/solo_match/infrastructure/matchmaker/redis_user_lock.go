package matchmaker

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
)

const (
	userLockPrefix = "solo_match:user_lock:"
	userLockTTL    = 10 * time.Second
)

func acquireAllScript() *redis.Script {
	return redis.NewScript(`
for _, k in ipairs(KEYS) do
  if redis.call('EXISTS', k) == 1 then return 0 end
end
for _, k in ipairs(KEYS) do
  redis.call('SET', k, ARGV[1], 'PX', ARGV[2])
end
return 1`)
}

func releaseAllScript() *redis.Script {
	return redis.NewScript(`
for _, k in ipairs(KEYS) do
  if redis.call('GET', k) == ARGV[1] then redis.call('DEL', k) end
end
return 1`)
}

// RedisUserLock is an all-or-nothing lock over several players.
type RedisUserLock struct {
	client *redis.Client
}

var _ port.UserLock = (*RedisUserLock)(nil)

func NewRedisUserLock(client *redis.Client) *RedisUserLock {
	return &RedisUserLock{client: client}
}

func (l *RedisUserLock) Acquire(ctx context.Context, userIDs ...string) (func(), error) {
	ids := append([]string(nil), userIDs...)
	sort.Strings(ids)
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = userLockPrefix + id
	}
	token := uuid.NewString()
	ok, err := acquireAllScript().Run(ctx, l.client, keys, token, userLockTTL.Milliseconds()).Int()
	if err != nil {
		return nil, fmt.Errorf("acquire user lock: %w", err)
	}
	if ok != 1 {
		return nil, derror.ErrUserBusy
	}
	return func() {
		if rErr := releaseAllScript().Run(context.Background(), l.client, keys, token).Err(); rErr != nil {
			slog.Warn("release user lock failed", slog.Any("error", rErr))
		}
	}, nil
}
