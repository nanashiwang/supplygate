//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAntigravityPlatformFallback(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	vault := &service.SupplyVault{Encryptor: &AESEncryptor{key: make([]byte, 32)}}
	repo := NewAccountRepository(client, integrationDB, nil, vault)
	group, err := client.Group.Create().SetName("native-fallback-group").SetPlatform(service.PlatformAntigravity).SetStatus(service.StatusActive).Save(ctx)
	require.NoError(t, err)
	a := &service.Account{
		Name: "native-fallback", Platform: service.PlatformAntigravity, Type: service.AccountTypeAPIKey,
		OwnerType: service.AccountOwnerTypePlatform, ApprovalStatus: service.AccountApprovalStatusApproved,
		Status: service.StatusActive, Concurrency: 10000, Priority: 10000, SupportedModels: []string{"gemini-4-neon"},
		Credentials: map[string]any{"base_url": "https://example.com", "api_key": "test-secret"},
		Extra:       map[string]any{service.AntigravityFallbackKey: true, "mixed_scheduling": true},
	}
	require.NoError(t, repo.Create(ctx, a))
	require.NoError(t, repo.BindGroups(ctx, a.ID, []int64{group.ID}))
	saved, err := repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	require.NotContains(t, saved.Credentials, "api_key")
	require.Equal(t, "test-secret", saved.GetCredential("api_key"))
	check := func(pool, mode string, supplierID int64, n int) {
		t.Helper()
		rows, page, err := repo.ListSupplierAccounts(ctx, pagination.PaginationParams{Page: 1, PageSize: 10}, service.SupplierAccountListFilters{
			Search: a.Name, Pool: pool, SupplyMode: mode, SupplierID: supplierID,
		})
		require.NoError(t, err)
		require.Len(t, rows, n)
		require.EqualValues(t, n, page.Total)
	}
	check("candidate", service.SupplyModeSubscription, 0, 1)
	check("candidate", service.SupplyModeAPI, 0, 0)
	check("candidate", "", 1, 0)
	check("", "", 0, 0)
	require.False(t, saved.IsSchedulable())
	require.NoError(t, repo.UpdateExtra(ctx, saved.ID, map[string]any{"fallback_tested_at": "2026-12-01T00:00:00Z"}))
	saved, err = repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	saved.Schedulable = true
	require.NoError(t, repo.ChangeSupplyPool(ctx, []*service.Account{saved}))
	check("dispatch", service.SupplyModeSubscription, 0, 1)
	check("candidate", "", 0, 0)
	cache := NewSchedulerCache(testRedis(t)).(*schedulerCache)
	cache.vault = vault
	bucket := service.SchedulerBucket{GroupID: group.ID, Platform: service.PlatformAntigravity, Mode: service.SchedulerModeSingle}
	require.NoError(t, cache.SetSnapshot(ctx, bucket, []service.Account{*saved}))
	meta, hit, err := cache.GetSnapshot(ctx, bucket)
	require.NoError(t, err)
	require.True(t, hit)
	require.Len(t, meta, 1)
	require.True(t, meta[0].IsAntigravitySubscriptionFallback())
	require.True(t, meta[0].IsMixedSchedulingEnabled())
	require.True(t, meta[0].IsSchedulable())
	require.Empty(t, meta[0].GetCredential("api_key"))
	require.True(t, meta[0].IsModelSupported("gemini-4-neon"))
	full, err := cache.GetAccount(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, "test-secret", full.GetCredential("api_key"))
	parked, err := repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	parked.Schedulable = false
	require.NoError(t, repo.ChangeSupplyPool(ctx, []*service.Account{parked}))
	check("candidate", "", 0, 1)
}
