//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeAndValidatePoolScopes(t *testing.T) {
	empty, err := NormalizeAndValidatePoolScopes(nil)
	require.NoError(t, err)
	require.Nil(t, empty)

	empty2, err := NormalizeAndValidatePoolScopes([]string{})
	require.NoError(t, err)
	require.Nil(t, empty2)

	normalized, err := NormalizeAndValidatePoolScopes([]string{
		" OPENAI:API ",
		"anthropic:subscription",
		"openai:api",
		"gemini:subscription",
	})
	require.NoError(t, err)
	require.Equal(t, []string{
		PoolScopeAnthropicSubscription,
		PoolScopeGeminiSubscription,
		PoolScopeOpenAIAPI,
	}, normalized)

	for _, invalid := range [][]string{
		{"antigravity:api"},
		{"anthropic:unknown"},
		{""},
		{"openai"},
	} {
		_, err := NormalizeAndValidatePoolScopes(invalid)
		require.ErrorIs(t, err, ErrInvalidPoolScope, "expected invalid for %v", invalid)
	}
}

func TestEffectiveAccountPoolScopeAndFiltering(t *testing.T) {
	claudeSub := Account{
		ID:        1,
		Platform:  PlatformAnthropic,
		Type:      AccountTypeAPIKey,
		OwnerType: AccountOwnerTypeSupplier,
		Extra:     map[string]any{"supply_mode": SupplyModeSubscription},
	}
	claudeAPI := Account{
		ID:        2,
		Platform:  PlatformAnthropic,
		Type:      AccountTypeAPIKey,
		OwnerType: AccountOwnerTypeSupplier,
		Extra:     map[string]any{"supply_mode": SupplyModeAPI},
	}
	openaiLegacyOAuth := Account{
		ID:        3,
		Platform:  PlatformOpenAI,
		Type:      AccountTypeOAuth,
		OwnerType: AccountOwnerTypePlatform,
	}
	openaiLegacyAPI := Account{
		ID:        4,
		Platform:  PlatformOpenAI,
		Type:      AccountTypeAPIKey,
		OwnerType: AccountOwnerTypePlatform,
	}
	geminiSub := Account{
		ID:        5,
		Platform:  PlatformGemini,
		Type:      AccountTypeOAuth,
		OwnerType: AccountOwnerTypeSupplier,
		Extra:     map[string]any{"supply_mode": SupplyModeSubscription},
	}
	antigravity := Account{
		ID:       6,
		Platform: PlatformAntigravity,
		Type:     AccountTypeOAuth,
	}

	require.Equal(t, PoolScopeAnthropicSubscription, EffectiveAccountPoolScope(&claudeSub))
	require.Equal(t, PoolScopeAnthropicAPI, EffectiveAccountPoolScope(&claudeAPI))
	require.Equal(t, PoolScopeOpenAISubscription, EffectiveAccountPoolScope(&openaiLegacyOAuth))
	require.Equal(t, PoolScopeOpenAIAPI, EffectiveAccountPoolScope(&openaiLegacyAPI))
	require.Equal(t, PoolScopeGeminiSubscription, EffectiveAccountPoolScope(&geminiSub))

	all := []Account{claudeSub, claudeAPI, openaiLegacyOAuth, openaiLegacyAPI, geminiSub, antigravity}

	scopes, err := NormalizeAndValidatePoolScopes([]string{"antigravity:subscription"})
	require.NoError(t, err)
	require.Equal(t, []string{PoolScopeAntigravitySubscription}, scopes)
	require.Equal(t, []Account{antigravity}, FilterAccountsByPoolScopes(WithPoolScopes(context.Background(), scopes), all))
	require.Equal(t, []Account{geminiSub}, FilterAccountsByPoolScopes(WithPoolScopes(context.Background(), []string{PoolScopeGeminiSubscription}), all))

	// Empty context = all pools
	require.Len(t, FilterAccountsByPoolScopes(context.Background(), all), len(all))

	// Restrict to Claude subscription + OpenAI API
	ctx := WithPoolScopes(context.Background(), []string{
		PoolScopeAnthropicSubscription,
		PoolScopeOpenAIAPI,
	})
	filtered := FilterAccountsByPoolScopes(ctx, all)
	require.Len(t, filtered, 2)
	require.Equal(t, int64(1), filtered[0].ID)
	require.Equal(t, int64(4), filtered[1].ID)
	// Ensure original slice was not mutated
	require.Len(t, all, 6)
	require.Equal(t, int64(2), all[1].ID)

	// GatewayService isAccountAllowedForGroup respects PoolScopes even under all-pool scheduling
	gw := &GatewayService{}
	allPoolCtx := WithPoolScopes(WithAllPoolScheduling(context.Background()), []string{PoolScopeAnthropicSubscription})
	require.True(t, gw.isAccountAllowedForGroup(allPoolCtx, &claudeSub, nil))
	require.False(t, gw.isAccountAllowedForGroup(allPoolCtx, &claudeAPI, nil))
	require.False(t, gw.isAccountAllowedForGroup(allPoolCtx, &antigravity, nil))
}

