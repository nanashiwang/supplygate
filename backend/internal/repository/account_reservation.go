package repository

import (
	"context"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

// Share the legacy counter's hash slot so single-account admission still works
// on Redis Cluster. Each reservation expires independently, even under traffic.
func accountReservationKey(id int64) string {
	return "wait:reserved:{" + accountWaitKey(id) + "}"
}

// KEYS contains (slots, legacy waiting count, reserved waits) per account.
// ARGV contains request ID, slot/wait TTLs, then (rank, limit, factor, queue limit).
// A lower rank wins, then the exact load ratio, then input order. Always use
// available capacity before queuing. A replay returns the same reservation.
var reserveAccountScript = redis.NewScript(`
	local id, ttl, waitTTL = ARGV[1], tonumber(ARGV[2]), tonumber(ARGV[3])
	local now = tonumber(redis.call('TIME')[1])
	local cutoff = now - ttl
	local runningSince, waitingUntil = '(' .. cutoff, '(' .. now
	local best, kind, rank, load, factor = 0, 0, 0, 0, 1
	for i = 1, #KEYS/3 do
		local k, a = (i-1)*3, (i-1)*4 + 3
		local slots, counter, queue = KEYS[k+1], KEYS[k+2], KEYS[k+3]
		local r, limit = tonumber(ARGV[a+1]), tonumber(ARGV[a+2])
		local f, maxWait = tonumber(ARGV[a+3]), tonumber(ARGV[a+4])
		local active = redis.call('ZCOUNT', slots, runningSince, '+inf')
		local reserved = redis.call('ZCOUNT', queue, waitingUntil, '+inf')
		if active > 0 and tonumber(redis.call('ZSCORE', slots, id) or 0) > cutoff then
			return {i, 2}
		end
		if reserved > 0 and tonumber(redis.call('ZSCORE', queue, id) or 0) > now then
			return {i, 1}
		end
		local waiting = reserved + tonumber(redis.call('GET', counter) or 0)
		local total = active + waiting
		-- 2 = free slot, 1 = queue space, 0 = full (normal overload handling).
		local state = 0
		if limit <= 0 or active < limit then state = 2
		elseif waiting < maxWait then state = 1 end
		if (state > 0 or maxWait > 0) and
			(best == 0 or state > kind or (state == kind and
			(r < rank or (r == rank and total * factor < load * f)))) then
			best, kind, rank, load, factor = i, state, r, total, f
		end
	end
	if kind == 2 then
		local slots = KEYS[best*3-2]
		redis.call('ZREMRANGEBYSCORE', slots, '-inf', cutoff)
		redis.call('ZADD', slots, now, id)
		redis.call('EXPIRE', slots, ttl)
	elseif kind == 1 then
		local queue = KEYS[best*3]
		redis.call('ZREMRANGEBYSCORE', queue, '-inf', now)
		redis.call('ZADD', queue, now+waitTTL, id)
		redis.call('EXPIRE', queue, waitTTL)
	end
	return {best, kind}
`)

func (c *concurrencyCache) ReserveAccount(ctx context.Context, candidates []service.AccountScheduleCandidate, requestID string) (*service.AccountReservation, error) {
	keys := make([]string, 0, 3*len(candidates))
	args := make([]any, 0, 3+4*len(candidates))
	args = append(args, requestID, c.slotTTLSeconds, c.waitQueueTTLSeconds)
	for _, a := range candidates {
		keys = append(keys, accountSlotKey(a.ID), accountWaitKey(a.ID), accountReservationKey(a.ID))
		args = append(args, a.Rank, a.MaxConcurrency, a.LoadFactor, a.MaxWaiting)
	}
	result, err := reserveAccountScript.Run(ctx, c.rdb, keys, args...).Int64Slice()
	if redis.HasErrorPrefix(err, "CROSSSLOT") {
		return nil, service.ErrAtomicSchedulingUnsupported
	}
	if err != nil {
		return nil, err
	}
	if len(result) != 2 || result[0] < 0 || result[0] > int64(len(candidates)) {
		return nil, fmt.Errorf("invalid account reservation result %v", result)
	}
	if result[0] == 0 {
		return nil, nil
	}
	return &service.AccountReservation{Index: int(result[0]) - 1, Acquired: result[1] == 2, Queued: result[1] == 1}, nil
}

func (c *concurrencyCache) ReleaseAccountWait(ctx context.Context, accountID int64, requestID string) error {
	return c.rdb.ZRem(ctx, accountReservationKey(accountID), requestID).Err()
}
