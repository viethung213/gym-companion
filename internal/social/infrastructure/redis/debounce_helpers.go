package redis

import "strings"

const (
	debounceTokenSeparator = "|"

	// scriptPopMaturedDebounce atomically claims tasks whose score <= max_score
	// by advancing their score to lock_score (visibility timeout) and returning
	// alternating [member, raw_value] pairs. Orphaned members whose data key has
	// expired are removed from the ZSET in the same atomic step.
	scriptPopMaturedDebounce = `
local queue = KEYS[1]
local data_prefix = ARGV[1]
local max_score = ARGV[2]
local lock_score = ARGV[3]
local limit = tonumber(ARGV[4])

local members = redis.call('ZRANGEBYSCORE', queue, '-inf', max_score, 'LIMIT', 0, limit)
if #members == 0 then
    return {}
end

local results = {}
for _, member in ipairs(members) do
    local val = redis.call('GET', data_prefix .. member)
    if val == false then
        redis.call('ZREM', queue, member)
    else
        redis.call('ZADD', queue, lock_score, member)
        results[#results + 1] = member
        results[#results + 1] = val
    end
end

return results
`

	// scriptAckDebounce removes the member from the flush queue and deletes its
	// pending data key only when the stored value still carries expected_token.
	// If a newer user write overwrote the pending key with a different token,
	// both the ZSET entry and the new pending value are preserved.
	scriptAckDebounce = `
local queue = KEYS[1]
local data_key = KEYS[2]
local member = ARGV[1]
local expected_token = ARGV[2]

if expected_token == '' then
    return 0
end

local current = redis.call('GET', data_key)
if current == false then
    return 0
end

local prefix = expected_token .. '|'
if string.sub(current, 1, #prefix) ~= prefix then
    return 0
end

redis.call('ZREM', queue, member)
redis.call('DEL', data_key)
return 1
`
)

func encodePendingValue(token, value string) string {
	return token + debounceTokenSeparator + value
}

func decodePendingValue(raw string) (token, value string, ok bool) {
	token, value, ok = strings.Cut(raw, debounceTokenSeparator)
	if !ok || token == "" {
		return "", "", false
	}
	return token, value, true
}
