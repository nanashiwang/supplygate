//go:build unit

package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

func fairnessAccounts(platform string) []Account {
	now := time.Now()
	return []Account{
		{ID: 1, Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 4, Priority: 50},
		{ID: 2, Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 4, Priority: 50, LastUsedAt: &now},
	}
}

func TestSchedulingSoftAffinity(t *testing.T) {
	for _, batch := range []bool{true, false} {
		for _, platform := range []string{PlatformAnthropic, PlatformOpenAI} {
			cfg := &config.Config{}
			cfg.Gateway.Scheduling = config.GatewaySchedulingConfig{
				LoadBatchEnabled: batch, StickySessionMaxWaiting: 3, StickySessionWaitTimeout: 2 * time.Minute,
			}
			accounts := fairnessAccounts(platform)
			key := "session"
			if platform == PlatformOpenAI {
				key = "openai:" + key
			}
			bindings := &stubGatewayCache{sessionBindings: map[string]int64{key: 1}}
			slots := &mockConcurrencyCache{acquireResults: map[int64]bool{1: false, 2: true}}
			cc := NewConcurrencyService(slots)
			common := &GatewayService{accountRepo: &mockAccountRepoForPlatform{accounts: accounts}, cfg: cfg, cache: bindings, concurrencyService: cc}
			openai := &OpenAIGatewayService{accountRepo: stubOpenAIAccountRepo{accounts: accounts}, cfg: cfg, cache: bindings, concurrencyService: cc}
			pick := func(excluded map[int64]struct{}) *AccountSelectionResult {
				var result *AccountSelectionResult
				var err error
				if platform == PlatformOpenAI {
					result, err = openai.SelectAccountWithLoadAwareness(context.Background(), nil, "session", "gpt-4", excluded)
				} else {
					result, err = common.SelectAccountWithLoadAwareness(context.Background(), nil, "session", "claude-3-5-sonnet-20241022", excluded, "", 0)
				}
				require.NoError(t, err)
				return result
			}
			// No legal alternative: preserve the original wait budget and binding.
			queued := pick(map[int64]struct{}{2: {}})
			require.Equal(t, int64(1), queued.Account.ID)
			require.Equal(t, stickyWaitPlan(&accounts[0], cfg.Gateway.Scheduling), queued.WaitPlan)
			slots.acquireResults[2] = false
			queued = pick(nil)
			require.Equal(t, int64(1), queued.WaitPlan.AccountID)
			require.Equal(t, int64(1), bindings.sessionBindings[key])
			slots.acquireResults[2] = true
			result := pick(nil)
			require.True(t, result.Acquired)
			require.Equal(t, int64(2), result.Account.ID)
			require.Equal(t, int64(2), bindings.sessionBindings[key])
			result.ReleaseFunc()
			// The replacement is sticky even when the original account recovers.
			slots.acquireResults[1] = true
			if !batch {
				require.Zero(t, slots.loadBatchCalls)
			}
			reads := slots.loadBatchCalls
			result = pick(nil)
			require.Equal(t, int64(2), result.Account.ID)
			require.Equal(t, reads, slots.loadBatchCalls)
			result.ReleaseFunc()
		}
	}
}

