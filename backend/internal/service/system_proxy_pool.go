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

	// MaxSystemProxyBindingsPerPlatform caps how many active accounts of the same
	// platform can be auto-assigned to a single system proxy IP to prevent chain bans.
	MaxSystemProxyBindingsPerPlatform int64 = 3

	defaultSystemProxyReservationTTL = 5 * time.Second
)

func normalizeProxyPlatform(platform string) string {
	return strings.ToLower(strings.TrimSpace(platform))
}

func newNoAvailableSystemProxyError(platform string) error {
	if norm := normalizeProxyPlatform(platform); norm != "" {
		return infraerrors.BadRequest(
			"NO_AVAILABLE_SYSTEM_PROXY",
			fmt.Sprintf("当前平台（%s）暂无可用的系统代理名额（单 IP 同平台最多自动绑定 %d 个账号），请补充代理或手动指定代理", norm, MaxSystemProxyBindingsPerPlatform),
		)
	}
	return infraerrors.BadRequest(
		"NO_AVAILABLE_SYSTEM_PROXY",
		fmt.Sprintf("暂无可用的系统代理名额（单 IP 同平台最多自动绑定 %d 个账号），请补充代理或手动指定代理", MaxSystemProxyBindingsPerPlatform),
	)
}

func newSupplierNoAvailableSystemProxyError(platform string) error {
	if norm := normalizeProxyPlatform(platform); norm != "" {
		return infraerrors.BadRequest(
			"NO_AVAILABLE_SYSTEM_PROXY",
			fmt.Sprintf("当前平台（%s）可用系统代理名额已满（单 IP 同平台最多绑定 %d 个账号），请稍后重试或改用自带 IP", norm, MaxSystemProxyBindingsPerPlatform),
		)
	}
	return infraerrors.BadRequest(
		"NO_AVAILABLE_SYSTEM_PROXY",
		fmt.Sprintf("当前可用系统代理名额已满（单 IP 同平台最多绑定 %d 个账号），请稍后重试或改用自带 IP", MaxSystemProxyBindingsPerPlatform),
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

type proxyReservation struct {
	platform  string
	expiresAt time.Time
}

// SystemProxyPool selects active, healthy platform proxies with the fewest
// bound accounts on the target platform while enforcing a per-platform cap.
type SystemProxyPool struct {
	proxyRepo              ProxyRepository
	latencyCache           ProxyLatencyCache
	reservationTTL         time.Duration
	maxBindingsPerPlatform int64
	nowFn                  func() time.Time

	mu             sync.Mutex
	reservations   map[int64][]proxyReservation
	lastAssignedAt map[int64]time.Time
}

func NewSystemProxyPool(proxyRepo ProxyRepository, latencyCache ProxyLatencyCache) *SystemProxyPool {
	return &SystemProxyPool{
		proxyRepo:              proxyRepo,
		latencyCache:           latencyCache,
		reservationTTL:         defaultSystemProxyReservationTTL,
		maxBindingsPerPlatform: MaxSystemProxyBindingsPerPlatform,
		nowFn:                  time.Now,
		reservations:           make(map[int64][]proxyReservation),
		lastAssignedAt:         make(map[int64]time.Time),
	}
}

func (p *SystemProxyPool) maxBindings() int64 {
	if p != nil && p.maxBindingsPerPlatform > 0 {
		return p.maxBindingsPerPlatform
	}
	return MaxSystemProxyBindingsPerPlatform
}

type systemProxyCandidate struct {
	proxy         Proxy
	platformCount int64
	totalCount    int64
	healthTier    int // 0 = probed & healthy, 1 = not probed yet
	hasQuality    bool
	qualityScore  int
	hasLatency    bool
	latencyMs     int64
	lastAssigned  time.Time
}

// PickOne selects a single least-loaded active system proxy under the per-platform cap.
// Returns (nil, nil) when no eligible system proxy has available capacity.
func (p *SystemProxyPool) PickOne(ctx context.Context, excludeIDs ...int64) (*Proxy, error) {
	return p.PickOneForPlatform(ctx, "", excludeIDs...)
}

// PickOneForPlatform selects a single least-loaded active system proxy for the given platform
// that currently has fewer than MaxSystemProxyBindingsPerPlatform bindings on that platform.
func (p *SystemProxyPool) PickOneForPlatform(ctx context.Context, platform string, excludeIDs ...int64) (*Proxy, error) {
	return p.PickOneForPlatformWithReleased(ctx, platform, nil, excludeIDs...)
}

// PickOneForPlatformWithReleased selects one proxy for platform after discounting releasedCounts
// (slots being freed by the account(s) currently being re-assigned).
func (p *SystemProxyPool) PickOneForPlatformWithReleased(ctx context.Context, platform string, releasedCounts map[int64]int64, excludeIDs ...int64) (*Proxy, error) {
	picked, err := p.pickForPlatform(ctx, platform, 1, releasedCounts, excludeIDs...)
	if err != nil || len(picked) == 0 {
		return nil, err
	}
	cp := picked[0]
	return &cp, nil
}

// PickMany selects count proxies in balanced least-loaded order for bulk assignment.
// Returns (nil, nil) when the pool does not have enough capacity below the cap.
func (p *SystemProxyPool) PickMany(ctx context.Context, count int, excludeIDs ...int64) ([]Proxy, error) {
	return p.PickManyForPlatformWithReleased(ctx, "", count, nil, excludeIDs...)
}

// PickManyForPlatformWithReleased selects count proxies for platform under the per-platform cap,
// discounting releasedCounts for accounts whose existing bindings are being replaced in the same operation.
// Returns (nil, nil) without recording reservations if total remaining capacity is smaller than count.
func (p *SystemProxyPool) PickManyForPlatformWithReleased(ctx context.Context, platform string, count int, releasedCounts map[int64]int64, excludeIDs ...int64) ([]Proxy, error) {
	if count <= 0 {
		return []Proxy{}, nil
	}
	return p.pickForPlatform(ctx, platform, count, releasedCounts, excludeIDs...)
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

// IsHealthySystemProxyWithCapacity verifies that proxyID is an active healthy
// platform system proxy and still has room below MaxSystemProxyBindingsPerPlatform
// on platform after discounting releasedCount (e.g. 1 when replacing an existing binding on proxyID).
func (p *SystemProxyPool) IsHealthySystemProxyWithCapacity(ctx context.Context, proxyID int64, platform string, releasedCount int64) (*Proxy, bool, error) {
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
	normPlatform := normalizeProxyPlatform(platform)
	currentCount := platformBindingCount(*matched, normPlatform)
	if releasedCount > 0 {
		currentCount -= releasedCount
		if currentCount < 0 {
			currentCount = 0
		}
	}
	if currentCount >= p.maxBindings() {
		return nil, false, nil
	}
	cp := matched.Proxy
	return &cp, true, nil
}

func platformBindingCount(item ProxyWithAccountCount, normPlatform string) int64 {
	if normPlatform != "" && item.PlatformAccountCounts != nil {
		return item.PlatformAccountCounts[normPlatform]
	}
	return item.AccountCount
}

func (p *SystemProxyPool) pickForPlatform(ctx context.Context, platform string, count int, releasedCounts map[int64]int64, excludeIDs ...int64) ([]Proxy, error) {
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

	normPlatform := normalizeProxyPlatform(platform)
	maxBindings := p.maxBindings()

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
		released := int64(0)
		if releasedCounts != nil && releasedCounts[item.ID] > 0 {
			released = releasedCounts[item.ID]
		}
		reservedPlatform, reservedTotal := p.reservationCountsLocked(item.ID, normPlatform)
		dbPlatform := platformBindingCount(item, normPlatform) - released
		if dbPlatform < 0 {
			dbPlatform = 0
		}
		dbTotal := item.AccountCount - released
		if dbTotal < 0 {
			dbTotal = 0
		}
		platformCount := dbPlatform + reservedPlatform
		if platformCount >= maxBindings {
			continue
		}
		cand := systemProxyCandidate{
			proxy:         item.Proxy,
			platformCount: platformCount,
			totalCount:    dbTotal + reservedTotal,
			healthTier:    1,
			lastAssigned:  p.lastAssignedAt[item.ID],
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
			if candidates[j].platformCount >= maxBindings {
				continue
			}
			if bestIdx == -1 || systemProxyCandidateBetter(candidates[j], candidates[bestIdx]) {
				bestIdx = j
			}
		}
		if bestIdx == -1 {
			// Insufficient remaining capacity below the per-platform cap: abort cleanly
			// without recording partial reservations.
			return nil, nil
		}
		chosen := &candidates[bestIdx]
		selected = append(selected, chosen.proxy)

		// Advance local load and LRU timestamp so bulk allocations spread evenly
		// across eligible system proxies while respecting the cap.
		chosen.platformCount++
		chosen.totalCount++
		assignedAt := now.Add(time.Duration(i+1) * time.Nanosecond)
		chosen.lastAssigned = assignedAt
		planned = append(planned, plannedAssignment{proxyID: chosen.proxy.ID, assignedAt: assignedAt})
	}

	expiresAt := now.Add(p.reservationTTL)
	for _, entry := range planned {
		p.lastAssignedAt[entry.proxyID] = entry.assignedAt
		if p.reservationTTL > 0 {
			p.reservations[entry.proxyID] = append(p.reservations[entry.proxyID], proxyReservation{
				platform:  normPlatform,
				expiresAt: expiresAt,
			})
		}
	}

	return selected, nil
}

func (p *SystemProxyPool) reservationCountsLocked(proxyID int64, normPlatform string) (platformCount int64, totalCount int64) {
	list := p.reservations[proxyID]
	totalCount = int64(len(list))
	if normPlatform == "" {
		return totalCount, totalCount
	}
	for _, r := range list {
		if r.platform == "" || r.platform == normPlatform {
			platformCount++
		}
	}
	return platformCount, totalCount
}

func systemProxyCandidateBetter(a, b systemProxyCandidate) bool {
	if a.platformCount != b.platformCount {
		return a.platformCount < b.platformCount
	}
	if a.totalCount != b.totalCount {
		return a.totalCount < b.totalCount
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
		for _, item := range list {
			if item.expiresAt.After(now) {
				kept = append(kept, item)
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
//   - ProxyIDAuto (-1): automatically pick a least-loaded active system proxy for platform (errors if pool full)
//   - >0: load the specific proxy by ID (manual assignment allowed beyond auto-match cap)
func resolveOAuthProxy(ctx context.Context, proxyRepo ProxyRepository, platform string, proxyID *int64) (*Proxy, error) {
	if proxyID == nil || *proxyID == ProxyIDClear {
		return nil, nil
	}
	if *proxyID == ProxyIDAuto {
		if proxyRepo == nil {
			return nil, newNoAvailableSystemProxyError(platform)
		}
		pool := NewSystemProxyPool(proxyRepo, nil)
		picked, err := pool.PickOneForPlatform(ctx, platform)
		if err != nil {
			return nil, err
		}
		if picked == nil {
			return nil, newNoAvailableSystemProxyError(platform)
		}
		return picked, nil
	}
	if proxyRepo == nil {
		return nil, nil
	}
	return proxyRepo.GetByID(ctx, *proxyID)
}
