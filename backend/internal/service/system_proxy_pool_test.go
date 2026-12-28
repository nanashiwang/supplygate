//go:build unit

package service

import (
	"context"
	"encoding/base64"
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
		status  *string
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
	var statusCopy *string
	if updates.Status != nil {
		s := *updates.Status
		statusCopy = &s
	}
	r.bulkCalls = append(r.bulkCalls, struct {
		ids     []int64
		proxyID *int64
		status  *string
	}{
		ids:     append([]int64(nil), ids...),
		proxyID: pidCopy,
		status:  statusCopy,
	})
	return int64(len(ids)), nil
}

type noopBase64Encryptor struct{}

func (noopBase64Encryptor) Encrypt(plaintext string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(plaintext)), nil
}

func (noopBase64Encryptor) Decrypt(ciphertext string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	return string(raw), err
}

func TestIsSupplierScopedProxyName(t *testing.T) {
	require.True(t, IsSupplierScopedProxyName("供号#42 · socks5://1.2.3.4:1080"))
	require.True(t, IsSupplierScopedProxyName("供号#1 · http://proxy.example.com:8080"))
	require.False(t, IsSupplierScopedProxyName("US-Node-01"))
	require.False(t, IsSupplierScopedProxyName("供号# · socks5://1.2.3.4:1080"))
	require.False(t, IsSupplierScopedProxyName("供号#abc · socks5://1.2.3.4:1080"))
	require.False(t, IsSupplierScopedProxyName("供号#42"))
}

func TestSystemProxyPool_FiltersAndPrefersReuse(t *testing.T) {
	ctx := context.Background()
	repo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 1, Name: "供号#99 · socks5://9.9.9.9:1080", Protocol: "socks5", Host: "9.9.9.9", Port: 1080, Status: StatusActive, UsedAccountCount: 0}, AccountCount: 0},
			{Proxy: Proxy{ID: 2, Name: "inactive-node", Protocol: "socks5", Host: "2.2.2.2", Port: 1080, Status: StatusDisabled, UsedAccountCount: 0}, AccountCount: 0},
			{Proxy: Proxy{ID: 3, Name: "failed-node", Protocol: "socks5", Host: "3.3.3.3", Port: 1080, Status: StatusActive, UsedAccountCount: 0}, AccountCount: 0},
			{Proxy: Proxy{ID: 4, Name: "us-busy", Protocol: "socks5", Host: "4.4.4.4", Port: 1080, Status: StatusActive, UsedAccountCount: 2}, AccountCount: 2},
			{Proxy: Proxy{ID: 5, Name: "us-fast", Protocol: "socks5", Host: "5.5.5.5", Port: 1080, Status: StatusActive, UsedAccountCount: 1}, AccountCount: 1},
			{Proxy: Proxy{ID: 6, Name: "us-slow", Protocol: "socks5", Host: "6.6.6.6", Port: 1080, Status: StatusActive, UsedAccountCount: 1}, AccountCount: 1},
			{Proxy: Proxy{ID: 7, Name: "us-unprobed", Protocol: "socks5", Host: "7.7.7.7", Port: 1080, Status: StatusActive, UsedAccountCount: 1}, AccountCount: 1},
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

	// Reuse the busiest IP first. For equal usage, prefer quality and latency.
	gotIDs := make([]int64, 0, 4)
	for i := 0; i < 4; i++ {
		p, err := pool.PickOne(ctx, PlatformOpenAI)
		require.NoError(t, err)
		require.NotNil(t, p)
		gotIDs = append(gotIDs, p.ID)
	}
	require.Equal(t, []int64{4, 5, 6, 7}, gotIDs)

	// A second vendor can share a proxy used in the same batch.
	now = now.Add(10 * time.Second)
	picked, err := pool.PickMany(ctx, []string{PlatformOpenAI, PlatformOpenAI, PlatformOpenAI, PlatformOpenAI, PlatformAnthropic})
	require.NoError(t, err)
	require.Len(t, picked, 5)
	counts := map[int64]int{}
	for _, p := range picked {
		require.NotEqual(t, int64(1), p.ID, "supplier-scoped proxy must never be selected")
		require.NotEqual(t, int64(2), p.ID, "disabled proxy must never be selected")
		require.NotEqual(t, int64(3), p.ID, "probe-failed proxy must never be selected")
		counts[p.ID]++
	}
	require.Equal(t, 2, counts[5])
	require.Equal(t, 1, counts[6])
	require.Equal(t, 1, counts[7])
	require.Equal(t, 1, counts[4])
}

