package service

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	// ProxyIDAuto requests automatic assignment from the platform system proxy pool.
	ProxyIDAuto int64 = -1
	// ProxyIDClear explicitly clears proxy binding so the account connects directly.
	ProxyIDClear int64 = 0

	defaultSystemProxyReservationTTL = 5 * time.Second
)

// IsSupplierScopedProxyName reports whether a proxy row belongs to a supplier's
// private custom proxy ("供号#<supplierID> · ...") and must never be allocated
// by the platform system proxy pool.
func IsSupplierScopedProxyName(name string) bool {
	const prefix = "供号#"
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	rest := name[len(prefix):]
	idx := strings.Index(rest, " · ")
	if idx <= 0 {
		return false
	}
	for i := 0; i < idx; i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return false
		}
	}
	return true
}

// SystemProxyPool selects active, healthy platform proxies with the fewest
// bound accounts so new accounts are distributed evenly across configured IPs.
type SystemProxyPool struct {
	proxyRepo      ProxyRepository
	latencyCache   ProxyLatencyCache
	reservationTTL time.Duration
	nowFn          func() time.Time

	mu             sync.Mutex
	reservations   map[int64][]time.Time
	lastAssignedAt map[int64]time.Time
}

func NewSystemProxyPool(proxyRepo ProxyRepository, latencyCache ProxyLatencyCache) *SystemProxyPool {
	return &SystemProxyPool{
		proxyRepo:      proxyRepo,
		latencyCache:   latencyCache,
		reservationTTL: defaultSystemProxyReservationTTL,
		nowFn:          time.Now,
		reservations:   make(map[int64][]time.Time),
		lastAssignedAt: make(map[int64]time.Time),
	}
}

type systemProxyCandidate struct {
	proxy        Proxy
	accountCount int64
	healthTier   int // 0 = probed & healthy, 1 = not probed yet
	hasQuality   bool
	qualityScore int
	hasLatency   bool
	latencyMs    int64
	lastAssigned time.Time
}

// PickOne selects a single least-loaded active system proxy.
// Returns (nil, nil) when no eligible system proxy is available.
func (p *SystemProxyPool) PickOne(ctx context.Context, excludeIDs ...int64) (*Proxy, error) {
	picked, err := p.pick(ctx, 1, excludeIDs...)
	if err != nil || len(picked) == 0 {
		return nil, err
	}
	cp := picked[0]
	return &cp, nil
}

// PickMany selects count proxies in balanced least-loaded order for bulk assignment.
// Returns (nil, nil) when no eligible system proxy is available.
func (p *SystemProxyPool) PickMany(ctx context.Context, count int, excludeIDs ...int64) ([]Proxy, error) {
	if count <= 0 {
		return []Proxy{}, nil
	}
	return p.pick(ctx, count, excludeIDs...)
}

// IsHealthySystemProxy checks whether proxyID refers to an active platform system
// proxy that has not failed its most recent connectivity probe.
func (p *SystemProxyPool) IsHealthySystemProxy(ctx context.Context, proxyID int64) (*Proxy, bool, error) {
	if p == nil || p.proxyRepo == nil || proxyID <= 0 {
		return nil, false, nil
	}
	item, err := p.proxyRepo.GetByID(ctx, proxyID)
	if err != nil {
		if err == ErrProxyNotFound {
			return nil, false, nil
		}
		return nil, false, err
	}
	if item == nil || !item.IsActive() || IsSupplierScopedProxyName(item.Name) {
		return nil, false, nil
	}
	if p.latencyCache != nil {
		if latencies, cacheErr := p.latencyCache.GetProxyLatencies(ctx, []int64{item.ID}); cacheErr == nil {
			if info := latencies[item.ID]; info != nil && !info.Success {
				return nil, false, nil
			}
		}
	}
	cp := *item
	return &cp, true, nil
}

