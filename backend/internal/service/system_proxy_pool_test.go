//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type stubSystemProxyRepo struct {
	ProxyRepository
	proxies []ProxyWithAccountCount
}

func (r *stubSystemProxyRepo) ListActiveWithAccountCount(_ context.Context) ([]ProxyWithAccountCount, error) {
	out := make([]ProxyWithAccountCount, 0, len(r.proxies))
	for _, p := range r.proxies {
		if p.Status == StatusActive {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *stubSystemProxyRepo) ListActive(_ context.Context) ([]Proxy, error) {
	out := make([]Proxy, 0, len(r.proxies))
	for _, p := range r.proxies {
		if p.Status == StatusActive {
			out = append(out, p.Proxy)
		}
	}
	return out, nil
}

func (r *stubSystemProxyRepo) GetByID(_ context.Context, id int64) (*Proxy, error) {
	for _, p := range r.proxies {
		if p.ID == id {
			cp := p.Proxy
			return &cp, nil
		}
	}
	return nil, ErrProxyNotFound
}

type stubProxyLatencyCache struct {
	data map[int64]*ProxyLatencyInfo
}

func (c *stubProxyLatencyCache) GetProxyLatencies(_ context.Context, ids []int64) (map[int64]*ProxyLatencyInfo, error) {
	out := make(map[int64]*ProxyLatencyInfo, len(ids))
	for _, id := range ids {
		if info, ok := c.data[id]; ok {
			out[id] = info
		}
	}
	return out, nil
}

func (c *stubProxyLatencyCache) SetProxyLatency(_ context.Context, proxyID int64, info *ProxyLatencyInfo) error {
	if c.data == nil {
		c.data = make(map[int64]*ProxyLatencyInfo)
	}
	c.data[proxyID] = info
	return nil
}

type recordingAccountRepoForProxyAuto struct {
	accountRepoStubForBulkUpdate
	createdAccounts []*Account
	bulkCalls       []struct {
		ids     []int64
		proxyID *int64
	}
}

func (r *recordingAccountRepoForProxyAuto) Create(_ context.Context, account *Account) error {
	account.ID = int64(len(r.createdAccounts) + 1)
	cp := *account
	r.createdAccounts = append(r.createdAccounts, &cp)
	return nil
}

func (r *recordingAccountRepoForProxyAuto) BindGroups(_ context.Context, _ int64, _ []int64) error {
	return nil
}

func (r *recordingAccountRepoForProxyAuto) BulkUpdate(_ context.Context, ids []int64, updates AccountBulkUpdate) (int64, error) {
	var pidCopy *int64
	if updates.ProxyID != nil {
		v := *updates.ProxyID
		pidCopy = &v
	}
	r.bulkCalls = append(r.bulkCalls, struct {
		ids     []int64
		proxyID *int64
	}{
		ids:     append([]int64(nil), ids...),
		proxyID: pidCopy,
	})
	return int64(len(ids)), nil
}

func TestIsSupplierScopedProxyName(t *testing.T) {
	require.True(t, IsSupplierScopedProxyName("供号#42 · socks5://1.2.3.4:1080"))
	require.True(t, IsSupplierScopedProxyName("供号#1 · http://proxy.example.com:8080"))
	require.False(t, IsSupplierScopedProxyName("US-Node-01"))
	require.False(t, IsSupplierScopedProxyName("供号# · socks5://1.2.3.4:1080"))
	require.False(t, IsSupplierScopedProxyName("供号#abc · socks5://1.2.3.4:1080"))
	require.False(t, IsSupplierScopedProxyName("供号#42"))
}

func TestSystemProxyPool_FiltersAndBalances(t *testing.T) {
	ctx := context.Background()
	repo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 1, Name: "供号#99 · socks5://9.9.9.9:1080", Protocol: "socks5", Host: "9.9.9.9", Port: 1080, Status: StatusActive}, AccountCount: 0},
			{Proxy: Proxy{ID: 2, Name: "inactive-node", Protocol: "socks5", Host: "2.2.2.2", Port: 1080, Status: StatusDisabled}, AccountCount: 0},
			{Proxy: Proxy{ID: 3, Name: "failed-node", Protocol: "socks5", Host: "3.3.3.3", Port: 1080, Status: StatusActive}, AccountCount: 0},
			{Proxy: Proxy{ID: 4, Name: "us-busy", Protocol: "socks5", Host: "4.4.4.4", Port: 1080, Status: StatusActive}, AccountCount: 2},
			{Proxy: Proxy{ID: 5, Name: "us-fast", Protocol: "socks5", Host: "5.5.5.5", Port: 1080, Status: StatusActive}, AccountCount: 1},
			{Proxy: Proxy{ID: 6, Name: "us-slow", Protocol: "socks5", Host: "6.6.6.6", Port: 1080, Status: StatusActive}, AccountCount: 1},
			{Proxy: Proxy{ID: 7, Name: "us-unprobed", Protocol: "socks5", Host: "7.7.7.7", Port: 1080, Status: StatusActive}, AccountCount: 1},
		},
	}
	cache := &stubProxyLatencyCache{
		data: map[int64]*ProxyLatencyInfo{
			3: {Success: false, Message: "dial timeout"},
			4: {Success: true, LatencyMs: int64Ptr(20), QualityScore: intPtr(95)},
			5: {Success: true, LatencyMs: int64Ptr(40), QualityScore: intPtr(90)},
			6: {Success: true, LatencyMs: int64Ptr(120), QualityScore: intPtr(90)},
		},
	}

	pool := NewSystemProxyPool(repo, cache)
	now := time.Date(2026, 12, 25, 19, 0, 0, 0, time.UTC)
	pool.nowFn = func() time.Time { return now }

	// Rapid consecutive PickOne calls spread across eligible proxies without colliding,
	// respecting health (5 before 6 before unprobed 7, then 4 which already has 2 accounts).
	gotIDs := make([]int64, 0, 4)
	for i := 0; i < 4; i++ {
		p, err := pool.PickOne(ctx)
		require.NoError(t, err)
		require.NotNil(t, p)
		gotIDs = append(gotIDs, p.ID)
	}
	require.Equal(t, []int64{5, 6, 7, 4}, gotIDs)

	// After reservations expire, PickMany balances across existing DB counts.
	now = now.Add(10 * time.Second)
	picked, err := pool.PickMany(ctx, 5)
	require.NoError(t, err)
	require.Len(t, picked, 5)
	counts := map[int64]int{}
	for _, p := range picked {
		require.NotEqual(t, int64(1), p.ID, "supplier-scoped proxy must never be selected")
		require.NotEqual(t, int64(2), p.ID, "disabled proxy must never be selected")
		require.NotEqual(t, int64(3), p.ID, "probe-failed proxy must never be selected")
		counts[p.ID]++
	}
	// Initial DB counts: 4->2, 5->1, 6->1, 7->1. Adding 5 spreads to 5,6,7 (all become 2), then 4,5 (total 3 each for two of them).
	require.Equal(t, 2, counts[5])
	require.Equal(t, 1, counts[6])
	require.Equal(t, 1, counts[7])
	require.Equal(t, 1, counts[4])
}