func TestSystemProxyPool_GlobalLifetimeCapOfThree(t *testing.T) {
	ctx := context.Background()
	repo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			// Already used by 3 accounts historically (even with 0 active right now!) -> contaminated, skipped.
			{Proxy: Proxy{ID: 10, Name: "us-contaminated", Protocol: "socks5", Host: "10.0.0.1", Port: 1080, Status: StatusActive, UsedAccountCount: 3}, AccountCount: 0},
			// Used by 1 account historically (0 active right now) -> 2 remaining lifetime slots.
			{Proxy: Proxy{ID: 11, Name: "us-clean", Protocol: "socks5", Host: "10.0.0.2", Port: 1080, Status: StatusActive, UsedAccountCount: 1}, AccountCount: 0},
		},
	}
	pool := NewSystemProxyPool(repo, nil)
	now := time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)
	pool.nowFn = func() time.Time { return now }

	// Failed PickMany asking for 3 when only 2 lifetime slots remain returns nil AND
	// must NOT pollute reservations, so subsequent PickMany(2) still succeeds.
	tooMany, err := pool.PickMany(ctx, []string{PlatformOpenAI, PlatformGemini, PlatformAnthropic})
	require.NoError(t, err)
	require.Nil(t, tooMany)

	// Two consecutive PickOne calls succeed on proxy 11 (used: 1 -> 2 -> 3), never picking contaminated proxy 10.
	p1, err := pool.PickOne(ctx, PlatformOpenAI)
	require.NoError(t, err)
	require.NotNil(t, p1)
	require.Equal(t, int64(11), p1.ID)

	p2, err := pool.PickOne(ctx, PlatformGemini)
	require.NoError(t, err)
	require.NotNil(t, p2)
	require.Equal(t, int64(11), p2.ID)

	// 3rd call hits the global lifetime cap (3/3) and returns nil.
	p3, err := pool.PickOne(ctx, PlatformAnthropic)
	require.NoError(t, err)
	require.Nil(t, p3)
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
	p, err := pool.PickOne(ctx, PlatformOpenAI)
	require.NoError(t, err)
	require.Nil(t, p)
}

func TestCreateAccountConcurrency(t *testing.T) {
	svc := &adminServiceImpl{accountRepo: &recordingAccountRepoForProxyAuto{}}
	for _, tc := range []struct {
		limit *int
		want  int
	}{{nil, 10000}, {new(0), 0}, {new(7), 7}} {
		a, err := svc.CreateAccount(t.Context(), &CreateAccountInput{
			Name: "test", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
			ProxyID: int64Ptr(ProxyIDClear), SkipDefaultGroupBind: true, Concurrency: tc.limit,
		})
		require.NoError(t, err)
		require.Equal(t, tc.want, a.Concurrency)
	}
}

