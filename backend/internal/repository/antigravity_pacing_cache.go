package repository

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

// Antigravity 请求节奏与异常计数缓存。
//
// 键模式（使用 hash tag 保证同一账号的 key 落在同一 slot）：
//   - agv:pace:{accountID}:last            最近一次预占请求的时间戳（毫秒）
//   - agv:pace:{accountID}:m:{minute}      当前分钟请求计数
//   - agv:pace:{accountID}:d:{dayKey}      当日请求计数（dayKey 由账号时区决定）
//   - agv:anomaly:{accountID}              连续风控异常计数
const (
	antigravityPacingKeyPrefix   = "agv:pace:"
	antigravityAnomalyKeyPrefix  = "agv:anomaly:"
	antigravityPacingLastTTLMs   = int64(60_000)
	antigravityPacingMinuteTTLMs = int64(120_000)
	antigravityPacingDayTTLMs    = int64(172_800_000)
	antigravityAnomalyTTLSeconds = int64(86_400)
)

// antigravityPacingReserveScript 原子校验并预占一次请求。
// 返回 {allowed, waitMs, reason}：
//   - allowed=1 表示已占用本次请求名额并更新计数；
//   - allowed=0 时 waitMs 为建议等待毫秒数，reason 为 interval / rpm / daily。
var antigravityPacingReserveScript = redis.NewScript(`
local now = tonumber(ARGV[1])
local interval = tonumber(ARGV[2])
local maxRPM = tonumber(ARGV[3])
local maxDaily = tonumber(ARGV[4])

local last = tonumber(redis.call('GET', KEYS[1]) or '0')
if interval > 0 and last > 0 and now >= last and now - last < interval then
    return {0, interval - (now - last), 'interval'}
end

if maxRPM > 0 then
    local rpm = tonumber(redis.call('GET', KEYS[2]) or '0')
    if rpm >= maxRPM then
        local wait = 60000 - (now % 60000)
        return {0, wait, 'rpm'}
    end
end

if maxDaily > 0 then
    local day = tonumber(redis.call('GET', KEYS[3]) or '0')
    if day >= maxDaily then
        return {0, 0, 'daily'}
    end
end

redis.call('SET', KEYS[1], now, 'PX', ARGV[5])
local minute = redis.call('INCR', KEYS[2])
if minute == 1 then
    redis.call('PEXPIRE', KEYS[2], ARGV[6])
end
local daily = redis.call('INCR', KEYS[3])
if daily == 1 then
    redis.call('PEXPIRE', KEYS[3], ARGV[7])
end
return {1, 0, 'ok'}
`)

var antigravityConcurrencyAcquireScript = redis.NewScript(`
local now = tonumber(ARGV[1])
local ttl = tonumber(ARGV[2])
local token = ARGV[3]
local max = tonumber(ARGV[4])
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now)
local count = redis.call('ZCARD', KEYS[1])
if count >= max then
    return 0
end
redis.call('ZADD', KEYS[1], now + ttl, token)
redis.call('PEXPIRE', KEYS[1], ttl * 2)
return 1
`)

var antigravityAnomalyIncrScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
    redis.call('EXPIRE', KEYS[1], tonumber(ARGV[1]))
