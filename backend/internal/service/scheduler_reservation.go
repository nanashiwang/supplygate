package service

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

// Rank preserves the gateway's priority and model tiers. Within a rank Redis
// compares live load, with the supplied order breaking exact ties.
type AccountScheduleCandidate struct {
	ID             int64
	Rank           int
	MaxConcurrency int
	LoadFactor     int
	MaxWaiting     int
}

type AccountReservation struct {
	Index    int
	Acquired bool
	Queued   bool
}

// Caches unable to run a multi-key script keep the snapshot scheduler.
var ErrAtomicSchedulingUnsupported = errors.New("atomic account scheduling unsupported")

type AccountReservationCache interface {
	ReserveAccount(context.Context, []AccountScheduleCandidate, string) (*AccountReservation, error)
	ReleaseAccountWait(context.Context, int64, string) error
}

type reservationPolicy struct {
	model                 string
	cfg                   config.GatewaySchedulingConfig
	sticky                *Account
	preferOAuth, compact  bool
	slotsOnly, preordered bool
}

func (s *ConcurrencyService) orderForReservation(ctx context.Context, repo UsageLogRepository, accounts []*Account, policy reservationPolicy) []*Account {
	if policy.preordered {
		return slices.Clone(accounts)
	}
	input := make([]AccountWithConcurrency, len(accounts))
	for i, account := range accounts {
		input[i] = AccountWithConcurrency{ID: account.ID, MaxConcurrency: account.EffectiveLoadFactor()}
	}
	usage := s.usage.scores(ctx, repo, input)
	order := make([]accountWithLoad, len(accounts))
	for i, a := range accounts {
		order[i] = accountWithLoad{account: a, loadInfo: &AccountLoadInfo{AccountID: a.ID, recentUsage: usage[a.ID]}}
	}
	sortBySchedulingLoad(order, policy.preferOAuth)
	if policy.model != "" {
		weightLoadedFallbacks(order, policy.model)
	}
	out := make([]*Account, len(order))
	for i, item := range order {
		out[i] = item.account
	}
	if policy.compact {
		out = prioritizeOpenAICompactAccounts(out)
	}
	// The gateway excluded the busy binding from its general candidates.
	if policy.sticky != nil {
		out = append([]*Account{policy.sticky}, out...)
	}
	return out
}

// reserveBalanced returns handled=false only when the legacy path is required.
// Never fall through to a second acquisition on an ambiguous Redis failure.
func (s *ConcurrencyService) reserveBalanced(ctx context.Context, repo UsageLogRepository, accounts []*Account, policy reservationPolicy, validate func(*Account) *Account) (*AccountSelectionResult, bool, error) {
	if s == nil || !policy.cfg.LoadBatchEnabled {
		return nil, false, nil
	}
	cache, ok := s.cache.(AccountReservationCache)
	if !ok {
		return nil, false, nil
	}
	ordered := s.orderForReservation(ctx, repo, accounts, policy)
	candidates := make([]AccountScheduleCandidate, len(ordered))
	rank := 0
	for i, a := range ordered {
		if i > 0 && (ordered[i-1] == policy.sticky || ordered[i-1].Priority != a.Priority ||
			(policy.compact && openAICompactSupportTier(ordered[i-1]) != openAICompactSupportTier(a))) {
			rank++
		}
		maxWait := policy.cfg.FallbackMaxWaiting
		if a == policy.sticky {
			maxWait = policy.cfg.StickySessionMaxWaiting
		}
		if policy.slotsOnly {
			maxWait = 0
		}
		candidates[i] = AccountScheduleCandidate{ID: a.ID, Rank: rank, MaxConcurrency: a.Concurrency, LoadFactor: a.EffectiveLoadFactor(), MaxWaiting: maxWait}
	}
	// Recheck only the winner. A stale candidate must not hold a slot or a
	// queue position while another account is being considered.
	rechecked := make([]bool, len(ordered))
	for len(candidates) > 0 {
		requestID := generateRequestID()
		r, err := cache.ReserveAccount(ctx, candidates, requestID)
		if errors.Is(err, ErrAtomicSchedulingUnsupported) {
			return nil, false, nil
		}
		if err != nil || r == nil {
			return nil, true, err
		}
		i := r.Index
		a := ordered[i]
		release := s.reservationRelease(ctx, cache, a.ID, requestID, r)
		fresh := a
		if !rechecked[i] {
			fresh = validate(a)
		}
		if fresh == nil || fresh.Concurrency != candidates[i].MaxConcurrency || fresh.EffectiveLoadFactor() != candidates[i].LoadFactor {
			if release != nil {
				release()
			}
			if fresh == nil {
				ordered = slices.Delete(ordered, i, i+1)
				candidates = slices.Delete(candidates, i, i+1)
				rechecked = slices.Delete(rechecked, i, i+1)
			} else {
				ordered[i], rechecked[i] = fresh, true
				candidates[i].MaxConcurrency = fresh.Concurrency
				candidates[i].LoadFactor = fresh.EffectiveLoadFactor()
			}
			continue
		}
		result := &AccountSelectionResult{Account: fresh, Acquired: r.Acquired, ReleaseFunc: release}
		if !r.Acquired {
			timeout := policy.cfg.FallbackWaitTimeout
			if policy.sticky != nil && fresh.ID == policy.sticky.ID {
				timeout = policy.cfg.StickySessionWaitTimeout
			}
			result.WaitPlan = &AccountWaitPlan{AccountID: fresh.ID, MaxConcurrency: fresh.Concurrency, Timeout: timeout, MaxWaiting: candidates[i].MaxWaiting}
		}
		return result, true, nil
	}
	return nil, true, nil
}

func (s *ConcurrencyService) reservationRelease(ctx context.Context, cache AccountReservationCache, accountID int64, id string, r *AccountReservation) func() {
	if !r.Acquired && !r.Queued {
		return nil // Full queue. The handler performs its normal final admission check.
	}
	release := sync.OnceFunc(func() {
		bg, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		if r.Queued {
			err = cache.ReleaseAccountWait(bg, accountID, id)
		} else {
			err = s.cache.ReleaseAccountSlot(bg, accountID, id)
		}
		if err != nil {
			slog.Warn("account reservation release failed", "account_id", accountID, "queued", r.Queued, "error", err)
		}
	})
	if !r.Queued {
		return release
	}
	stop := context.AfterFunc(ctx, release)
	return func() { stop(); release() }
}
