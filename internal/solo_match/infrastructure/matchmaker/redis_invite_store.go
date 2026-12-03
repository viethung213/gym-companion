package matchmaker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
)

const (
	invitePrefix       = "solo_match:invite:"
	inviteByUserPrefix = "solo_match:invite_by_user:"
	inviteRatePrefix   = "solo_match:invite_rate:"
	inviteEventPrefix  = "solo_match:events:invite:"
	inviteResultPrefix = "solo_match:invite_result:"
	inviteRetention    = 10 * time.Minute
)

const createInviteScript = `
local current = redis.call('GET', KEYS[2])
if current and ARGV[8] == '0' then
  local fields = redis.call('HMGET', ARGV[9] .. current, 'invitee_id', 'created_at', 'expires_at')
  if fields[2] then
    if (fields[1] or '') ~= ARGV[2] then return {'RECIPIENT_CHANGED'} end
    return {'REUSED', current, fields[1] or '', fields[2], fields[3]}
  end
end
if redis.call('EXISTS', KEYS[1], KEYS[3]) > 0 then return {'COLLISION'} end
if tonumber(redis.call('GET', KEYS[4]) or '0') >= 10 then return {'LIMIT'} end
if redis.call('INCR', KEYS[4]) == 1 then redis.call('PEXPIRE', KEYS[4], 3600000) end
local replaced = ''
if current and redis.call('DEL', ARGV[9] .. current) == 1 then
  local resultKey = ARGV[10] .. current
  if redis.call('HGET', resultKey, 'status') == ARGV[11] then
    redis.call('HSET', resultKey, 'status', ARGV[12])
  end
  replaced = current
end
redis.call('HSET', KEYS[1],
  'inviter_id', ARGV[1], 'invitee_id', ARGV[2],
  'created_at', ARGV[3], 'expires_at', ARGV[4])
redis.call('PEXPIRE', KEYS[1], ARGV[5])
redis.call('SET', KEYS[2], ARGV[6], 'PX', ARGV[5])
redis.call('HSET', KEYS[3], 'inviter_id', ARGV[1], 'expires_at', ARGV[4], 'status', ARGV[11])
redis.call('PEXPIRE', KEYS[3], ARGV[7])
return {'CREATED', replaced}
`

const claimInviteScript = `
local h = redis.call('HGETALL', KEYS[1])
if #h == 0 or redis.call('GET', KEYS[2]) ~= ARGV[2] then return {'NOT_FOUND'} end
local f = {}
for i = 1, #h, 2 do f[h[i]] = h[i + 1] end
if f['inviter_id'] ~= ARGV[3] then return {'NOT_FOUND'} end
if f['inviter_id'] == ARGV[1] then return {'SELF'} end
if redis.call('HGET', KEYS[3], 'status') ~= ARGV[5] then return {'NOT_FOUND'} end
redis.call('HSET', KEYS[3], 'status', ARGV[6], 'acceptor_id', ARGV[1], 'match_id', ARGV[4])
redis.call('DEL', KEYS[1], KEYS[2])
return {'OK', f['inviter_id'], f['invitee_id'] or '', f['created_at'], f['expires_at']}`

const cancelInviteScript = `
if redis.call('GET', KEYS[2]) ~= ARGV[1]
  or redis.call('HGET', KEYS[1], 'inviter_id') ~= ARGV[2]
  or redis.call('HGET', KEYS[3], 'status') ~= ARGV[3] then return 0 end
redis.call('HSET', KEYS[3], 'status', ARGV[4])
redis.call('DEL', KEYS[1], KEYS[2])
return 1`

const finishInviteScript = `
if redis.call('HGET', KEYS[1], 'status') ~= ARGV[3]
  or redis.call('HGET', KEYS[1], 'match_id') ~= ARGV[1] then return 0 end
redis.call('HSET', KEYS[1], 'status', ARGV[2])
return 1
`

// RedisInviteStore keeps invites in Redis with a TTL, so an invite outlives any connection.
type RedisInviteStore struct {
	client       *redis.Client
	createScript *redis.Script
	claimScript  *redis.Script
	cancelScript *redis.Script
	finishScript *redis.Script
}

var _ port.InviteStore = (*RedisInviteStore)(nil)

func NewRedisInviteStore(client *redis.Client) *RedisInviteStore {
	return &RedisInviteStore{
		client:       client,
		createScript: redis.NewScript(createInviteScript),
		claimScript:  redis.NewScript(claimInviteScript),
		cancelScript: redis.NewScript(cancelInviteScript),
		finishScript: redis.NewScript(finishInviteScript),
	}
}

func (s *RedisInviteStore) Create(
	ctx context.Context, inv *entity.Invite, force bool,
) (*entity.Invite, string, error) {
	ttl := time.Until(inv.ExpiresAt)
	if ttl < time.Millisecond {
		return nil, "", errors.New("create invite: already expired")
	}
	keys := []string{
		invitePrefix + inv.Code,
		inviteByUserPrefix + inv.InviterID,
		inviteResultPrefix + inv.Code,
		inviteRatePrefix + inv.InviterID,
	}
	result, err := s.createScript.Run(ctx, s.client, keys, inv.InviterID, inv.InviteeID,
		inv.CreatedAt.UTC().Format(time.RFC3339Nano),
		inv.ExpiresAt.UTC().Format(time.RFC3339Nano), ttl.Milliseconds(), inv.Code,
		(ttl + inviteRetention).Milliseconds(), force, invitePrefix, inviteResultPrefix,
		string(entity.InviteOpen), string(entity.InviteReplaced)).StringSlice()
	if err != nil {
		return nil, "", fmt.Errorf("create invite: %w", err)
	}
	switch result[0] {
	case "CREATED":
		return inv, result[1], nil
	case "REUSED":
		current, err := inviteFromFields(result[1], inv.InviterID, result[2], result[3], result[4])
		return current, "", err
	case "RECIPIENT_CHANGED":
		return nil, "", derror.ErrInviteRecipientChanged
	case "COLLISION":
		return nil, "", derror.ErrInviteCodeCollision
	case "LIMIT":
		return nil, "", derror.ErrInviteRateLimited
	default:
		return nil, "", fmt.Errorf("create invite: unexpected status %q", result[0])
	}
}