func TestAdminService_AutoMatchProxy_CreateUpdateBulk_LifetimeCapAndRelease(t *testing.T) {
	ctx := context.Background()
	proxyRepo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 10, Name: "sys-1", Protocol: "socks5", Host: "10.10.10.1", Port: 1080, Status: StatusActive, UsedAccountCount: 0}, AccountCount: 0},
			{Proxy: Proxy{ID: 11, Name: "sys-2", Protocol: "socks5", Host: "10.10.10.2", Port: 1080, Status: StatusActive, UsedAccountCount: 0}, AccountCount: 0},
			{Proxy: Proxy{ID: 12, Name: "供号#7 · socks5://8.8.8.8:1080", Protocol: "socks5", Host: "8.8.8.8", Port: 1080, Status: StatusActive, UsedAccountCount: 0}, AccountCount: 0},
		},
	}
	accountRepo := &recordingAccountRepoForProxyAuto{}
	svc := &adminServiceImpl{
		accountRepo: accountRepo,
		proxyRepo:   proxyRepo,
	}

	// These sequential account edits simulate separate operations, not parallel reservations.
	svc.getSystemProxyPool().reservationTTL = 0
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

	// 2. The first IP is occupied by this vendor.
	proxyRepo.proxies[0].PlatformAccountCounts = map[string]int64{PlatformOpenAI: 1}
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
		1: {ID: 1, Name: "acc-1", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "sk-old"}, ProxyID: int64Ptr(10), Status: StatusActive},
	}
	updated, err := svc.UpdateAccount(ctx, 1, &UpdateAccountInput{
		ProxyID: int64Ptr(ProxyIDAuto),
	})
	require.NoError(t, err)
	require.NotNil(t, updated.ProxyID)
	require.Equal(t, int64(11), *updated.ProxyID)

	proxyRepo.proxies[0].PlatformAccountCounts = nil
	// 5. UpdateAccount disabling an account releases proxy_id even if the form also sends the old proxy_id.
	accountRepo.getByIDAccounts[1] = &Account{
		ID: 1, Name: "acc-1", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-old"}, ProxyID: int64Ptr(10), Status: StatusActive,
	}
	disabledAcc, err := svc.UpdateAccount(ctx, 1, &UpdateAccountInput{
		Status:  StatusDisabled,
		ProxyID: int64Ptr(10),
	})
	require.NoError(t, err)
	require.Equal(t, StatusDisabled, disabledAcc.Status)
	require.Nil(t, disabledAcc.ProxyID)

	// 6. Re-enabling a disabled account without specifying ProxyID auto-assigns a system proxy.
	accountRepo.getByIDAccounts[1] = &Account{
		ID: 1, Name: "acc-1", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-old"}, ProxyID: nil, Status: StatusDisabled,
	}
	reenabled, err := svc.UpdateAccount(ctx, 1, &UpdateAccountInput{
		Status: StatusActive,
	})
	require.NoError(t, err)
	require.Equal(t, StatusActive, reenabled.Status)
	require.NotNil(t, reenabled.ProxyID)

	// 7. Replacing API Key on an active account releases old proxy 10, sets ProxyKeyReplaced,
	//    and rotates to 11 even when the form leaves proxy_id=10 untouched.
	accountRepo.getByIDAccounts[1] = &Account{
		ID: 1, Name: "acc-1", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-old"}, ProxyID: int64Ptr(10), Status: StatusActive,
	}
	rotatedByKey, err := svc.UpdateAccount(ctx, 1, &UpdateAccountInput{
		Credentials: map[string]any{"api_key": "sk-new"},
		ProxyID:     int64Ptr(10),
	})
	require.NoError(t, err)
	require.True(t, rotatedByKey.ProxyKeyReplaced)
	require.NotNil(t, rotatedByKey.ProxyID)
	require.Equal(t, int64(11), *rotatedByKey.ProxyID)

	// 8. Pool exhausted (UsedAccountCount == 3 even with AccountCount == 1):
	//    - Auto-match MUST fail for BOTH OpenAI AND Anthropic (global cross-platform lifetime cap).
	exhaustedPoolRepo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 10, Name: "sys-1", Protocol: "socks5", Host: "10.10.10.1", Port: 1080, Status: StatusActive, UsedAccountCount: 3}, AccountCount: 1},
		},
	}
	exhaustedSvc := &adminServiceImpl{
		accountRepo: accountRepo,
		proxyRepo:   exhaustedPoolRepo,
	}
	_, err = exhaustedSvc.CreateAccount(ctx, &CreateAccountInput{
		Name:                 "openai-auto-blocked",
		Platform:             PlatformOpenAI,
		Type:                 AccountTypeAPIKey,
		Credentials:          map[string]any{"api_key": "sk-full"},
		SkipDefaultGroupBind: true,
	})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")

	_, err = exhaustedSvc.CreateAccount(ctx, &CreateAccountInput{
		Name:                 "claude-also-blocked",
		Platform:             PlatformAnthropic,
		Type:                 AccountTypeAPIKey,
		Credentials:          map[string]any{"api_key": "sk-ant"},
		SkipDefaultGroupBind: true,
	})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")

	// Replacing Key when the only proxy is already at 3/3 lifetime uses MUST fail (never reuses polluted IP).
	accountRepo.getByIDAccounts[1] = &Account{
		ID: 1, Name: "acc-1", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-old"}, ProxyID: int64Ptr(10), Status: StatusActive,
	}
	_, err = exhaustedSvc.UpdateAccount(ctx, 1, &UpdateAccountInput{
		Credentials: map[string]any{"api_key": "sk-new"},
		ProxyID:     int64Ptr(10),
	})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")

	// Manual assignment is checked under the database lock too.
	_, err = exhaustedSvc.CreateAccount(ctx, &CreateAccountInput{
		Name: "manual", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, ProxyID: int64Ptr(10), SkipDefaultGroupBind: true,
	})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")

	// 9. BulkUpdateAccounts with StatusDisabled forces ProxyIDClear (0) to release proxies.
	accountRepo.bulkCalls = nil
	_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs: []int64{101, 102},
		Status:     StatusDisabled,
	})
	require.NoError(t, err)
	require.Len(t, accountRepo.bulkCalls, 1)
	require.NotNil(t, accountRepo.bulkCalls[0].proxyID)
	require.Equal(t, ProxyIDClear, *accountRepo.bulkCalls[0].proxyID)

	// 10. BulkUpdateAccounts with ProxyIDAuto shares an IP across different vendors
	//     and refuses to bind proxies onto Gemini supplier OAuth projects.
	supplierID := int64(5)
	accountRepo.getByIDsAccounts = []*Account{
		{ID: 101, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 102, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive},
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
	bulkSvc := &adminServiceImpl{
		accountRepo: accountRepo,
		proxyRepo:   proxyRepo,
	}
	bulkRes, err := bulkSvc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs: []int64{101, 102, 103},
		ProxyID:    int64Ptr(ProxyIDAuto),
	})
	require.NoError(t, err)
	require.Equal(t, 2, bulkRes.Success)
	require.Equal(t, 1, bulkRes.Failed)
	require.Equal(t, []int64{103}, bulkRes.FailedIDs)
	require.Len(t, accountRepo.bulkCalls, 1)
	assignedByAcc := map[int64]int64{}
	for _, call := range accountRepo.bulkCalls {
		require.NotNil(t, call.proxyID)
		for _, accID := range call.ids {
			assignedByAcc[accID] = *call.proxyID
		}
	}
	require.NotZero(t, assignedByAcc[101])
	require.Equal(t, assignedByAcc[101], assignedByAcc[102])
	require.NotContains(t, assignedByAcc, int64(103))

	// 11. BulkUpdateAccounts exceeding global lifetime cap of 3 across mixed platforms fails before writing.
	accountRepo.getByIDsAccounts = []*Account{
		{ID: 201, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 202, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 203, Platform: PlatformGemini, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 204, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
	}
	oneProxySvc := &adminServiceImpl{
		accountRepo: accountRepo,
		proxyRepo: &stubSystemProxyRepo{
			proxies: []ProxyWithAccountCount{
				{Proxy: Proxy{ID: 10, Name: "sys-1", Protocol: "socks5", Host: "10.10.10.1", Port: 1080, Status: StatusActive, UsedAccountCount: 0}, AccountCount: 0},
			},
		},
	}
	accountRepo.bulkCalls = nil
	_, err = oneProxySvc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs: []int64{201, 202, 203, 204},
		ProxyID:    int64Ptr(ProxyIDAuto),
	})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")
	require.Empty(t, accountRepo.bulkCalls)

	// 12. Explicit auto-match on empty pool returns clear error for Update and BulkUpdate.
	emptySvc := &adminServiceImpl{
		accountRepo: accountRepo,
		proxyRepo:   &stubSystemProxyRepo{},
	}
	_, err = emptySvc.UpdateAccount(ctx, 1, &UpdateAccountInput{ProxyID: int64Ptr(ProxyIDAuto)})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")
	_, err = emptySvc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs: []int64{201},
		ProxyID:    int64Ptr(ProxyIDAuto),
	})
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")
}

