//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/stretchr/testify/require"
)

func antigravitySupplyFixture(t *testing.T) (*SupplierService, *supplierOAuthAccountsStub, *AntigravityTokenProvider, *ticketStoreStub) {
	t.Helper()
	repo := &catalogMemory{}
	store := &ticketStoreStub{values: make(map[string]string)}
	vault := &SupplyVault{Encryptor: testGrantCodec{}}
	profiles := &supplierProfileRepoStub{existing: &SupplierProfile{
		ID: 42, UserID: 12, Status: SupplierStatusApproved, AccountSubmissionEnabled: true,
	}}
	accounts := &supplierOAuthAccountsStub{}
	svc := NewSupplierService(profiles, accounts, nil, &stubSystemProxyRepo{proxies: []ProxyWithAccountCount{{Proxy: Proxy{ID: 21, Name: "system", Protocol: "socks5", Host: "192.0.2.21", Port: 1080, Status: StatusActive}}}}, nil, nil)
	svc.vault = vault
	svc.settingService = &SettingService{settingRepo: repo}
	svc.antigravity = &supplyAntigravity{
		store: store, vault: vault,
		validate: func(context.Context, string, string) (*AntigravityTokenInfo, error) {
			return &AntigravityTokenInfo{
				AccessToken: "ag-access-fixture", RefreshToken: "", TokenType: "Bearer",
				ExpiresAt: time.Now().Unix() + 3600, Email: "supplier@example.test",
				ProjectID: "ag-project", PlanType: "Pro", PrivacyMode: AntigravityPrivacySet,
			}, nil
		},
	}
	quote := sampleQuote()
	quote.Mode = SupplyModeSubscription
	quote.Channel = "Antigravity"
	quote.Platform = PlatformAntigravity
	quote.Auth = "refresh_token"
	quote.BaseURL = supplyAntigravityBaseURL
	quote.Model = "claude-sonnet-4-6"
	quote.Enabled = true
	submitCatalog(t, svc, 0, quote)
	provider := &AntigravityTokenProvider{accountRepo: accounts, antigravityOAuthService: &AntigravityOAuthService{}}
	return svc, accounts, provider, store
}