end
return count
`)

type antigravityPacingCache struct {
	rdb *redis.Client
}

// NewAntigravityPacingCache 创建 Antigravity 请求节奏与异常计数缓存。
func NewAntigravityPacingCache(rdb *redis.Client) service.AntigravityPacingCache {
	return &antigravityPacingCache{rdb: rdb}
}

func antigravityPacingKeyPrefixFor(accountID int64) string {
	return antigravityPacingKeyPrefix + "{" + strconv.FormatInt(accountID, 10) + "}:"
}

// ReserveAntigravityRequest 原子校验节奏限制并预占一次请求。
func (c *antigravityPacingCache) ReserveAntigravityRequest(
	ctx context.Context,
	accountID int64,
	now time.Time,
	dayKey string,
	limits service.AntigravityPacingLimits,
) (service.AntigravityPacingReservation, error) {
	prefix := antigravityPacingKeyPrefixFor(accountID)
	keys := []string{
		prefix + "last",
		prefix + "m:" + strconv.FormatInt(now.Unix()/60, 10),
		prefix + "d:" + dayKey,
	}
	raw, err := antigravityPacingReserveScript.Run(ctx, c.rdb, keys,
		now.UnixMilli(),
		limits.MinInterval.Milliseconds(),
		limits.MaxRPM,
		limits.MaxDaily,
		antigravityPacingLastTTLMs,
		antigravityPacingMinuteTTLMs,
		antigravityPacingDayTTLMs,
	).Slice()
	if err != nil {
		return service.AntigravityPacingReservation{}, fmt.Errorf("reserve antigravity pacing: %w", err)
	}
	if len(raw) < 3 {
		return service.AntigravityPacingReservation{}, fmt.Errorf("reserve antigravity pacing: unexpected script result %v", raw)
	}
	allowed := antigravityScriptInt64(raw[0]) == 1
	waitMs := antigravityScriptInt64(raw[1])
	reason, _ := raw[2].(string)
	return service.AntigravityPacingReservation{
		Allowed:    allowed,
		RetryAfter: time.Duration(waitMs) * time.Millisecond,
		Reason:     reason,
	}, nil
}

// AcquireOpenAIPacingConcurrency 跨实例获取 OpenAI 账号并发租约（有序集合 + 过期时间）。
func (c *antigravityPacingCache) AcquireOpenAIPacingConcurrency(
	ctx context.Context,
	accountID int64,
	token string,
	max int,
	ttl time.Duration,
) (bool, error) {
	key := antigravityPacingKeyPrefixFor(accountID) + "conc"
	nowMs := time.Now().UnixMilli()
	raw, err := antigravityConcurrencyAcquireScript.Run(ctx, c.rdb, []string{key},
		nowMs,
		ttl.Milliseconds(),
		token,
		max,
	).Int64()
	if err != nil {
		return false, fmt.Errorf("acquire openai pacing concurrency: %w", err)
	}
	return raw == 1, nil
}

// ReleaseOpenAIPacingConcurrency 释放 OpenAI 账号并发租约。
func (c *antigravityPacingCache) ReleaseOpenAIPacingConcurrency(ctx context.Context, accountID int64, token string) error {
	key := antigravityPacingKeyPrefixFor(accountID) + "conc"
	if err := c.rdb.ZRem(ctx, key, token).Err(); err != nil {
		return fmt.Errorf("release openai pacing concurrency: %w", err)
	}
	return nil
}

// IncrementAntigravityAnomaly 递增账号连续风控异常计数并返回当前值。
func (c *antigravityPacingCache) IncrementAntigravityAnomaly(ctx context.Context, accountID int64) (int64, error) {
	key := antigravityAnomalyKeyPrefix + strconv.FormatInt(accountID, 10)
	count, err := antigravityAnomalyIncrScript.Run(ctx, c.rdb, []string{key}, antigravityAnomalyTTLSeconds).Int64()
	if err != nil {
		return 0, fmt.Errorf("increment antigravity anomaly count: %w", err)
	}
	return count, nil
}

// ResetAntigravityAnomaly 清零账号连续风控异常计数。
func (c *antigravityPacingCache) ResetAntigravityAnomaly(ctx context.Context, accountID int64) error {
	key := antigravityAnomalyKeyPrefix + strconv.FormatInt(accountID, 10)
	return c.rdb.Del(ctx, key).Err()
}

func antigravityScriptInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case string:
		parsed, _ := strconv.ParseInt(n, 10, 64)
		return parsed
	case []byte:
		parsed, _ := strconv.ParseInt(string(n), 10, 64)
		return parsed
	default:
		return 0
	}
}