func TestSupplierService_ResolveSystemProxy_LifetimeCapAndKeyRotation(t *testing.T) {
	ctx := context.Background()
	proxyRepo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 20, Name: "供号#12 · http://1.1.1.1:8080", Protocol: "http", Host: "1.1.1.1", Port: 8080, Status: StatusActive, UsedAccountCount: 0}, AccountCount: 0},
			{Proxy: Proxy{ID: 21, Name: "sys-a", Protocol: "socks5", Host: "21.21.21.21", Port: 1080, Status: StatusActive, UsedAccountCount: 0}, AccountCount: 0},
			{Proxy: Proxy{ID: 22, Name: "sys-b", Protocol: "socks5", Host: "22.22.22.22", Port: 1080, Status: StatusActive, UsedAccountCount: 3}, AccountCount: 1},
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
	svc.getSystemProxyPool().reservationTTL = 0

	// 1. Fresh system supply picks proxy 21 (0/3), ignoring supplier proxy (20) and exhausted proxy (22 at 3/3).
	pid, proxyEntity, err := svc.resolveSupplierSystemProxy(ctx, PlatformOpenAI, nil, nil, false)
	require.NoError(t, err)
	require.NotNil(t, pid)
	require.Equal(t, int64(21), *pid)
	require.Equal(t, "sys-a", proxyEntity.Name)

	// 2. Renewal with SAME key preserves existing healthy system proxy (22) EVEN THOUGH proxy 22
	//    is already at 3/3 lifetime uses (active accounts continue running until released).
	existing := &Account{
		ID:       88,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		ProxyID:  int64Ptr(22),
		Proxy:    &Proxy{ID: 22, Name: "sys-b", Protocol: "socks5", Host: "22.22.22.22", Port: 1080, Status: StatusActive, UsedAccountCount: 3},
		Extra:    map[string]any{"supply_proxy_mode": SupplyProxyModeSystem},
	}
	keptID, keptProxy, err := svc.resolveSupplierSystemProxy(ctx, PlatformOpenAI, existing, nil, false)
	require.NoError(t, err)
	require.NotNil(t, keptID)
	require.Equal(t, int64(22), *keptID)
	require.Equal(t, "sys-b", keptProxy.Name)

	// 3. Renewal with CHANGED key releases exhausted proxy 22 and rotates to clean proxy 21.
	rotatedID, rotatedProxy, err := svc.resolveSupplierSystemProxy(ctx, PlatformOpenAI, existing, nil, true)
	require.NoError(t, err)
	require.NotNil(t, rotatedID)
	require.Equal(t, int64(21), *rotatedID)
	require.Equal(t, "sys-a", rotatedProxy.Name)

	// 4. If the existing system proxy becomes unhealthy, same-key renewal selects a healthy clean replacement.
	cache.data[22] = &ProxyLatencyInfo{Success: false, Message: "timeout"}
	reassignedID, _, err := svc.resolveSupplierSystemProxy(ctx, PlatformOpenAI, existing, nil, false)
	require.NoError(t, err)
	require.NotNil(t, reassignedID)
	require.Equal(t, int64(21), *reassignedID)

	// 5. When all system proxies reach 3/3 lifetime uses (even with 0 active bindings),
	//    fresh supplier submission returns NO_AVAILABLE_SYSTEM_PROXY for ANY platform (no fallback to direct).
	exhaustedRepo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 21, Name: "sys-a", Protocol: "socks5", Host: "21.21.21.21", Port: 1080, Status: StatusActive, UsedAccountCount: 3}, AccountCount: 0},
		},
	}
	exhaustedSvc := NewSupplierService(nil, nil, nil, exhaustedRepo, nil, nil)
	_, _, err = exhaustedSvc.resolveSupplierSystemProxy(ctx, PlatformOpenAI, nil, nil, false)
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")

	// 6. Sealed SupplyVault key change detection works even when the existing account is expired.
	vault := &SupplyVault{Encryptor: noopBase64Encryptor{}}
	svc.vault = vault
	supplierID := int64(42)
	past := time.Now().Add(-time.Hour)
	sealedAcc := &Account{
		ID:              99,
		OwnerType:       AccountOwnerTypeSupplier,
		SupplierID:      &supplierID,
		Platform:        PlatformOpenAI,
		Type:            AccountTypeAPIKey,
		ApprovalStatus:  AccountApprovalStatusApproved,
		ExpiresAt:       &past,
		SupportedModels: []string{"gpt-6.3-astra"},
		Credentials:     map[string]any{"base_url": "https://api.openai.com", "api_key": "sk-original-key"},
	}
	require.NoError(t, vault.protect(sealedAcc))
	require.False(t, svc.supplierAccountKeyChanged(sealedAcc, SupplierAccountInput{
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-original-key"},
	}))
	require.True(t, svc.supplierAccountKeyChanged(sealedAcc, SupplierAccountInput{
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-replaced-key"},
	}))

	// 7. Signed test_token carries AssignedProxyID for create/update continuity.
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