func (s *RedisInviteStore) Get(ctx context.Context, code string) (*entity.Invite, error) {
	fields, err := s.client.HGetAll(ctx, invitePrefix+code).Result()
	if err != nil {
		return nil, fmt.Errorf("get invite %s: %w", code, err)
	}
	if len(fields) == 0 {
		return nil, nil
	}
	return inviteFromFields(code, fields["inviter_id"], fields["invitee_id"], fields["created_at"], fields["expires_at"])
}

func (s *RedisInviteStore) OpenByInviter(ctx context.Context, inviterID string) (*entity.Invite, error) {
	code, err := s.client.Get(ctx, inviteByUserPrefix+inviterID).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get open invite of %s: %w", inviterID, err)
	}
	return s.Get(ctx, code)
}

func (s *RedisInviteStore) Result(ctx context.Context, code string) (*entity.InviteResult, error) {
	fields, err := s.client.HGetAll(ctx, inviteResultPrefix+code).Result()
	if err != nil {
		return nil, fmt.Errorf("get invite result: %w", err)
	}
	if len(fields) == 0 {
		return nil, nil
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, fields["expires_at"])
	if err != nil {
		return nil, fmt.Errorf("parse invite result expiration: %w", err)
	}
	return &entity.InviteResult{
		InviterID: fields["inviter_id"], AcceptorID: fields["acceptor_id"],
		MatchID: fields["match_id"], ExpiresAt: expiresAt,
		Status: entity.InviteOutcome(fields["status"]),
	}, nil
}

func (s *RedisInviteStore) ClaimForMatch(
	ctx context.Context,
	code, inviterID, acceptorID, matchID string,
) (*entity.Invite, error) {
	keys := []string{invitePrefix + code, inviteByUserPrefix + inviterID, inviteResultPrefix + code}
	res, err := s.claimScript.Run(ctx, s.client, keys, acceptorID, code, inviterID, matchID,
		string(entity.InviteOpen), string(entity.InviteClaimed)).StringSlice()
	if err != nil {
		return nil, fmt.Errorf("claim invite %s: %w", code, err)
	}
	switch res[0] {
	case "NOT_FOUND":
		return nil, derror.ErrInviteNotFound
	case "SELF":
		return nil, derror.ErrInviteSelf
	case "OK":
		return inviteFromFields(code, res[1], res[2], res[3], res[4])
	default:
		return nil, fmt.Errorf("claim invite: unexpected status %q", res[0])
	}
}

func (s *RedisInviteStore) Finish(
	ctx context.Context, code, matchID string, outcome entity.InviteOutcome,
) (bool, error) {
	if outcome != entity.InviteMatched && outcome != entity.InviteFailed {
		return false, fmt.Errorf("finish invite: invalid outcome %q", outcome)
	}
	key := inviteResultPrefix + code
	n, err := s.finishScript.Run(ctx, s.client, []string{key}, matchID, string(outcome), string(entity.InviteClaimed)).Int()
	if err != nil {
		return false, fmt.Errorf("finish invite: %w", err)
	}
	return n == 1, nil
}

func (s *RedisInviteStore) Cancel(ctx context.Context, code, inviterID string) (bool, error) {
	keys := []string{invitePrefix + code, inviteByUserPrefix + inviterID, inviteResultPrefix + code}
	n, err := s.cancelScript.Run(ctx, s.client, keys, code, inviterID,
		string(entity.InviteOpen), string(entity.InviteCancelled)).Int()
	if err != nil {
		return false, fmt.Errorf("cancel invite %s: %w", code, err)
	}
	return n == 1, nil
}

func (s *RedisInviteStore) PublishInviteEvent(ctx context.Context, code, payload string) error {
	if err := s.client.Publish(ctx, inviteEventPrefix+code, payload).Err(); err != nil {
		return fmt.Errorf("publish invite event %s: %w", code, err)
	}
	return nil
}

func (s *RedisInviteStore) SubscribeInvite(
	ctx context.Context, code string,
) (events <-chan string, unsubscribe func(), subscriptionErr error) {
	sub := s.client.Subscribe(ctx, inviteEventPrefix+code)
	if _, err := sub.Receive(ctx); err != nil {
		_ = sub.Close()
		return nil, nil, fmt.Errorf("subscribe invite %s: %w", code, err)
	}
	out := make(chan string, 4)
	done := make(chan struct{})
	go func() {
		defer close(out)
		ch := sub.Channel()
		for {
			select {
			case <-done:
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				select {
				case out <- msg.Payload:
				case <-done:
					return
				}
			}
		}
	}()
	closeFn := func() {
		close(done)
		_ = sub.Close()
	}
	return out, closeFn, nil
}

func inviteFromFields(code, inviterID, inviteeID, createdAt, expiresAt string) (*entity.Invite, error) {
	created, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, fmt.Errorf("invite %s created_at: %w", code, err)
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresAt)
	if err != nil {
		return nil, fmt.Errorf("invite %s expires_at: %w", code, err)
	}
	return &entity.Invite{Code: code, InviterID: inviterID, InviteeID: inviteeID, CreatedAt: created, ExpiresAt: expires}, nil
}