func TestSchedulingRecentUsageAndLoad(t *testing.T) {
	for _, tc := range []struct {
		name         string
		a, b         usagestats.AccountStats
		loadA, loadB int
		want         int64
	}{
		{"requests", usagestats.AccountStats{Requests: 20, Tokens: 100}, usagestats.AccountStats{Requests: 1, Tokens: 100}, 0, 0, 2},
		{"tokens", usagestats.AccountStats{Requests: 1, Tokens: 10000}, usagestats.AccountStats{Requests: 1, Tokens: 10}, 0, 0, 2},
		{"live load wins", usagestats.AccountStats{Requests: 20, Tokens: 10000}, usagestats.AccountStats{}, 0, 25, 1},
		{"no usage uses LRU", usagestats.AccountStats{}, usagestats.AccountStats{}, 0, 0, 1},
		{"all full prefer shorter queue", usagestats.AccountStats{}, usagestats.AccountStats{}, 175, 100, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &usageLogWindowBatchRepoStub{batchResult: map[int64]*usagestats.AccountStats{1: &tc.a, 2: &tc.b}}
			slots := &mockConcurrencyCache{loadMap: map[int64]*AccountLoadInfo{1: {AccountID: 1, LoadRate: tc.loadA}, 2: {AccountID: 2, LoadRate: tc.loadB}}}
			cc := NewConcurrencyService(slots)
			gateway := &GatewayService{accountRepo: &mockAccountRepoForPlatform{accounts: fairnessAccounts(PlatformAnthropic)}, usageLogRepo: repo, concurrencyService: cc}
			openai := &OpenAIGatewayService{accountRepo: schedulerTestOpenAIAccountRepo{accounts: fairnessAccounts(PlatformOpenAI)}, usageLogRepo: repo, concurrencyService: cc}
			ctx := context.Background()
			result, err := gateway.SelectAccountWithLoadAwareness(ctx, nil, "", "claude-3-5-sonnet-20241022", nil, "", 0)
			require.NoError(t, err)
			require.Equal(t, tc.want, result.Account.ID)
			if result.Acquired {
				result.ReleaseFunc()
			}
			result, err = openai.SelectAccountWithLoadAwareness(ctx, nil, "", "gpt-4", nil)
			require.NoError(t, err)
			require.Equal(t, tc.want, result.Account.ID)
			if result.Acquired {
				result.ReleaseFunc()
			}
			if tc.loadA == tc.loadB {
				require.Equal(t, int64(1), repo.batchCalls.Load())
			} else {
				require.Zero(t, repo.batchCalls.Load())
			}
			require.Zero(t, slots.loadMap[1].recentUsage)
		})
	}
}

func TestSchedulingUsageFailureAndExpiry(t *testing.T) {
	cache := &schedulingUsageCache{}
	repo := &usageLogWindowBatchRepoStub{batchErr: errors.New("unavailable")}
	ids := []AccountWithConcurrency{{ID: 1}, {ID: 2}}
	ctx := context.Background()
	require.Nil(t, cache.scores(ctx, repo, ids[:1]))
	require.Zero(t, repo.batchCalls.Load())
	require.Nil(t, cache.scores(ctx, repo, ids))
	require.Nil(t, cache.scores(ctx, repo, ids))
	require.Equal(t, int64(1), repo.batchCalls.Load())
	cache.retryAfter = time.Time{}
	repo.batchErr = nil
	repo.batchResult = map[int64]*usagestats.AccountStats{1: {Requests: 3, Tokens: 100}, 2: {Requests: 1, Tokens: 300}}
	scores := cache.scores(ctx, repo, ids)
	require.Equal(t, scores[1], scores[2])
	cache.byID[1] = schedulingUsage{expires: time.Now().Add(-time.Second)}
	repo.batchResult[1].Requests = 0
	scores = cache.scores(ctx, repo, ids)
	require.Less(t, scores[1], scores[2])
	require.Equal(t, int64(3), repo.batchCalls.Load())
}

