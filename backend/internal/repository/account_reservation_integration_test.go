//go:build integration

package repository

import (
	"fmt"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func (s *ConcurrencyCacheSuite) TestReserveAccountBurst() {
	cache := s.cache.(service.AccountReservationCache)
	for _, tc := range []struct {
		name                             string
		limit, firstFactor, secondFactor int
		running, waiting                 [2]int
	}{
		{"idle", 100, 100, 100, [2]int{50, 50}, [2]int{}},
		{"saturated", 1, 1, 1, [2]int{1, 1}, [2]int{49, 49}},
		{"balanced_queues", 100, 100, 100, [2]int{100, 100}, [2]int{1, 1}},
		{"weighted", 100, 1, 3, [2]int{25, 75}, [2]int{}},
	} {
		s.T().Run(tc.name, func(t *testing.T) {
			// Every caller has the same tie-break order, as with an unused
			// account followed by a recently used account.
			pool := []service.AccountScheduleCandidate{
				{ID: 701, MaxConcurrency: tc.limit, LoadFactor: tc.firstFactor, MaxWaiting: 100},
				{ID: 702, MaxConcurrency: tc.limit, LoadFactor: tc.secondFactor, MaxWaiting: 100},
			}
			requests := tc.running[0] + tc.running[1] + tc.waiting[0] + tc.waiting[1]
			picks := make([]*service.AccountReservation, requests)
			errs := make([]error, requests)
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range picks {
				wg.Go(func() {
					<-start
					picks[i], errs[i] = cache.ReserveAccount(s.ctx, pool, fmt.Sprintf("burst-%d", i))
				})
			}
			close(start)
			wg.Wait()
			var running, waiting [2]int
			for i, pick := range picks {
				require.NoError(t, errs[i])
				require.NotNil(t, pick)
				require.NotEqual(t, pick.Acquired, pick.Queued)
				if pick.Acquired {
					running[pick.Index]++
				} else {
					waiting[pick.Index]++
				}
			}
			t.Logf("%d simultaneous requests: running=%v queued=%v", requests, running, waiting)
			require.Equal(t, tc.running, running)
			require.Equal(t, tc.waiting, waiting)
			read := func() map[int64]*service.AccountLoadInfo {
				loads, err := s.cache.GetAccountsLoadBatch(s.ctx, []service.AccountWithConcurrency{{ID: 701, MaxConcurrency: tc.firstFactor}, {ID: 702, MaxConcurrency: tc.secondFactor}})
				require.NoError(t, err)
				return loads
			}
			loads := read()
			for i, a := range pool {
				require.Equal(t, running[i], loads[a.ID].CurrentConcurrency)
				require.Equal(t, waiting[i], loads[a.ID].WaitingCount)
			}
			for i, pick := range picks {
				id := pool[pick.Index].ID
				requestID := fmt.Sprintf("burst-%d", i)
				if pick.Acquired {
					require.NoError(t, s.cache.ReleaseAccountSlot(s.ctx, id, requestID))
				} else {
					require.NoError(t, cache.ReleaseAccountWait(s.ctx, id, requestID))
				}
			}
			for _, load := range read() {
				require.Zero(t, load.CurrentConcurrency)
				require.Zero(t, load.WaitingCount)
			}
		})
	}
}

func (s *ConcurrencyCacheSuite) TestDefaultConcurrencyBoundary() {
	t := s.T()
	const limit = service.DefaultConcurrency
	const accountID, userID = 701, 42
	// Seed live slots in bulk so the boundary check needs no huge goroutine burst.
	now, err := s.rdb.Time(s.ctx).Result()
	require.NoError(t, err)
	slots := make([]redis.Z, limit-1)
	for i := range slots {
		slots[i] = redis.Z{Score: float64(now.Unix()), Member: fmt.Sprintf("live-%d", i)}
	}
	for _, key := range []string{accountSlotKey(accountID), userSlotKey(userID)} {
		require.NoError(t, s.rdb.ZAdd(s.ctx, key, slots...).Err())
	}

	cache := s.cache.(service.AccountReservationCache)
	pool := []service.AccountScheduleCandidate{{ID: accountID, MaxConcurrency: limit, LoadFactor: limit, MaxWaiting: 1}}
	pick, err := cache.ReserveAccount(s.ctx, pool, "last")
	require.NoError(t, err)
	require.True(t, pick.Acquired)
	pick, err = cache.ReserveAccount(s.ctx, pool, "overflow")
	require.NoError(t, err)
	require.True(t, pick.Queued)
	active, err := s.cache.GetAccountConcurrency(s.ctx, accountID)
	require.NoError(t, err)
	require.Equal(t, 10000, active)

	ok, err := s.cache.AcquireUserSlot(s.ctx, userID, limit, "last")
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = s.cache.AcquireUserSlot(s.ctx, userID, limit, "overflow")
	require.NoError(t, err)
	require.False(t, ok)
	require.NoError(t, s.cache.ReleaseUserSlot(s.ctx, userID, "last"))
	ok, err = s.cache.AcquireUserSlot(s.ctx, userID, limit, "overflow")
	require.NoError(t, err)
	require.True(t, ok)
}

func (s *ConcurrencyCacheSuite) TestReserveAccountAdmission() {
	t := s.T()
	cache := s.cache.(service.AccountReservationCache)
	pool := []service.AccountScheduleCandidate{
		{ID: 701, MaxConcurrency: 2, LoadFactor: 1, MaxWaiting: 2},
		{ID: 702, MaxConcurrency: 1, LoadFactor: 10, MaxWaiting: 1, Rank: 1},
	}
	reserve := func(id string, index int, running, queued bool) {
		pick, err := cache.ReserveAccount(s.ctx, pool, id)
		require.NoError(t, err)
		require.Equal(t, &service.AccountReservation{Index: index, Acquired: running, Queued: queued}, pick)
	}
	reserve("a", 0, true, false)
	reserve("b", 0, true, false) // priority wins even at 100% normalized load
	reserve("c", 1, true, false)
	reserve("a", 0, true, false) // retry must not take a queue position
	ok, err := s.cache.IncrementAccountWaitCount(s.ctx, 701, 2)
	require.NoError(t, err)
	require.True(t, ok)
	reserve("d", 0, false, true)
	reserve("d", 0, false, true)
	count, err := s.cache.GetAccountWaitingCount(s.ctx, 701)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	ok, err = s.cache.IncrementAccountWaitCount(s.ctx, 701, 3)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = s.cache.IncrementAccountWaitCount(s.ctx, 701, 3)
	require.NoError(t, err)
	require.False(t, ok)
	reserve("e", 1, false, true)
	reserve("overflow", 0, false, false)
	require.NoError(t, cache.ReleaseAccountWait(s.ctx, 701, "d"))
	require.NoError(t, cache.ReleaseAccountWait(s.ctx, 701, "d"))
	count, err = s.cache.GetAccountWaitingCount(s.ctx, 701)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	pool[0].MaxWaiting, pool[1].MaxWaiting = 0, 0
	pick, err := cache.ReserveAccount(s.ctx, pool, "route")
	require.NoError(t, err)
	require.Nil(t, pick)
}

func (s *ConcurrencyCacheSuite) TestReserveAccountExpiredAndFractionalLoad() {
	t := s.T()
	cache := s.cache.(service.AccountReservationCache)
	pool := []service.AccountScheduleCandidate{{ID: 701, MaxConcurrency: 2, LoadFactor: 500, MaxWaiting: 1}, {ID: 702, MaxConcurrency: 1, LoadFactor: 500, MaxWaiting: 1}}
	ok, err := s.cache.AcquireAccountSlot(s.ctx, 701, 2, "live")
	require.NoError(t, err)
	require.True(t, ok)
	for _, k := range []string{accountSlotKey(702), accountReservationKey(702)} {
		require.NoError(t, s.rdb.ZAdd(s.ctx, k, redis.Z{Score: 1, Member: "expired"}).Err())
	}
	pick, err := cache.ReserveAccount(s.ctx, pool, "new")
	require.NoError(t, err)
	require.Equal(t, &service.AccountReservation{Index: 1, Acquired: true}, pick)
}
