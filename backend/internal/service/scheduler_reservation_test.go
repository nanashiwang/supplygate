//go:build unit

package service

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

type reservationTestCache struct {
	mockConcurrencyCache
	calls                        [][]AccountScheduleCandidate
	result                       AccountReservation
	err                          error
	releasedSlots, releasedWaits atomic.Int64
}

func (c *reservationTestCache) ReserveAccount(_ context.Context, pool []AccountScheduleCandidate, _ string) (*AccountReservation, error) {
	c.calls = append(c.calls, slices.Clone(pool))
	return &c.result, c.err
}
func (c *reservationTestCache) ReleaseAccountWait(ctx context.Context, _ int64, _ string) error {
	if ctx.Err() == nil {
		c.releasedWaits.Add(1)
	}
	return ctx.Err()
}
func (c *reservationTestCache) ReleaseAccountSlot(_ context.Context, _ int64, _ string) error {
	c.releasedSlots.Add(1)
	return nil
}

func TestSchedulingReservationGateways(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		t.Run(platform, func(t *testing.T) {
			cache := &reservationTestCache{result: AccountReservation{Queued: true}}
			cc := NewConcurrencyService(cache)
			accounts := fairnessAccounts(platform)
			repo := &usageLogWindowBatchRepoStub{batchResult: map[int64]*usagestats.AccountStats{1: {Requests: 9, Tokens: 200}}}
			gateway := &GatewayService{concurrencyService: cc, usageLogRepo: repo, accountRepo: &mockAccountRepoForPlatform{accounts: accounts}}
			openai := &OpenAIGatewayService{concurrencyService: cc, usageLogRepo: repo, accountRepo: stubOpenAIAccountRepo{accounts: accounts}}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var r *AccountSelectionResult
			var err error
			if platform == PlatformOpenAI {
				r, err = openai.SelectAccountWithLoadAwareness(ctx, nil, "", "gpt-4", nil)
			} else {
				r, err = gateway.SelectAccountWithLoadAwareness(ctx, nil, "", "claude-3-5-sonnet-20241022", nil, "", 0)
			}
			require.NoError(t, err)
			require.Len(t, cache.calls, 1)
			require.Equal(t, int64(2), cache.calls[0][0].ID)
			require.Equal(t, int64(2), r.WaitPlan.AccountID)
			require.Zero(t, cache.loadBatchCalls)
			require.Zero(t, cache.acquireAccountCalls)
			cancel()
			require.Eventually(t, func() bool { return cache.releasedWaits.Load() == 1 }, time.Second, time.Millisecond)
			r.ReleaseFunc()
			require.Equal(t, int64(1), cache.releasedWaits.Load())
			require.Zero(t, cache.releasedSlots.Load())
		})
	}
}

func TestSchedulingReservationRecheck(t *testing.T) {
	cache := &reservationTestCache{result: AccountReservation{Acquired: true}}
	cc := NewConcurrencyService(cache)
	policy := reservationPolicy{cfg: config.GatewaySchedulingConfig{LoadBatchEnabled: true, FallbackMaxWaiting: 10}}
	accounts := fairnessAccounts(PlatformOpenAI)
	pool := []*Account{&accounts[0], &accounts[1]}
	pick, handled, err := cc.reserveBalanced(t.Context(), nil, pool, policy, func(a *Account) *Account {
		if a.ID == 1 {
			return nil
		}
		fresh := *a
		fresh.Concurrency = 1
		return &fresh
	})
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, int64(2), pick.Account.ID)
	require.Equal(t, 1, pick.Account.Concurrency)
	require.Len(t, cache.calls, 3)
	require.Len(t, cache.calls[1], 1)
	require.Equal(t, 1, cache.calls[2][0].MaxConcurrency)
	require.Equal(t, int64(2), cache.releasedSlots.Load())
	pick.ReleaseFunc()
	pick.ReleaseFunc()
	require.Equal(t, int64(3), cache.releasedSlots.Load())
}

func TestSchedulingReservationStickyAndError(t *testing.T) {
	cache := &reservationTestCache{result: AccountReservation{Queued: true}}
	cc := NewConcurrencyService(cache)
	accounts := fairnessAccounts(PlatformOpenAI)
	policy := reservationPolicy{sticky: &accounts[0], cfg: config.GatewaySchedulingConfig{LoadBatchEnabled: true, StickySessionMaxWaiting: 3, StickySessionWaitTimeout: time.Minute, FallbackMaxWaiting: 10}}
	pick := func() (*AccountSelectionResult, bool, error) {
		return cc.reserveBalanced(t.Context(), nil, []*Account{&accounts[1]}, policy, func(a *Account) *Account { return a })
	}
	r, handled, err := pick()
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, stickyWaitPlan(&accounts[0], policy.cfg), r.WaitPlan)
	require.Less(t, cache.calls[0][0].Rank, cache.calls[0][1].Rank)
	require.Equal(t, 10, cache.calls[0][1].MaxWaiting)
	r.ReleaseFunc()
	cache.err = errors.New("lost reply")
	_, handled, err = pick()
	require.ErrorIs(t, err, cache.err)
	require.True(t, handled)
	cache.err = ErrAtomicSchedulingUnsupported
	_, handled, err = pick()
	require.NoError(t, err)
	require.False(t, handled)
}