func TestSchedulingOpenAIContinuationAndOverflow(t *testing.T) {
	for _, advanced := range []string{"false", "true"} {
		repo := schedulerTestOpenAIAccountRepo{accounts: fairnessAccounts(PlatformOpenAI)}
		slots := &mockConcurrencyCache{acquireResults: map[int64]bool{1: false, 2: true}}
		bindings := &stubGatewayCache{sessionBindings: map[string]int64{"openai:session": 1}}
		svc := &OpenAIGatewayService{accountRepo: repo, concurrencyService: NewConcurrencyService(slots), cache: bindings,
			rateLimitService: newOpenAIAdvancedSchedulerRateLimitService(advanced)}
		pick := func(previous string) *AccountSelectionResult {
			r, _, err := svc.SelectAccountWithScheduler(context.Background(), nil, previous, "session", "gpt-4", nil, OpenAIUpstreamTransportAny, false)
			require.NoError(t, err)
			return r
		}
		require.Equal(t, int64(1), pick("resp_prior").WaitPlan.AccountID)
		slots.acquireResults[2] = false
		require.Equal(t, int64(1), pick("").WaitPlan.AccountID)
		slots.acquireResults[2] = true
		r := pick("")
		require.True(t, r.Acquired)
		require.Equal(t, int64(2), r.Account.ID)
		r.ReleaseFunc()
	}
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
}

// Both requests deliberately see the same idle snapshot. Only the atomic slot
// operation observes that a competing request has already taken the first slot.
type simultaneousSlotCache struct {
	schedulerTestConcurrencyCache
	mu     sync.Mutex
	counts [3]int
}

func (c *simultaneousSlotCache) AcquireAccountSlot(_ context.Context, id int64, limit int, _ string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts[id] >= limit {
		return false, nil
	}
	c.counts[id]++
	return true, nil
}

func (c *simultaneousSlotCache) ReleaseAccountSlot(_ context.Context, id int64, _ string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counts[id]--
	return nil
}

func TestSchedulingConcurrentSameSnapshot(t *testing.T) {
	slots := &simultaneousSlotCache{}
	svc := &OpenAIGatewayService{accountRepo: schedulerTestOpenAIAccountRepo{accounts: fairnessAccounts(PlatformOpenAI)}, concurrencyService: NewConcurrencyService(slots)}
	var wg sync.WaitGroup
	var results [2]*AccountSelectionResult
	var errs [2]error
	for i := range results {
		wg.Go(func() {
			results[i], errs[i] = svc.SelectAccountWithLoadAwareness(context.Background(), nil, "", "gpt-4", nil)
		})
	}
	wg.Wait()
	for i, r := range results {
		require.NoError(t, errs[i])
		require.True(t, r.Acquired)
		defer r.ReleaseFunc()
	}
	require.Equal(t, [3]int{0, 1, 1}, slots.counts)
	// A stale snapshot cannot lower the actual total concurrency cap.
	r, err := svc.SelectAccountWithLoadAwareness(context.Background(), nil, "", "gpt-4", nil)
	require.NoError(t, err)
	require.True(t, r.Acquired)
	r.ReleaseFunc()
}

func TestSchedulingOpenAIOverflowBeyondTopK(t *testing.T) {
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
	accounts := fairnessAccounts(PlatformOpenAI)
	other := accounts[1]
	other.ID, other.Priority = 3, 99
	accounts = append(accounts, other)
	cfg := testConfig()
	cfg.Gateway.OpenAIWS.LBTopK = 1
	cfg.Gateway.Scheduling.StickySessionMaxWaiting = 3
	svc := &OpenAIGatewayService{
		accountRepo: schedulerTestOpenAIAccountRepo{accounts: accounts}, cfg: cfg,
		cache:              &stubGatewayCache{sessionBindings: map[string]int64{"openai:session": 1}},
		rateLimitService:   newOpenAIAdvancedSchedulerRateLimitService("true"),
		concurrencyService: NewConcurrencyService(&mockConcurrencyCache{acquireResults: map[int64]bool{1: false, 2: false, 3: true}}),
	}
	excluded := map[int64]struct{}{99: {}}
	r, decision, err := svc.SelectAccountWithScheduler(context.Background(), nil, "", "session", "gpt-4", excluded, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err)
	require.Equal(t, 1, decision.TopK)
	require.True(t, r.Acquired)
	require.Equal(t, int64(3), r.Account.ID)
	require.Len(t, excluded, 1)
	r.ReleaseFunc()
}
