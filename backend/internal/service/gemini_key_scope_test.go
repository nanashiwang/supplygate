//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/stretchr/testify/require"
)

type geminiPoolKeyRepo struct{ stubAPIKeyRepoForPoolTest }

func (r *geminiPoolKeyRepo) Create(ctx context.Context, key *APIKey) error {
	key.ID = 7
	return r.Update(ctx, key)
}

func TestGeminiAdminKeySupplyPools(t *testing.T) {
	const model = "gemini-4-argon"
	supply, _ := sampleCatalog()
	supply.geminiSubscription, supply.antigravity = &supplyOAuth{}, &supplyAntigravity{}
	g := sampleQuote()
	g.Model, g.Mode, g.Discount = model, SupplyModeSubscription, floatPtr(0.29)
	g.Channel, g.Platform, g.Auth, g.BaseURL = "Gemini", PlatformGemini, "gemini_oauth", geminicli.GeminiCliBaseURL
	ag := g
	ag.Channel, ag.Platform, ag.Auth, ag.BaseURL = "Antigravity", PlatformAntigravity, "refresh_token", supplyAntigravityBaseURL
	revision := submitCatalog(t, supply, 0, g, ag)
	account := func(id int64, q SupplyQuote) Account {
		supplierID := int64(42)
		a := Account{
			ID: id, Platform: q.Platform, Type: AccountTypeOAuth, OwnerType: AccountOwnerTypeSupplier, SupplierID: &supplierID,
			Status: StatusActive, Schedulable: true, ApprovalStatus: AccountApprovalStatusApproved, Concurrency: 2,
			SupportedModels: []string{model}, AccountGroups: []AccountGroup{{GroupID: 100 + id}},
			Credentials: map[string]any{"base_url": q.BaseURL, sealedSupplyKey: "fixture"},
			Extra:       map[string]any{"supply_mode": q.Mode, "supply_channel": q.Channel},
		}
		if q.Platform == PlatformGemini {
			a.Credentials["oauth_type"], a.Credentials["project_id"] = "google_one", "test-project"
		} else {
			a.Extra["mixed_scheduling"] = true
		}
		require.True(t, a.IsSchedulable())
		return a
	}
	gemini, antigravity := account(1, g), account(2, ag)
	repo := &mockAccountRepoForGemini{accounts: []Account{gemini, antigravity}, accountsByID: map[int64]*Account{1: &gemini, 2: &antigravity}}
	for _, path := range []string{"batch", "fallback", "compat"} {
		t.Run(path, func(t *testing.T) {
			cfg := testConfig()
			cfg.Gateway.Scheduling.LoadBatchEnabled = path == "batch"
			cache := &mockGatewayCacheForGemini{}
			gateway := &GatewayService{
				accountRepo: repo, cache: cache, cfg: cfg,
				settingService:     supply.settingService,
				concurrencyService: NewConcurrencyService(&mockConcurrencyCache{}),
			}
			compat := &GeminiMessagesCompatService{accountRepo: repo, cache: cache, cfg: cfg}
			admin := &User{ID: 1, Role: RoleAdmin, Status: StatusActive}
			keys := &APIKeyService{cfg: cfg, userRepo: &stubUserRepoForKeyTest{user: admin}, apiKeyRepo: &geminiPoolKeyRepo{}}
			key, err := keys.Create(t.Context(), admin.ID, CreateAPIKeyRequest{Name: "test"})
			require.NoError(t, err)
			selectAccount := func() (*Account, error) {
				ctx := WithDefaultPlatform(WithPoolScopes(WithAllPoolScheduling(t.Context()), key.PoolScopes), PlatformGemini)
				if path == "compat" {
					return compat.SelectAccountForModel(ctx, key.GroupID, "session", model)
				}
				result, err := gateway.SelectAccountWithLoadAwareness(ctx, key.GroupID, "session", model, nil, "", 0)
				if err != nil {
					return nil, err
				}
				require.True(t, result.Acquired)
				defer result.ReleaseFunc()
				require.NotNil(t, result.Account.supplyOffer)
				require.Equal(t, revision, result.Account.supplyOffer.revision)
				require.Equal(t, 0.29, *result.Account.supplyOffer.quote.Discount)
				require.Equal(t, result.Account.Platform, result.Account.supplyOffer.quote.Platform)
				return result.Account, nil
			}
			setScope := func(scopes ...string) {
				t.Helper()
				key, err = keys.Update(t.Context(), key.ID, admin.ID, UpdateAPIKeyRequest{HasPoolScopes: true, PoolScopes: scopes})
				require.NoError(t, err)
			}
			_, err = selectAccount()
			require.NoError(t, err)
			for _, scope := range []string{PoolScopeAntigravitySubscription, PoolScopeGeminiSubscription, PoolScopeAntigravitySubscription} {
				setScope(scope)
				got, err := selectAccount()
				require.NoError(t, err, scope)
				require.Equal(t, scope, EffectiveAccountPoolScope(got))
			}
			setScope(PoolScopeGeminiSubscription, PoolScopeAntigravitySubscription)
			_, err = selectAccount()
			require.NoError(t, err)
			setScope(PoolScopeGeminiAPI)
			_, err = selectAccount()
			require.Error(t, err)
		})
	}
}

func TestGeminiPoolScopeRecheckedAfterHydration(t *testing.T) {
	ctx := WithPoolScopes(t.Context(), []string{PoolScopeGeminiSubscription})
	selected := &Account{ID: 1, Platform: PlatformGemini, Type: AccountTypeOAuth}
	cache := &snapshotHydrationCache{accounts: map[int64]*Account{
		1: {ID: 1, Platform: PlatformGemini, Type: AccountTypeAPIKey},
	}}
	scheduler := NewSchedulerSnapshotService(cache, nil, nil, nil, nil)
	gateway := &GatewayService{schedulerSnapshot: scheduler}
	released := 0
	result, err := gateway.newSelectionResult(ctx, selected, true, func() { released++ }, nil)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	require.Nil(t, result)
	require.Equal(t, 1, released)

	compat := &GeminiMessagesCompatService{schedulerSnapshot: scheduler}
	got, err := compat.hydrateSelectedAccount(ctx, selected)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	require.Nil(t, got)
}