func TestAntigravitySupplyGrantSealsTokensAndRefreshes(t *testing.T) {
	svc, accounts, provider, store := antigravitySupplyFixture(t)
	ctx := t.Context()
	market, err := svc.SupplyMarket(ctx)
	require.NoError(t, err)
	require.Len(t, market.Offers, 1)
	quote := market.Offers[0]
	require.Equal(t, "refresh_token", quote.Auth)
	require.Equal(t, PlatformAntigravity, quote.Platform)

	for _, rt := range []string{"", "short", "bad token with spaces", "line\nbreak"} {
		_, err = svc.StartAntigravityGrant(ctx, 12, quote.Channel, rt, true, SupplyAntigravityProxy{})
		require.Error(t, err)
	}
	_, err = svc.StartAntigravityGrant(ctx, 12, quote.Channel, "1//refresh-token-fixture", false, SupplyAntigravityProxy{})
	require.Error(t, err)
	_, err = svc.StartAntigravityGrant(ctx, 12, "missing-channel", "1//refresh-token-fixture", true, SupplyAntigravityProxy{})
	require.ErrorIs(t, err, ErrSupplyQuoteUnavailable)

	grant, err := svc.StartAntigravityGrant(ctx, 12, quote.Channel, "1//refresh-token-fixture", true, SupplyAntigravityProxy{})
	require.NoError(t, err)
	require.NotEmpty(t, grant.GrantID)
	require.Equal(t, "ag-project", grant.Project)
	require.Equal(t, "supplier@example.test", grant.Email)
	wire, err := json.Marshal(grant)
	require.NoError(t, err)
	require.NotContains(t, string(wire), "fixture")
	for _, blob := range store.values {
		require.NotContains(t, blob, "ag-access-fixture")
	}

	input := SupplierAccountInput{
		OAuthGrantID: grant.GrantID, Name: "Antigravity A", Platform: PlatformAntigravity, Type: AccountTypeOAuth,
		ConnectionKind: "oauth", Authorized: true, SupportedModels: []string{quote.Model},
		SupplyMode: quote.Mode, SupplyChannel: quote.Channel, CatalogRevision: market.Revision,
	}
	require.NoError(t, svc.prepareSupplyInput(ctx, 12, &input))
	require.NotNil(t, input.oauthGrant)
	require.Equal(t, "1//refresh-token-fixture", input.oauthGrant.Refresh)
	require.Equal(t, supplyAntigravityBaseURL, input.Credentials["base_url"])
	require.Equal(t, "ag-project", input.Credentials["project_id"])
	require.Equal(t, true, input.Extra["mixed_scheduling"])
	require.Equal(t, AntigravityPrivacySet, input.Extra["privacy_mode"])

	// Preflight (ID=0) uses the in-memory grant and never touches network.
	transient := supplierInputToTransientAccount(input, 42)
	token, err := provider.GetAccessToken(ctx, transient)
	require.NoError(t, err)
	require.Equal(t, "ag-access-fixture", token)

	account := supplierInputToTransientAccount(input, 42)
	account.ID = 77
	account.ApprovalStatus = AccountApprovalStatusApproved
	account.Status = StatusActive
	account.Schedulable = true
	account.supplyPreflight = nil
	account.SupportedModels = input.SupportedModels
	require.NoError(t, svc.protectSubmission(ctx, 12, input, account))
	require.NotContains(t, account.Credentials, "access_token")
	require.NotContains(t, account.Credentials, "refresh_token")
	require.NotEmpty(t, account.GetCredential(sealedSupplyKey))
	require.True(t, account.IsSupplyAntigravity())
	require.True(t, account.IsSchedulable())
	require.NoError(t, svc.checkSupplyDispatch(ctx, account))
	opened := account.openSupplyOAuth()
	require.NotNil(t, opened)
	require.Equal(t, "ag-access-fixture", opened.Access)
	require.Equal(t, "antigravity", opened.OAuthType)
	// Grant ticket is single-use across concurrent submissions.
	require.ErrorIs(t, svc.protectSubmission(ctx, 12, input, account), errSupplyOAuthExpired)

	// Audit metadata/snapshot never exposes plaintext token material.
	raw, err := json.Marshal(account)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "ag-access-fixture")

	// Persisted refresh updates the sealed grant and rejects a withdrawn row.
	accounts.persisted = account
	opened.ExpiresAt = time.Now().Unix() - 5
	svc.vault.protectOAuth(account, opened)
	clientID := antigravity.ClientID
	antigravity.ClientID = "ag-fixture-client"
	t.Setenv(antigravity.AntigravityOAuthClientSecretEnv, "ag-fixture-secret")
	defer func() { antigravity.ClientID = clientID }()
	refreshes := 0
	provider.supplyRefreshToken = func(_ context.Context, _ string, proxyURL string) (*AntigravityTokenInfo, error) {
		require.Equal(t, "socks5://192.0.2.21:1080", proxyURL)
		refreshes++
		return &AntigravityTokenInfo{AccessToken: "ag-replacement", RefreshToken: "ag-rotated", ExpiresIn: 3600, TokenType: "Bearer"}, nil
	}
	got, err := provider.GetAccessToken(ctx, account)
	require.NoError(t, err)
	require.Equal(t, "ag-replacement", got)
	require.Equal(t, 1, refreshes)
	require.NotContains(t, accounts.persisted.Credentials, "access_token")
	require.Equal(t, "ag-rotated", accounts.persisted.openSupplyOAuth().Refresh)
	got, err = provider.GetAccessToken(ctx, account)
	require.NoError(t, err)
	require.Equal(t, "ag-replacement", got)
	require.Equal(t, 1, refreshes)

	provider.supplyRefreshToken = func(context.Context, string, string) (*AntigravityTokenInfo, error) {
		return nil, errors.New("upstream secret detail")
	}
	expiredGrant := accounts.persisted.openSupplyOAuth()
	expiredGrant.ExpiresAt = time.Now().Unix() - 5
	require.NoError(t, svc.vault.protectOAuth(accounts.persisted, expiredGrant))
	_, err = provider.GetAccessToken(ctx, account)
	require.ErrorIs(t, err, errSupplyOAuthInactive)
	require.NotContains(t, err.Error(), "upstream secret detail")
}

func TestAntigravitySupplyRequiresAuthorizedSubmissionShape(t *testing.T) {
	svc, _, _, _ := antigravitySupplyFixture(t)
	ctx := t.Context()
	grant, err := svc.StartAntigravityGrant(ctx, 12, "Antigravity", "1//refresh-token-fixture", true, SupplyAntigravityProxy{})
	require.NoError(t, err)
	for _, alter := range []func(*SupplierAccountInput){
		func(i *SupplierAccountInput) { i.Authorized = false },
		func(i *SupplierAccountInput) { i.Credentials = map[string]any{"access_token": "manual"} },
		func(i *SupplierAccountInput) { i.Platform = PlatformGemini },
		func(i *SupplierAccountInput) { i.ProxyID = func() *int64 { id := int64(4); return &id }() },
	} {
		attempt := SupplierAccountInput{
			OAuthGrantID: grant.GrantID, Name: "Antigravity A", Platform: PlatformAntigravity, Type: AccountTypeOAuth,
			ConnectionKind: "oauth", Authorized: true, SupportedModels: []string{"claude-sonnet-4-6"},
			SupplyMode: SupplyModeSubscription, SupplyChannel: "Antigravity", CatalogRevision: 1,
		}
		alter(&attempt)
		require.Error(t, svc.prepareSupplyInput(ctx, 12, &attempt))
	}
}
