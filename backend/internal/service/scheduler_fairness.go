package service

import (
	"context"
	"iter"
	"sort"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

const (
	schedulingUsageWindow  = time.Hour
	schedulingUsageTTL     = 10 * time.Second
	schedulingUsageTimeout = 100 * time.Millisecond
)

type schedulingUsage struct {
	requests, tokens int64
	expires          time.Time
}

// Shared by both gateways. Usage is advisory: never queue requests behind a
// statistics refresh, or compare a partial set of accounts after a query error.
type schedulingUsageCache struct {
	mu         sync.Mutex
	byID       map[int64]schedulingUsage
	retryAfter time.Time
	cleanupAt  time.Time
}

func (c *schedulingUsageCache) scores(ctx context.Context, repo UsageLogRepository, accounts []AccountWithConcurrency) map[int64]float64 {
	reader, ok := repo.(usageLogWindowStatsBatchProvider)
	if !ok || len(accounts) < 2 || !c.mu.TryLock() {
		return nil
	}
	defer c.mu.Unlock()
	now := time.Now()
	if now.Before(c.retryAfter) {
		return nil
	}
	if now.After(c.cleanupAt) {
		for id, usage := range c.byID {
			if !now.Before(usage.expires) {
				delete(c.byID, id)
			}
		}
		c.cleanupAt = now.Add(time.Minute)
	}

	var missing []int64
	for _, a := range accounts {
		if !now.Before(c.byID[a.ID].expires) {
			missing = append(missing, a.ID)
		}
	}
	if len(missing) > 0 {
		queryCtx, cancel := context.WithTimeout(ctx, schedulingUsageTimeout)
		defer cancel()
		stats, err := reader.GetAccountWindowStatsBatch(queryCtx, missing, now.Add(-schedulingUsageWindow))
		if err != nil {
			if ctx.Err() == nil {
				c.retryAfter = now.Add(schedulingUsageTTL)
			}
			return nil
		}
		if c.byID == nil {
			c.byID = make(map[int64]schedulingUsage)
		}
		for _, id := range missing {
			u := schedulingUsage{expires: now.Add(schedulingUsageTTL)}
			if v := stats[id]; v != nil {
				u.requests, u.tokens = v.Requests, v.Tokens
			}
			c.byID[id] = u
		}
	}

	// Equal weight for request share and token share, independent of token units.
	var requests, tokens int64
	for _, a := range accounts {
		u := c.byID[a.ID]
		requests += u.requests
		tokens += u.tokens
	}
	if requests == 0 {
		requests = 1
	}
	if tokens == 0 {
		tokens = 1
	}
	scores := make(map[int64]float64, len(accounts))
	for _, a := range accounts {
		u := c.byID[a.ID]
		scores[a.ID] = float64(u.requests)/float64(requests) + float64(u.tokens)/float64(tokens)
	}
	return scores
}

func (s *ConcurrencyService) schedulingLoads(ctx context.Context, repo UsageLogRepository, accounts []AccountWithConcurrency, enabled bool) (map[int64]*AccountLoadInfo, error) {
	if !enabled || len(accounts) == 0 {
		return nil, nil
	}
	loads, err := s.GetAccountsLoadBatch(ctx, accounts)
	if err != nil || len(accounts) < 2 {
		return loads, err
	}
	// Historical usage can only affect a tie. Avoid querying usage logs when
	// the load readings already determine the order.
	seen := make(map[int]bool, len(accounts))
	for _, a := range accounts {
		rate := 0
		if info := loads[a.ID]; info != nil {
			rate = info.LoadRate
		}
		if seen[rate] {
			break
		}
		seen[rate] = true
	}
	if len(seen) == len(accounts) {
		return loads, nil
	}
	// Keep the concurrency cache's snapshot immutable.
	scores := s.usage.scores(ctx, repo, accounts)
	if len(scores) == 0 {
		return loads, nil
	}
	out := make(map[int64]*AccountLoadInfo, len(accounts))
	for _, a := range accounts {
		load := AccountLoadInfo{AccountID: a.ID}
		if v := loads[a.ID]; v != nil {
			load = *v
		}
		load.recentUsage = scores[a.ID]
		out[a.ID] = &load
	}
	return out, nil
}

func sortBySchedulingLoad(available []accountWithLoad, preferOAuth bool) {
	sort.SliceStable(available, func(i, j int) bool {
		a, b := available[i], available[j]
		if a.account.Priority != b.account.Priority {
			return a.account.Priority < b.account.Priority
		}
		if a.loadInfo.LoadRate != b.loadInfo.LoadRate {
			return a.loadInfo.LoadRate < b.loadInfo.LoadRate
		}
		if a.loadInfo.recentUsage != b.loadInfo.recentUsage {
			return a.loadInfo.recentUsage < b.loadInfo.recentUsage
		}
		if a.account.LastUsedAt == nil || b.account.LastUsedAt == nil {
			return a.account.LastUsedAt == nil && b.account.LastUsedAt != nil
		}
		return a.account.LastUsedAt.Before(*b.account.LastUsedAt)
	})
	shuffleWithinSortGroups(available)
	if preferOAuth {
		// Gemini prefers OAuth only when load, usage and last use are tied.
		for i := 0; i < len(available); {
			j := i + 1
			for j < len(available) && sameAccountWithLoadGroup(available[i], available[j]) {
				j++
			}
			group := available[i:j]
			sort.SliceStable(group, func(x, y int) bool {
				return group[x].account.Type == AccountTypeOAuth && group[y].account.Type != AccountTypeOAuth
			})
			i = j
		}
	}
}

// The preceding filters return a private slice, so it is safe to compact in place.
func filterByMinUsage(accounts []accountWithLoad) []accountWithLoad {
	if len(accounts) < 2 {
		return accounts
	}
	best := accounts[0].loadInfo.recentUsage
	out := accounts[:0]
	for _, a := range accounts {
		if a.loadInfo.recentUsage < best {
			best = a.loadInfo.recentUsage
			out = out[:0]
		}
		if a.loadInfo.recentUsage == best {
			out = append(out, a)
		}
	}
	return out
}

func stickyWaitPlan(a *Account, cfg config.GatewaySchedulingConfig) *AccountWaitPlan {
	return &AccountWaitPlan{
		AccountID:      a.ID,
		MaxConcurrency: a.Concurrency,
		Timeout:        cfg.StickySessionWaitTimeout,
		MaxWaiting:     cfg.StickySessionMaxWaiting,
	}
}

// Concurrent requests can see the same idle account. On the first pass admit
// at most one new slot per observed load, using the existing atomic Redis
// check. Retry with the actual limits before going to a lower priority or
// waiting, so a stale snapshot never removes usable capacity.
func schedulingAttempts(ordered []accountWithLoad, compact bool) iter.Seq2[*Account, int] {
	return func(yield func(*Account, int) bool) {
		for len(ordered) > 0 {
			n := 1
			for n < len(ordered) && ordered[n].account.Priority == ordered[0].account.Priority &&
				(!compact || openAICompactSupportTier(ordered[n].account) == openAICompactSupportTier(ordered[0].account)) {
				n++
			}
			var retry []*Account
			for _, item := range ordered[:n] {
				limit := item.account.Concurrency
				if n > 1 && item.loadInfo.CurrentConcurrency+1 < limit {
					limit = item.loadInfo.CurrentConcurrency + 1
					retry = append(retry, item.account)
				}
				if !yield(item.account, limit) {
					return
				}
			}
			for _, a := range retry {
				if !yield(a, a.Concurrency) {
					return
				}
			}
			ordered = ordered[n:]
		}
	}
}

// Preserve the configured fallback ordering for ties and for missing load data.
func preferShortestQueue(accounts []*Account, loads map[int64]*AccountLoadInfo, preferOAuth bool) {
	if len(accounts) < 2 || len(loads) == 0 {
		return
	}
	options := make([]accountWithLoad, 0, len(accounts))
	for _, a := range accounts {
		if load := loads[a.ID]; load != nil {
			options = append(options, accountWithLoad{account: a, loadInfo: load})
		} else {
			return
		}
	}
	best := filterByMinUsage(filterByMinLoadRate(filterByMinPriority(options)))
	pick := selectByLRU(best, preferOAuth)
	if pick != nil {
		for i, a := range accounts {
			if a == pick.account {
				copy(accounts[1:i+1], accounts[:i])
				accounts[0] = a
				break
			}
		}
	}
}
