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
	// a single system proxy IP before it stops accepting new bindings
	// and auto-disables once all active bound accounts are released.
	MaxSystemProxyLifetimeUses int64 = 3

	defaultSystemProxyReservationTTL = 5 * time.Second
)

func newNoAvailableSystemProxyError() error {
	return infraerrors.BadRequest(
		"NO_AVAILABLE_SYSTEM_PROXY",
		fmt.Sprintf("该厂商暂无可用的系统 IP。每个 IP 同一厂商只能用一次，解绑后也不能重复使用。Gemini 和 Antigravity 算同一厂商，每个 IP 累计最多绑定 %d 次。请补充或选择其他代理", MaxSystemProxyLifetimeUses),
	)
}

func newSupplierNoAvailableSystemProxyError() error {
	return infraerrors.BadRequest(
		"NO_AVAILABLE_SYSTEM_PROXY",
		fmt.Sprintf("该厂商暂无可用的系统 IP。每个 IP 同一厂商只能用一次，解绑后也不能重复使用。Gemini 和 Antigravity 算同一厂商，每个 IP 累计最多绑定 %d 次。请稍后重试或改用自带 IP", MaxSystemProxyLifetimeUses),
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

// ProxyVendor groups accounts by their upstream provider, independent of the
// models an account can serve. Antigravity and Gemini share Google's slot.
func ProxyVendor(platform string) string {
	switch name := strings.ToLower(strings.TrimSpace(platform)); name {
	case PlatformAntigravity, PlatformGemini, "google":
		return PlatformGemini
	case "claude":
		return PlatformAnthropic
	case "gpt":
		return PlatformOpenAI
	default:
		return name
	}
}

func (p ProxyWithAccountCount) usageKey() string {
	if p.UsageKey != "" {
		return p.UsageKey
	}
	if p.Host != "" {
		return strings.ToLower(strings.TrimSpace(p.Host))
	}
	return fmt.Sprintf("proxy:%d", p.ID)
}

func (p ProxyWithAccountCount) usedVendorSet() map[string]bool {
	used := make(map[string]bool)
	for _, vendor := range p.UsedVendors {
		used[ProxyVendor(vendor)] = true
	}
	for platform, count := range p.PlatformAccountCounts {
		if count > 0 {
			used[ProxyVendor(platform)] = true
		}
	}
	return used
}

// SystemProxyPool packs different vendors onto healthy system proxies.
// Reservations are short lived. The database rechecks each binding on save.
type SystemProxyPool struct {
	proxyRepo       ProxyRepository
	latencyCache    ProxyLatencyCache
	reservationTTL  time.Duration
	maxLifetimeUses int64
	nowFn           func() time.Time

	mu             sync.Mutex
	reservations   map[string]map[string]time.Time
	lastAssignedAt map[string]time.Time
}

func NewSystemProxyPool(proxyRepo ProxyRepository, latencyCache ProxyLatencyCache) *SystemProxyPool {
	return &SystemProxyPool{
		proxyRepo:       proxyRepo,
		latencyCache:    latencyCache,
		reservationTTL:  defaultSystemProxyReservationTTL,
		maxLifetimeUses: MaxSystemProxyLifetimeUses,
		nowFn:           time.Now,
		reservations:    make(map[string]map[string]time.Time),
		lastAssignedAt:  make(map[string]time.Time),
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
	usageKey     string
	occupied     map[string]bool
	planned      map[string]int
	usedCount    int64
	activeCount  int64
	healthTier   int // 0 = probed & healthy, 1 = not probed yet
	hasQuality   bool
	qualityScore int
	hasLatency   bool
	latencyMs    int64
	lastAssigned time.Time
}

func (p *SystemProxyPool) PickOne(ctx context.Context, platform string, excludeIDs ...int64) (*Proxy, error) {
	picked, err := p.PickMany(ctx, []string{platform}, excludeIDs...)
	if err != nil || len(picked) == 0 {
		return nil, err
	}
	return &picked[0], nil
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

// Only the uninterrupted same-key binding can continue on a used IP.
func (p *SystemProxyPool) checkBinding(ctx context.Context, proxyID int64, platform string, current *int64, replacing bool) (*Proxy, bool, error) {
	if current != nil && *current == proxyID {
		if replacing {
			return nil, false, nil
		}
		return p.IsHealthySystemProxy(ctx, proxyID)
	}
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
	if matched.HistoryIncomplete || matched.EffectiveUsedAccountCount() >= p.maxUses() || matched.usedVendorSet()[ProxyVendor(platform)] {
		return nil, false, nil
	}
	cp := matched.Proxy
	return &cp, true, nil
}

func (p *SystemProxyPool) pickForAccount(ctx context.Context, platform string, current *int64, replacing bool) (*Proxy, error) {
	if current == nil || *current <= 0 {
		return p.PickOne(ctx, platform)
	}
	picked, err := p.PickOne(ctx, platform, *current)
	if err != nil || picked != nil || replacing {
		return picked, err
	}
	previous, _, err := p.checkBinding(ctx, *current, platform, current, replacing)
	return previous, err
}

// PickMany returns proxies in input order. A failed batch leaves no reservations.
func (p *SystemProxyPool) PickMany(ctx context.Context, platforms []string, excludeIDs ...int64) ([]Proxy, error) {
	count := len(platforms)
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

	excludedKeys := make(map[string]bool)
	for _, item := range active {
		if _, skip := excluded[item.ID]; skip {
			excludedKeys[item.usageKey()] = true
		}
	}
	eligible := make([]ProxyWithAccountCount, 0, len(active))
	ids := make([]int64, 0, len(active))
	for _, item := range active {
		if !item.IsActive() || IsSupplierScopedProxyName(item.Name) {
			continue
		}
		if item.HistoryIncomplete || excludedKeys[item.usageKey()] {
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
	byIP := make(map[string]int, len(eligible))
	for _, item := range eligible {
		info := latencies[item.ID]
		// Skip proxies whose latest connectivity probe explicitly failed.
		if info != nil && !info.Success {
			continue
		}
		key := item.usageKey()
		occupied := item.usedVendorSet()
		var activeCount int64
		for _, n := range item.PlatformAccountCounts {
			activeCount += n
		}
		var reserved int64
		for vendor := range p.reservations[key] {
			// A freshly persisted binding already consumes the slot and one use.
			if !occupied[vendor] {
				occupied[vendor] = true
				reserved++
			}
		}
		if activeCount > item.AccountCount {
			item.AccountCount = activeCount
		}
		usedCount := item.EffectiveUsedAccountCount() + reserved
		if usedCount >= maxUses {
			continue
		}
		cand := systemProxyCandidate{
			proxy:        item.Proxy,
			usageKey:     key,
			occupied:     occupied,
			planned:      make(map[string]int),
			usedCount:    usedCount,
			activeCount:  item.AccountCount + reserved,
			healthTier:   1,
			lastAssigned: p.lastAssignedAt[key],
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
		// Choose one healthy endpoint per IP, including for mixed batches.
		if idx, ok := byIP[key]; ok {
			if systemProxyCandidateBetter(cand, candidates[idx]) {
				candidates[idx] = cand
			}
			continue
		}
		byIP[key] = len(candidates)
		candidates = append(candidates, cand)
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	for i, platform := range platforms {
		vendor := ProxyVendor(platform)
		if vendor == "" || !planProxyBinding(candidates, i, vendor, maxUses, make(map[string]bool)) {
			return nil, nil
		}
	}

	selected := make([]Proxy, count)
	for _, c := range candidates {
		for vendor, idx := range c.planned {
			key := c.usageKey
			selected[idx] = c.proxy
			p.lastAssignedAt[key] = now
			if p.reservationTTL > 0 {
				if p.reservations[key] == nil {
					p.reservations[key] = make(map[string]time.Time)
				}
				p.reservations[key][vendor] = now.Add(p.reservationTTL)
			}
		}
	}
	return selected, nil
}

// Prefer reuse. If only occupied slots remain, try moving an earlier choice
// from this batch to make space. Never move a persisted or reserved binding.
func planProxyBinding(candidates []systemProxyCandidate, idx int, vendor string, limit int64, seen map[string]bool) bool {
	if seen[vendor] {
		return false
	}
	seen[vendor] = true
	best := -1
	for i, c := range candidates {
		if _, planned := c.planned[vendor]; planned || c.occupied[vendor] || c.usedCount >= limit {
			continue
		}
		if best == -1 || systemProxyCandidateBetter(c, candidates[best]) {
			best = i
		}
	}
	if best >= 0 {
		c := &candidates[best]
		c.planned[vendor] = idx
		c.usedCount++
		c.activeCount++
		return true
	}
	for _, c := range candidates {
		if _, planned := c.planned[vendor]; planned || c.occupied[vendor] {
			continue
		}
		for other, prev := range c.planned {
			if planProxyBinding(candidates, prev, other, limit, seen) {
				delete(c.planned, other)
				c.planned[vendor] = idx
				return true
			}
		}
	}
	return false
}

func systemProxyCandidateBetter(a, b systemProxyCandidate) bool {
	if a.activeCount != b.activeCount {
		return a.activeCount > b.activeCount
	}
	if a.usedCount != b.usedCount {
		return a.usedCount > b.usedCount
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
	for id, vendors := range p.reservations {
		for vendor, exp := range vendors {
			if !exp.After(now) {
				delete(vendors, vendor)
			}
		}
		if len(vendors) == 0 {
			delete(p.reservations, id)
		}
	}
}

// resolveOAuthProxy resolves a proxy ID for OAuth flows:
//   - nil or ProxyIDClear (0): direct connection (nil proxy)
//   - ProxyIDAuto (-1): automatically pick a healthy proxy with a free vendor slot
//   - >0: load the specified proxy. Validate new bindings on save.
func (p *SystemProxyPool) resolveOAuthProxy(ctx context.Context, platform string, proxyID *int64) (*Proxy, error) {
	if proxyID == nil || *proxyID == ProxyIDClear {
		return nil, nil
	}
	if *proxyID == ProxyIDAuto {
		picked, err := p.PickOne(ctx, platform)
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