func TestResolveOAuthProxy_LifetimeCapAndExplicitLookup(t *testing.T) {
	ctx := context.Background()
	repo := &stubSystemProxyRepo{
		proxies: []ProxyWithAccountCount{
			{Proxy: Proxy{ID: 30, Name: "sys-oauth", Protocol: "http", Host: "30.30.30.30", Port: 8080, Status: StatusActive, UsedAccountCount: 3}, AccountCount: 0},
		},
	}

	pool := NewSystemProxyPool(repo, nil)
	p, err := pool.resolveOAuthProxy(ctx, PlatformOpenAI, nil)
	require.NoError(t, err)
	require.Nil(t, p)

	p, err = pool.resolveOAuthProxy(ctx, PlatformOpenAI, int64Ptr(ProxyIDClear))
	require.NoError(t, err)
	require.Nil(t, p)

	// Auto-match blocked when the only proxy is at 3/3 lifetime uses.
	p, err = pool.resolveOAuthProxy(ctx, PlatformOpenAI, int64Ptr(ProxyIDAuto))
	require.ErrorContains(t, err, "NO_AVAILABLE_SYSTEM_PROXY")
	require.Nil(t, p)

	// An existing account may still use its explicit proxy for OAuth.
	p, err = pool.resolveOAuthProxy(ctx, PlatformOpenAI, int64Ptr(30))
	require.NoError(t, err)
	require.NotNil(t, p)
	require.Equal(t, int64(30), p.ID)
}

