//go:build unit

package service

import (
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func nativeGeminiFallback() Account {
	return Account{
		ID: 5, Platform: PlatformAntigravity, Type: AccountTypeAPIKey, OwnerType: AccountOwnerTypePlatform,
		ApprovalStatus: AccountApprovalStatusApproved, Priority: 10000, Concurrency: 10000, Schedulable: true, Status: StatusActive,
		Extra:           map[string]any{AntigravityFallbackKey: true, "mixed_scheduling": true, "fallback_tested_at": "2026-12-01T00:00:00Z"},
		SupportedModels: []string{"gemini-4-neon", "gemini-4-carbon"},
		Credentials:     map[string]any{"base_url": "https://example.com", "api_key": "test-secret"},
	}
}

func TestAntigravityPlatformFallbackScope(t *testing.T) {
	a := nativeGeminiFallback()
	require.Equal(t, PoolScopeAntigravitySubscription, EffectiveAccountPoolScope(&a))
	require.Empty(t, a.SupplyMode())
	require.False(t, MatchesPoolScopes(WithPoolScopes(t.Context(), []string{PoolScopeGeminiAPI}), &a))
	require.Equal(t, "https://example.com", a.GetGeminiBaseURL(""))
	require.Equal(t, "gemini-4-neon", mapAntigravityModel(&a, "gemini-4-neon"))
	for _, m := range []string{"gemini-4-argon", "gemini-2.5-pro", "claude-sonnet-4-5"} {
		require.Empty(t, mapAntigravityModel(&a, m))
	}
	delete(a.Extra, "fallback_tested_at")
	require.False(t, a.IsSchedulable())
	delete(a.Extra, AntigravityFallbackKey)
	require.Equal(t, "https://example.com/antigravity", a.GetGeminiBaseURL(""))
	require.NotEqual(t, PoolScopeAntigravitySubscription, EffectiveAccountPoolScope(&a))
	a.Extra[AntigravityFallbackKey] = true
	a.OwnerType = AccountOwnerTypeSupplier
	require.False(t, a.IsAntigravitySubscriptionFallback())
}

func TestAntigravityPlatformFallbackRecovery(t *testing.T) {
	fallback := nativeGeminiFallback()
	sub := Account{ID: 3, Platform: PlatformAntigravity, Type: AccountTypeOAuth, OwnerType: AccountOwnerTypePlatform,
		Status: StatusActive, Priority: 50, Schedulable: true, Concurrency: 10000, Extra: map[string]any{"mixed_scheduling": true},
		Credentials: map[string]any{"model_mapping": map[string]any{"gemini-4-neon": "gemini-4-neon"}}}
	repo := &mockAccountRepoForPlatform{accounts: []Account{fallback, sub}, accountsByID: map[int64]*Account{}}
	for i := range repo.accounts {
		repo.accountsByID[repo.accounts[i].ID] = &repo.accounts[i]
	}
	cache := &mockGatewayCacheForPlatform{sessionBindings: map[string]int64{}}
	svc := &GatewayService{accountRepo: repo, cache: cache, cfg: testConfig()}
	ctx := WithPoolScopes(WithAllPoolScheduling(t.Context()), []string{PoolScopeAntigravitySubscription})
	selectID := func(excluded map[int64]struct{}) int64 {
		t.Helper()
		got, err := svc.selectAccountForModelWithPlatform(ctx, nil, "test-session", "gemini-4-neon", excluded, PlatformAntigravity)
		require.NoError(t, err)
		return got.ID
	}
	require.Equal(t, sub.ID, selectID(nil))
	require.Equal(t, fallback.ID, selectID(map[int64]struct{}{sub.ID: {}}))
	cache.sessionBindings["test-session"] = fallback.ID
	require.Equal(t, sub.ID, selectID(nil))
}

func TestAntigravityPlatformFallbackVault(t *testing.T) {
	vault := &SupplyVault{Encryptor: testGrantCodec{}}
	a := nativeGeminiFallback()
	require.NoError(t, vault.ProtectAntigravityFallback(&a))
	require.NotContains(t, a.Credentials, "api_key")
	require.Equal(t, "test-secret", a.GetCredential("api_key"))
	a.Credentials["base_url"] = "https://other.example.com"
	require.Empty(t, a.GetCredential("api_key"))
	a.Credentials["base_url"] = "https://example.com"
	a.SupportedModels = []string{"gemini-4-carbon"}
	require.Empty(t, a.GetCredential("api_key"))
	for _, models := range [][]string{nil, {"gemini-*"}, {"gemini-4-argon"}, {"claude-3"}} {
		invalid := nativeGeminiFallback()
		invalid.SupportedModels = models
		require.Error(t, vault.ProtectAntigravityFallback(&invalid))
	}
}

func TestAntigravityPlatformFallbackProbe(t *testing.T) {
	svc := &AccountTestService{}
	for _, data := range []string{"<html/>", "data: [DONE]\n", "data: {\"error\":{\"status\":\"UNAVAILABLE\"}}\n"} {
		c, _ := newTestContext()
		require.Error(t, svc.readGeminiTestStream(c, strings.NewReader(data), true))
	}
	c, _ := newTestContext()
	require.NoError(t, svc.readGeminiTestStream(c, strings.NewReader("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"OK\"}]}}]}\n"), true))
}
