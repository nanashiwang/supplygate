package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// ProxyIDAuto requests automatic assignment from the platform system proxy pool.
	ProxyIDAuto int64 = -1
	// ProxyIDClear explicitly clears proxy binding so the account connects directly.
	ProxyIDClear int64 = 0

	// MaxSystemProxyLifetimeUses caps how many valid accounts/keys may ever use
	// a single system proxy IP before it stops accepting new automatic assignments
	// and auto-disables once all active bound accounts are released.
	MaxSystemProxyLifetimeUses int64 = 3

	defaultSystemProxyReservationTTL = 5 * time.Second
)

func newNoAvailableSystemProxyError() error {
	return infraerrors.BadRequest(
		"NO_AVAILABLE_SYSTEM_PROXY",
		fmt.Sprintf("暂无可用的系统代理名额（单 IP 累计最多使用 %d 个有效账号，满额后将停用），请补充新代理或手动指定代理", MaxSystemProxyLifetimeUses),
	)
}

func newSupplierNoAvailableSystemProxyError() error {
	return infraerrors.BadRequest(
		"NO_AVAILABLE_SYSTEM_PROXY",
		fmt.Sprintf("当前系统代理名额已满（单 IP 累计最多使用 %d 个有效账号），请稍后重试或改用自带 IP", MaxSystemProxyLifetimeUses),
	)
}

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
// cumulative valid account/key uses while enforcing the global lifetime cap (3).
type SystemProxyPool struct {
	proxyRepo       ProxyRepository
	latencyCache    ProxyLatencyCache
	reservationTTL  time.Duration
	maxLifetimeUses int64
	nowFn           func() time.Time

	mu             sync.Mutex
	reservations   map[int64][]time.Time
	lastAssignedAt map[int64]time.Time
}

func NewSystemProxyPool(proxyRepo ProxyRepository, latencyCache ProxyLatencyCache) *SystemProxyPool {
	return &SystemProxyPool{
		proxyRepo:       proxyRepo,
		latencyCache:    latencyCache,
		reservationTTL:  defaultSystemProxyReservationTTL,
		maxLifetimeUses: MaxSystemProxyLifetimeUses,
		nowFn:           time.Now,
		reservations:    make(map[int64][]time.Time),
		lastAssignedAt:  make(map[int64]time.Time),
	}
}

func (p *SystemProxyPool) maxUses() int64 {
	if p != nil && p.maxLifetimeUses > 0 {
		return p.maxLifetimeUses
	}
	return MaxSystemProxyLifetimeUses
}

type systemProxyCandidate struct {
	proxy        Proxy
	usedCount    int64
	activeCount  int64
	healthTier   int // 0 = probed & healthy, 1 = not probed yet
	hasQuality   bool
	qualityScore int
	hasLatency   bool
	latencyMs    int64
	lastAssigned time.Time
}

// PickOne selects a single least-used active system proxy below the lifetime cap.
// Returns (nil, nil) when no eligible system proxy has remaining lifetime quota.
func (p *SystemProxyPool) PickOne(ctx context.Context, excludeIDs ...int64) (*Proxy, error) {
	picked, err := p.pick(ctx, 1, excludeIDs...)
	if err != nil || len(picked) == 0 {
		return nil, err
	}
	cp := picked[0]
	return &cp, nil
}

// PickMany selects count proxies in balanced least-used order for bulk assignment
// under the global lifetime cap. Returns (nil, nil) without recording reservations
// if total remaining lifetime capacity across eligible proxies is smaller than count.
func (p *SystemProxyPool) PickMany(ctx context.Context, count int, excludeIDs ...int64) ([]Proxy, error) {
	if count <= 0 {
		return []Proxy{}, nil
	}
	return p.pick(ctx, count, excludeIDs...)
}

// IsHealthySystemProxy checks whether proxyID refers to an active platform system
// proxy that has not failed its most recent connectivity probe.
// Used when preserving an existing account's same-key binding even if the proxy
// has already hit its lifetime cap of 3 (so active accounts can finish running).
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