func TestSystemProxyPool_VendorSlotsAndReservations(t *testing.T) {
	ctx := t.Context()
	repo := &stubSystemProxyRepo{proxies: []ProxyWithAccountCount{
		{Proxy: Proxy{ID: 1, Status: StatusActive}},
		{Proxy: Proxy{ID: 2, Status: StatusActive, UsedAccountCount: 1}, AccountCount: 1, PlatformAccountCounts: map[string]int64{PlatformOpenAI: 1}},
	}}
	pool := NewSystemProxyPool(repo, nil)
	google, err := pool.PickOne(ctx, PlatformAntigravity)
	require.NoError(t, err)
	require.Equal(t, int64(2), google.ID, "prefer an IP in use by a different provider")
	gemini, err := pool.PickOne(ctx, PlatformGemini)
	require.NoError(t, err)
	require.Equal(t, int64(1), gemini.ID)
	// The first Google reservation was persisted while its TTL was still live.
	repo.proxies[1].PlatformAccountCounts[PlatformAntigravity] = 1
	repo.proxies[1].AccountCount = 2
	repo.proxies[1].UsedAccountCount = 2
	claude, err := pool.PickOne(ctx, PlatformAnthropic)
	require.NoError(t, err)
	require.Equal(t, int64(2), claude.ID, "a persisted reservation must not count twice")
	gpt, err := pool.PickOne(ctx, PlatformOpenAI)
	require.NoError(t, err)
	require.Equal(t, int64(1), gpt.ID)
	_, ok, err := pool.checkBinding(ctx, 2, PlatformGemini, nil, false)
	require.NoError(t, err)
	require.False(t, ok, "a different Google account has already bound this IP")
}