func TestSystemProxyPool_ReturnsNilWhenNoEligibleProxies(t *testing.T) {
	ctx := context.Background()
	repo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 1, Name: "供号#10 · http://1.1.1.1:8080", Protocol: "http", Host: "1.1.1.1", Port: 8080, Status: StatusActive}},
			{Proxy: Proxy{ID: 2, Name: "broken", Protocol: "http", Host: "2.2.2.2", Port: 8080, Status: StatusActive}},
		},
	}
	cache := &stubProxyLatencyCache{
		data: map[int64]*ProxyLatencyInfo{
			2: {Success: false, Message: "connection refused"},
		},
	}
	pool := NewSystemProxyPool(repo, cache)
	p, err := pool.PickOne(ctx)
	require.NoError(t, err)
	require.Nil(t, p)
}

func TestAdminService_AutoMatchProxy_CreateUpdateBulk(t *testing.T) {
	ctx := context.Background()
	proxyRepo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 10, Name: "sys-1", Protocol: "socks5", Host: "10.10.10.1", Port: 1080, Status: StatusActive}, AccountCount: 0},
			{Proxy: Proxy{ID: 11, Name: "sys-2", Protocol: "socks5", Host: "10.10.10.2", Port: 1080, Status: StatusActive}, AccountCount: 0},
			{Proxy: Proxy{ID: 12, Name: "供号#7 · socks5://8.8.8.8:1080", Protocol: "socks5", Host: "8.8.8.8", Port: 1080, Status: StatusActive}, AccountCount: 0},
		},
	}
	accountRepo := &recordingAccountRepoForProxyAuto{}
	svc := &adminServiceImpl{
		accountRepo: accountRepo,
		proxyRepo:   proxyRepo,
	}

	// 1. CreateAccount with nil ProxyID auto-assigns a system proxy.
	a1, err := svc.CreateAccount(ctx, &CreateAccountInput{
		Name:                 "acc-1",
		Platform:             PlatformOpenAI,
		Type:                 AccountTypeAPIKey,
		Credentials:          map[string]any{"api_key": "sk-1"},
		SkipDefaultGroupBind: true,
	})
	require.NoError(t, err)
	require.NotNil(t, a1.ProxyID)
	require.Equal(t, int64(10), *a1.ProxyID)

	// 2. CreateAccount with ProxyIDAuto (-1) auto-assigns the next balanced system proxy.
	a2, err := svc.CreateAccount(ctx, &CreateAccountInput{
		Name:                 "acc-2",
		Platform:             PlatformOpenAI,
		Type:                 AccountTypeAPIKey,
		Credentials:          map[string]any{"api_key": "sk-2"},
		ProxyID:              int64Ptr(ProxyIDAuto),
		SkipDefaultGroupBind: true,
	})
	require.NoError(t, err)
	require.NotNil(t, a2.ProxyID)
	require.Equal(t, int64(11), *a2.ProxyID)

	// 3. CreateAccount with ProxyIDClear (0) explicitly keeps direct connection.
	a3, err := svc.CreateAccount(ctx, &CreateAccountInput{
		Name:                 "acc-3-direct",
		Platform:             PlatformOpenAI,
		Type:                 AccountTypeAPIKey,
		Credentials:          map[string]any{"api_key": "sk-3"},
		ProxyID:              int64Ptr(ProxyIDClear),
		SkipDefaultGroupBind: true,
	})
	require.NoError(t, err)
	require.Nil(t, a3.ProxyID)

	// 4. UpdateAccount with ProxyIDAuto (-1) rotates away from current proxy 10 to 11.
	accountRepo.getByIDAccounts = map[int64]*Account{
		1: {ID: 1, Name: "acc-1", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, ProxyID: int64Ptr(10), Status: StatusActive},
	}
	updated, err := svc.UpdateAccount(ctx, 1, &UpdateAccountInput{
		ProxyID: int64Ptr(ProxyIDAuto),
	})
	require.NoError(t, err)
	require.NotNil(t, updated.ProxyID)
	require.Equal(t, int64(11), *updated.ProxyID)

	// 5. BulkUpdateAccounts with ProxyIDAuto (-1) balances assignable accounts across proxies
	//    and refuses to bind proxies onto Gemini supplier OAuth projects.
	supplierID := int64(5)
	accountRepo.getByIDsAccounts = []*Account{
		{ID: 101, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 102, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{
			ID:             103,
			OwnerType:      AccountOwnerTypeSupplier,
			SupplierID:     &supplierID,
			ApprovalStatus: AccountApprovalStatusApproved,
			Platform:       PlatformGemini,
			Type:           AccountTypeOAuth,
			Credentials: map[string]any{
				"oauth_type":           "ai_studio",
				"supply_quota_project": "proj-123",
				"base_url":             "https://generativelanguage.googleapis.com",
				sealedSupplyKey:        "sealed",
			},
			Extra: map[string]any{
				"supply_mode":    SupplyModeSubscription,
				"supply_channel": "gemini_pro",
			},
			Status: StatusActive,
		},
	}
	accountRepo.bulkCalls = nil
	bulkRes, err := svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs: []int64{101, 102, 103},
		ProxyID:    int64Ptr(ProxyIDAuto),
	})
	require.NoError(t, err)
	require.Equal(t, 2, bulkRes.Success)
	require.Equal(t, 1, bulkRes.Failed)
	require.Equal(t, []int64{103}, bulkRes.FailedIDs)
	// Accounts 101 and 102 should be assigned to two distinct system proxies (10 and 11).
	require.Len(t, accountRepo.bulkCalls, 2)
	assignedByAcc := map[int64]int64{}
	for _, call := range accountRepo.bulkCalls {
		require.NotNil(t, call.proxyID)
		for _, accID := range call.ids {
			assignedByAcc[accID] = *call.proxyID
		}
	}
	require.NotEqual(t, assignedByAcc[101], assignedByAcc[102])
	require.NotContains(t, assignedByAcc, int64(103))

	// 6. Explicit auto-match on empty pool returns clear error for Update and BulkUpdate.
	emptySvc := &adminServiceImpl{
		accountRepo: accountRepo,
		proxyRepo:   &stubSystemProxyRepo{},
	}
	_, err = emptySvc.UpdateAccount(ctx, 1, &UpdateAccountInput{ProxyID: int64Ptr(ProxyIDAuto)})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")
	_, err = emptySvc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs: []int64{101},
		ProxyID:    int64Ptr(ProxyIDAuto),
	})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")
}