func (p *SystemProxyPool) pick(ctx context.Context, count int, excludeIDs ...int64) ([]Proxy, error) {
	if p == nil || p.proxyRepo == nil || count <= 0 {
		return nil, nil
	}

	active, err := p.proxyRepo.ListActiveWithAccountCount(ctx)
	if err != nil {
		return nil, err
	}
	if len(active) == 0 {
		return nil, nil
	}

	excluded := make(map[int64]struct{}, len(excludeIDs))
	for _, id := range excludeIDs {
		if id > 0 {
			excluded[id] = struct{}{}
		}
	}

	eligible := make([]ProxyWithAccountCount, 0, len(active))
	ids := make([]int64, 0, len(active))
	for _, item := range active {
		if !item.IsActive() || IsSupplierScopedProxyName(item.Name) {
			continue
		}
		if _, skip := excluded[item.ID]; skip {
			continue
		}
		eligible = append(eligible, item)
		ids = append(ids, item.ID)
	}
	if len(eligible) == 0 {
		return nil, nil
	}

	var latencies map[int64]*ProxyLatencyInfo
	if p.latencyCache != nil {
		if cached, cacheErr := p.latencyCache.GetProxyLatencies(ctx, ids); cacheErr == nil {
			latencies = cached
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()
	p.pruneReservationsLocked(now)

	candidates := make([]systemProxyCandidate, 0, len(eligible))
	for _, item := range eligible {
		info := latencies[item.ID]
		// Skip proxies whose latest connectivity probe explicitly failed.
		if info != nil && !info.Success {
			continue
		}
		cand := systemProxyCandidate{
			proxy:        item.Proxy,
			accountCount: item.AccountCount + int64(len(p.reservations[item.ID])),
			healthTier:   1,
			lastAssigned: p.lastAssignedAt[item.ID],
		}
		if info != nil && info.Success {
			cand.healthTier = 0
			if info.QualityScore != nil {
				cand.hasQuality = true
				cand.qualityScore = *info.QualityScore
			}
			if info.LatencyMs != nil && *info.LatencyMs >= 0 {
				cand.hasLatency = true
				cand.latencyMs = *info.LatencyMs
			}
		}
		candidates = append(candidates, cand)
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	selected := make([]Proxy, 0, count)
	expiresAt := now.Add(p.reservationTTL)
	for i := 0; i < count; i++ {
		bestIdx := 0
		for j := 1; j < len(candidates); j++ {
			if systemProxyCandidateBetter(candidates[j], candidates[bestIdx]) {
				bestIdx = j
			}
		}
		chosen := &candidates[bestIdx]
		selected = append(selected, chosen.proxy)

		// Advance in-memory load and LRU timestamp so concurrent or bulk
		// allocations spread evenly across all eligible system proxies.
		chosen.accountCount++
		assignedAt := now.Add(time.Duration(i+1) * time.Nanosecond)
		chosen.lastAssigned = assignedAt
		p.lastAssignedAt[chosen.proxy.ID] = assignedAt
		if p.reservationTTL > 0 {
			p.reservations[chosen.proxy.ID] = append(p.reservations[chosen.proxy.ID], expiresAt)
		}
	}

	return selected, nil
}

func systemProxyCandidateBetter(a, b systemProxyCandidate) bool {
	if a.accountCount != b.accountCount {
		return a.accountCount < b.accountCount
	}
	if a.healthTier != b.healthTier {
		return a.healthTier < b.healthTier
	}
	if a.hasQuality && b.hasQuality && a.qualityScore != b.qualityScore {
		return a.qualityScore > b.qualityScore
	}
	if a.hasLatency && b.hasLatency && a.latencyMs != b.latencyMs {
		return a.latencyMs < b.latencyMs
	}
	if !a.lastAssigned.Equal(b.lastAssigned) {
		return a.lastAssigned.Before(b.lastAssigned)
	}
	return a.proxy.ID < b.proxy.ID
}

func (p *SystemProxyPool) now() time.Time {
	if p.nowFn != nil {
		return p.nowFn()
	}
	return time.Now()
}

func (p *SystemProxyPool) pruneReservationsLocked(now time.Time) {
	for id, list := range p.reservations {
		kept := list[:0]
		for _, exp := range list {
			if exp.After(now) {
				kept = append(kept, exp)
			}
		}
		if len(kept) == 0 {
			delete(p.reservations, id)
		} else {
			p.reservations[id] = kept
		}
	}
}

// resolveOAuthProxy resolves a proxy ID for OAuth flows:
//   - nil or ProxyIDClear (0): direct connection (nil proxy)
//   - ProxyIDAuto (-1): automatically pick a least-loaded active system proxy
//   - >0: load the specific proxy by ID
func resolveOAuthProxy(ctx context.Context, proxyRepo ProxyRepository, proxyID *int64) (*Proxy, error) {
	if proxyID == nil || *proxyID == ProxyIDClear || proxyRepo == nil {
		return nil, nil
	}
	if *proxyID == ProxyIDAuto {
		pool := NewSystemProxyPool(proxyRepo, nil)
		return pool.PickOne(ctx)
	}
	return proxyRepo.GetByID(ctx, *proxyID)
}