// IsHealthySystemProxyWithCapacity verifies that proxyID is an active healthy
// platform system proxy and still has lifetime capacity (< MaxSystemProxyLifetimeUses)
// in persisted storage before accepting a new account/key binding.
func (p *SystemProxyPool) IsHealthySystemProxyWithCapacity(ctx context.Context, proxyID int64) (*Proxy, bool, error) {
	if p == nil || p.proxyRepo == nil || proxyID <= 0 {
		return nil, false, nil
	}
	active, err := p.proxyRepo.ListActiveWithAccountCount(ctx)
	if err != nil {
		return nil, false, err
	}
	var matched *ProxyWithAccountCount
	for i := range active {
		if active[i].ID == proxyID {
			matched = &active[i]
			break
		}
	}
	if matched == nil || !matched.IsActive() || IsSupplierScopedProxyName(matched.Name) {
		return nil, false, nil
	}
	if p.latencyCache != nil {
		if latencies, cacheErr := p.latencyCache.GetProxyLatencies(ctx, []int64{matched.ID}); cacheErr == nil {
			if info := latencies[matched.ID]; info != nil && !info.Success {
				return nil, false, nil
			}
		}
	}
	if matched.EffectiveUsedAccountCount() >= p.maxUses() {
		return nil, false, nil
	}
	cp := matched.Proxy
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

	maxUses := p.maxUses()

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
		reserved := int64(len(p.reservations[item.ID]))
		usedCount := item.EffectiveUsedAccountCount() + reserved
		if usedCount >= maxUses {
			continue
		}
		cand := systemProxyCandidate{
			proxy:        item.Proxy,
			usedCount:    usedCount,
			activeCount:  item.AccountCount + reserved,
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

	type plannedAssignment struct {
		proxyID    int64
		assignedAt time.Time
	}
	selected := make([]Proxy, 0, count)
	planned := make([]plannedAssignment, 0, count)
	for i := 0; i < count; i++ {
		bestIdx := -1
		for j := range candidates {
			if candidates[j].usedCount >= maxUses {
				continue
			}
			if bestIdx == -1 || systemProxyCandidateBetter(candidates[j], candidates[bestIdx]) {
				bestIdx = j
			}
		}
		if bestIdx == -1 {
			// Insufficient remaining lifetime capacity: abort cleanly without
			// recording partial reservations.
			return nil, nil
		}
		chosen := &candidates[bestIdx]
		selected = append(selected, chosen.proxy)

		chosen.usedCount++
		chosen.activeCount++
		assignedAt := now.Add(time.Duration(i+1) * time.Nanosecond)
		chosen.lastAssigned = assignedAt
		planned = append(planned, plannedAssignment{proxyID: chosen.proxy.ID, assignedAt: assignedAt})
	}

	expiresAt := now.Add(p.reservationTTL)
	for _, entry := range planned {
		p.lastAssignedAt[entry.proxyID] = entry.assignedAt
		if p.reservationTTL > 0 {
			p.reservations[entry.proxyID] = append(p.reservations[entry.proxyID], expiresAt)
		}
	}

	return selected, nil
}

func systemProxyCandidateBetter(a, b systemProxyCandidate) bool {
	if a.usedCount != b.usedCount {
		return a.usedCount < b.usedCount
	}
	if a.activeCount != b.activeCount {
		return a.activeCount < b.activeCount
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
//   - ProxyIDAuto (-1): automatically pick a least-used active system proxy under the lifetime cap
//   - >0: load the specific proxy by ID (manual assignment allowed beyond auto-match cap)
func resolveOAuthProxy(ctx context.Context, proxyRepo ProxyRepository, proxyID *int64) (*Proxy, error) {
	return NewSystemProxyPool(proxyRepo, nil).resolveOAuthProxy(ctx, proxyID)
}

func (p *SystemProxyPool) resolveOAuthProxy(ctx context.Context, proxyID *int64) (*Proxy, error) {
	if proxyID == nil || *proxyID == ProxyIDClear {
		return nil, nil
	}
	if *proxyID == ProxyIDAuto {
		picked, err := p.PickOne(ctx)
		if err != nil {
			return nil, err
		}
		if picked == nil {
			return nil, newNoAvailableSystemProxyError()
		}
		return picked, nil
	}
	if p == nil || p.proxyRepo == nil {
		return nil, nil
	}
	return p.proxyRepo.GetByID(ctx, *proxyID)
}