func TestSupplierService_ResolveSystemProxyAndTokenBinding(t *testing.T) {
	ctx := context.Background()
	proxyRepo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 20, Name: "供号#12 · http://1.1.1.1:8080", Protocol: "http", Host: "1.1.1.1", Port: 8080, Status: StatusActive}, AccountCount: 0},
			{Proxy: Proxy{ID: 21, Name: "sys-a", Protocol: "socks5", Host: "21.21.21.21", Port: 1080, Status: StatusActive}, AccountCount: 0},
			{Proxy: Proxy{ID: 22, Name: "sys-b", Protocol: "socks5", Host: "22.22.22.22", Port: 1080, Status: StatusActive}, AccountCount: 1},
		},
	}
	cache := &stubProxyLatencyCache{
		data: map[int64]*ProxyLatencyInfo{
			21: {Success: true, LatencyMs: int64Ptr(30)},
			22: {Success: true, LatencyMs: int64Ptr(25)},
		},
	}
	svc := NewSupplierService(nil, nil, nil, proxyRepo, nil, nil)
	svc.SetProxyLatencyCache(cache)

	// Fresh system supply picks least-loaded healthy system proxy (21), ignoring supplier proxy (20).
	pid, proxyEntity, err := svc.resolveSupplierSystemProxy(ctx, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, pid)
	require.Equal(t, int64(21), *pid)
	require.Equal(t, "sys-a", proxyEntity.Name)

	// Renewal preserves existing healthy system proxy (22) instead of churning IPs.
	existing := &Account{
		ID:      88,
		ProxyID: int64Ptr(22),
		Proxy:   &Proxy{ID: 22, Name: "sys-b", Protocol: "socks5", Host: "22.22.22.22", Port: 1080, Status: StatusActive},
		Extra:   map[string]any{"supply_proxy_mode": SupplyProxyModeSystem},
	}
	keptID, keptProxy, err := svc.resolveSupplierSystemProxy(ctx, existing, nil)
	require.NoError(t, err)
	require.NotNil(t, keptID)
	require.Equal(t, int64(22), *keptID)
	require.Equal(t, "sys-b", keptProxy.Name)

	// If the existing system proxy becomes unhealthy, renewal automatically selects a healthy replacement.
	cache.data[22] = &ProxyLatencyInfo{Success: false, Message: "timeout"}
	reassignedID, _, err := svc.resolveSupplierSystemProxy(ctx, existing, nil)
	require.NoError(t, err)
	require.NotNil(t, reassignedID)
	require.Equal(t, int64(21), *reassignedID)

	// Signed test_token carries AssignedProxyID for create/update continuity.
	base := grantForTest()
	base.ProxyMode = SupplyProxyModeSystem
	require.NoError(t, prepareSupplyConnection(&base))
	now := time.Now()
	token, err := svc.signSupplierTestToken(supplierTestTokenPayload{
		SupplierID:      42,
		Operation:       "create",
		Platform:        base.Platform,
		Type:            base.Type,
		CredentialsHash: supplierCredentialsHash(base.Credentials),
		ProxyHash:       supplierProxyHash(base.ProxyMode, base.resolvedProxy),
		AssignedProxyID: 21,
		SupportedModels: base.SupportedModels,
		IssuedAtUnix:    now.Unix(),
		ExpiresAtUnix:   now.Add(10 * time.Minute).Unix(),
	})
	require.NoError(t, err)
	base.TestToken = token
	_, parsedAssignedProxyID, err := svc.validateSupplierTestTokenWithProxy(42, "create", 0, base, base.SupportedModels)
	require.NoError(t, err)
	require.NotNil(t, parsedAssignedProxyID)
	require.Equal(t, int64(21), *parsedAssignedProxyID)
}

func TestResolveOAuthProxy(t *testing.T) {
	ctx := context.Background()
	repo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 30, Name: "sys-oauth", Protocol: "http", Host: "30.30.30.30", Port: 8080, Status: StatusActive}, AccountCount: 0},
		},
	}

	p, err := resolveOAuthProxy(ctx, repo, nil)
	require.NoError(t, err)
	require.Nil(t, p)

	p, err = resolveOAuthProxy(ctx, repo, int64Ptr(ProxyIDClear))
	require.NoError(t, err)
	require.Nil(t, p)

	p, err = resolveOAuthProxy(ctx, repo, int64Ptr(ProxyIDAuto))
	require.NoError(t, err)
	require.NotNil(t, p)
	require.Equal(t, int64(30), p.ID)

	p, err = resolveOAuthProxy(ctx, repo, int64Ptr(30))
	require.NoError(t, err)
	require.NotNil(t, p)
	require.Equal(t, int64(30), p.ID)
}