func TestSystemProxyPool_ConstrainedBatch(t *testing.T) {
	repo := &stubSystemProxyRepo{proxies: []ProxyWithAccountCount{
		{Proxy: Proxy{ID: 1, Status: StatusActive, UsedAccountCount: 2}, AccountCount: 1, PlatformAccountCounts: map[string]int64{PlatformOpenAI: 1}},
		{Proxy: Proxy{ID: 2, Status: StatusActive, UsedAccountCount: 1}, AccountCount: 1, PlatformAccountCounts: map[string]int64{PlatformGemini: 1}},
	}}
	pool := NewSystemProxyPool(repo, nil)
	tooMany, err := pool.PickMany(t.Context(), []string{PlatformGemini, PlatformAntigravity})
	require.NoError(t, err)
	require.Nil(t, tooMany)
	// Claude fits either IP but must leave the only available Google slot free.
	batch, err := pool.PickMany(t.Context(), []string{PlatformAnthropic, PlatformAntigravity})
	require.NoError(t, err)
	require.Len(t, batch, 2)
	require.Equal(t, int64(2), batch[0].ID)
	require.Equal(t, int64(1), batch[1].ID)
}

func TestSystemProxyPool_SupplierPreflightCannotSwitchOrStealSlot(t *testing.T) {
	repo := &stubSystemProxyRepo{proxies: []ProxyWithAccountCount{
		{Proxy: Proxy{ID: 1, Status: StatusActive, UsedAccountCount: 1}, AccountCount: 1, PlatformAccountCounts: map[string]int64{PlatformGemini: 1}},
		{Proxy: Proxy{ID: 2, Status: StatusActive}},
	}}
	svc := NewSupplierService(nil, nil, nil, repo, nil, nil)
	_, _, err := svc.resolveSupplierSystemProxy(t.Context(), PlatformAntigravity, nil, int64Ptr(1), false)
	require.ErrorIs(t, err, ErrSupplySystemProxyFull)
	repo.proxies = repo.proxies[:1]
	current := &Account{ID: 42, Platform: PlatformGemini, ProxyID: int64Ptr(1), Proxy: &repo.proxies[0].Proxy}
	_, _, err = svc.resolveSupplierSystemProxy(t.Context(), PlatformGemini, current, nil, true)
	require.ErrorIs(t, err, ErrSupplySystemProxyFull, "a new key cannot reuse its vendor's IP")
	_, _, err = svc.resolveSupplierSystemProxy(t.Context(), PlatformGemini, current, current.ProxyID, true)
	require.ErrorIs(t, err, ErrSupplySystemProxyFull)
	repo.proxies[0].UsedAccountCount = MaxSystemProxyLifetimeUses
	id, _, err := svc.resolveSupplierSystemProxy(t.Context(), PlatformGemini, current, current.ProxyID, false)
	require.NoError(t, err)
	require.Equal(t, int64(1), *id)
}

func TestSystemProxyPool_HistoryOutlivesBinding(t *testing.T) {
	ctx := t.Context()
	repo := &stubSystemProxyRepo{proxies: []ProxyWithAccountCount{
		{Proxy: Proxy{ID: 1, Status: StatusActive, Host: "192.0.2.1"}},
		{Proxy: Proxy{ID: 2, Status: StatusActive, Host: "192.0.2.2", UsedAccountCount: 1}, UsedVendors: []string{PlatformGemini}},
		{Proxy: Proxy{ID: 3, Status: StatusActive, Host: "192.0.2.2", Port: 9000, UsedAccountCount: 1}, UsedVendors: []string{PlatformGemini}},
		{Proxy: Proxy{ID: 4, Status: StatusActive, Host: "192.0.2.4", UsedAccountCount: 2}, HistoryIncomplete: true},
	}}
	pool := NewSystemProxyPool(repo, nil)
	_, ok, err := pool.checkBinding(ctx, 2, PlatformAntigravity, nil, false)
	require.NoError(t, err)
	require.False(t, ok)
	tooMany, err := pool.PickMany(ctx, []string{PlatformOpenAI, PlatformOpenAI, PlatformOpenAI})
	require.NoError(t, err)
	require.Nil(t, tooMany)
	picked, err := pool.PickMany(ctx, []string{PlatformOpenAI, PlatformAnthropic, PlatformAntigravity})
	require.NoError(t, err)
	require.Len(t, picked, 3)
	require.Equal(t, int64(2), picked[0].ID)
	require.Equal(t, int64(2), picked[1].ID)
	require.Equal(t, int64(1), picked[2].ID)
	blocked, err := pool.PickOne(ctx, PlatformGemini)
	require.NoError(t, err)
	require.Nil(t, blocked)
}