func TestAPIKeyAuthSnapshotRoundTripsPoolScopes(t *testing.T) {
	svc := &APIKeyService{}
	original := &APIKey{
		ID:         11,
		UserID:     1,
		Key:        "sk-test-pool-scopes",
		Name:       "Claude Sub Key",
		Status:     StatusActive,
		PoolScopes: []string{PoolScopeAnthropicSubscription, PoolScopeGeminiAPI},
		User: &User{
			ID:     1,
			Role:   RoleAdmin,
			Status: StatusActive,
		},
	}

	snapshot := svc.snapshotFromAPIKey(context.Background(), original)
	require.NotNil(t, snapshot)
	require.Equal(t, original.PoolScopes, snapshot.PoolScopes)

	restored := svc.snapshotToAPIKey(original.Key, snapshot)
	require.NotNil(t, restored)
	require.Equal(t, original.PoolScopes, restored.PoolScopes)
	require.Nil(t, restored.GroupID)
}

func TestAPIKeyServiceCreateAndUpdatePoolScopesValidation(t *testing.T) {
	t.Run("rejects invalid pool scope on create", func(t *testing.T) {
		userRepo := &stubUserRepoForKeyTest{user: &User{ID: 1, Role: RoleAdmin, Status: StatusActive}}
		svc := &APIKeyService{userRepo: userRepo}
		_, err := svc.Create(context.Background(), 1, CreateAPIKeyRequest{
			Name:       "Bad Key",
			PoolScopes: []string{"antigravity:api"},
		})
		require.ErrorIs(t, err, ErrInvalidPoolScope)
	})

	t.Run("rejects conflicting group_id and pool_scopes on create", func(t *testing.T) {
		gid := int64(2)
		userRepo := &stubUserRepoForKeyTest{user: &User{ID: 1, Role: RoleAdmin, Status: StatusActive}}
		svc := &APIKeyService{userRepo: userRepo}
		_, err := svc.Create(context.Background(), 1, CreateAPIKeyRequest{
			Name:       "Conflict Key",
			GroupID:    &gid,
			PoolScopes: []string{PoolScopeOpenAISubscription},
		})
		require.ErrorIs(t, err, ErrPoolScopeGroupConflict)
	})

	t.Run("updating pool_scopes normalizes scopes and clears legacy group binding", func(t *testing.T) {
		oldGroupID := int64(3)
		keyRepo := &stubAPIKeyRepoForPoolTest{
			stored: &APIKey{
				ID:      99,
				UserID:  1,
				Key:     "sk-legacy-group",
				Name:    "Legacy Key",
				GroupID: &oldGroupID,
				Group:   &Group{ID: oldGroupID, Name: "Claude 系列-余额", Platform: PlatformAnthropic},
				Status:  StatusActive,
			},
		}
		svc := &APIKeyService{apiKeyRepo: keyRepo}

		updated, err := svc.Update(context.Background(), 99, 1, UpdateAPIKeyRequest{
			HasPoolScopes: true,
			PoolScopes:    []string{"OPENAI:API", "anthropic:subscription"},
		})
		require.NoError(t, err)
		require.Nil(t, updated.GroupID)
		require.Nil(t, updated.Group)
		require.Equal(t, []string{PoolScopeAnthropicSubscription, PoolScopeOpenAIAPI}, updated.PoolScopes)

		// Switching back to empty [] = all pools
		updatedAll, err := svc.Update(context.Background(), 99, 1, UpdateAPIKeyRequest{
			HasPoolScopes: true,
			PoolScopes:    []string{},
		})
		require.NoError(t, err)
		require.Nil(t, updatedAll.GroupID)
		require.Empty(t, updatedAll.PoolScopes)
	})
}

type stubUserRepoForKeyTest struct {
	UserRepository
	user *User
}

func (r *stubUserRepoForKeyTest) GetByID(_ context.Context, _ int64) (*User, error) {
	return r.user, nil
}

type stubAPIKeyRepoForPoolTest struct {
	APIKeyRepository
	stored *APIKey
}

func (r *stubAPIKeyRepoForPoolTest) GetByID(_ context.Context, id int64) (*APIKey, error) {
	if r.stored == nil || r.stored.ID != id {
		return nil, ErrAPIKeyNotFound
	}
	cp := *r.stored
	return &cp, nil
}

func (r *stubAPIKeyRepoForPoolTest) Update(_ context.Context, key *APIKey) error {
	cp := *key
	r.stored = &cp
	return nil
}
