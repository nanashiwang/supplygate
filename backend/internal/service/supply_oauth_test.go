//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type ticketStoreStub struct {
	mu     sync.Mutex
	values map[string]string
}

func (r *ticketStoreStub) CreateTicket(_ context.Context, key, value string, ttl time.Duration) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, exists := r.values[key]
	if !exists && ttl > 0 {
		r.values[key] = value
	}
	return !exists && ttl > 0, nil
}

func (r *ticketStoreStub) ReadTicket(_ context.Context, key string, pop bool) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, found := r.values[key]
	if !found {
		return "", nil
	}
	if pop {
		delete(r.values, key)
	}
	return v, nil
}

type supplyOAuthClientStub struct {
	response  *geminicli.TokenResponse
	err       error
	verifier  string
	exchanges int
	refreshes int
}

func (m *supplyOAuthClientStub) ExchangeCode(_ context.Context, kind, code, verifier, redirect, proxy string) (*geminicli.TokenResponse, error) {
	if kind != "ai_studio" || code != "provider-code" || redirect != "https://pool.test/supplier/oauth/callback" || proxy != "" {
		return nil, errors.New("wrong exchange")
	}
	m.exchanges++
	m.verifier = verifier
	return m.response, m.err
}
func (m *supplyOAuthClientStub) RefreshToken(_ context.Context, kind, refresh, proxy string) (*geminicli.TokenResponse, error) {
	if kind != "ai_studio" || refresh != "fixture-refresh" || proxy != "" {
		return nil, errors.New("wrong refresh")
	}
	m.refreshes++
	return &geminicli.TokenResponse{AccessToken: "replacement", TokenType: "Bearer", ExpiresIn: 3600}, nil
}

type supplierOAuthAccountsStub struct {
	supplierApprovalAccountRepo
	persisted           *Account
	revokeDuringRefresh bool
}

func (r *supplierOAuthAccountsStub) SubmitSupply(_ context.Context, a *Account, _ *SupplierAccountPricingRevision) error {
	if a.ID == 0 {
		a.ID = 71
	}
	r.persisted = a
	return nil
}
func (r *supplierOAuthAccountsStub) LoadSupplyOAuth(_ context.Context, id int64) (*Account, error) {
	if r.persisted == nil || r.persisted.ID != id {
		return nil, ErrAccountNotFound
	}
	a := *r.persisted
	return &a, nil
}
func (r *supplierOAuthAccountsStub) RenewSupplyOAuth(_ context.Context, id, supplierID int64, expected string, next map[string]any) error {
	if r.revokeDuringRefresh || r.persisted == nil || r.persisted.ID != id || *r.persisted.SupplierID != supplierID ||
		r.persisted.GetCredential(sealedSupplyKey) != expected {
		return ErrSupplyReviewChanged
	}
	r.persisted.Credentials = next
	return nil
}

func supplyOAuthFixture(t *testing.T) (*SupplierService, *supplyOAuthClientStub, *supplierOAuthAccountsStub, *geminiCompatHTTPUpstreamStub) {
	t.Helper()
	client := &supplyOAuthClientStub{response: &geminicli.TokenResponse{AccessToken: "fixture-access", RefreshToken: "fixture-refresh", ExpiresIn: 3600, TokenType: "Bearer", Scope: supplyOAuthScope}}
	cfg := &config.Config{}
	cfg.Gemini.OAuth.ClientID = "site-client"
	cfg.Gemini.OAuth.ClientSecret = "fixture-secret"
	cfg.Gemini.OAuth.Scopes = "ignored-admin-scopes"
	gemini := &GeminiOAuthService{cfg: cfg, oauthClient: client}
	vault := &SupplyVault{Encryptor: testGrantCodec{}}
	store := &ticketStoreStub{values: make(map[string]string)}
	profiles := &supplierProfileRepoStub{existing: &SupplierProfile{ID: 42, UserID: 12, Status: SupplierStatusApproved}}
	accounts := &supplierOAuthAccountsStub{}
	upstream := &geminiCompatHTTPUpstreamStub{response: &http.Response{
		StatusCode: 200, Body: io.NopCloser(strings.NewReader("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"OK\"}]}}]}\n\n")),
	}}
	tests := NewAccountTestService(accounts, NewGeminiTokenProvider(accounts, nil, gemini), nil, nil, upstream, cfg, nil)
	svc := NewSupplierService(profiles, accounts, nil, nil, nil, tests)
	svc.vault = vault
	svc.oauth = newSupplyOAuth(gemini, store, vault, "https://pool.test/")
	require.NotNil(t, svc.oauth)
	return svc, client, accounts, upstream
}

func TestSupplyOAuthRequiresWebClientAndOrigin(t *testing.T) {
	svc, _, _, _ := supplyOAuthFixture(t)
	o := svc.oauth
	for _, base := range []string{"", "https://pool.test/other", "http://pool.test", "https://foo@pool.test", "https://pool.test?url=example", "https://pool.test/#fragment"} {
		require.Nil(t, newSupplyOAuth(o.gemini, o.store, o.vault, base), base)
	}
	require.NotNil(t, newSupplyOAuth(o.gemini, o.store, o.vault, "http://localhost:5173"))
	require.Nil(t, newSupplyOAuth(o.gemini, o.store, &SupplyVault{}, "https://pool.test"))
	o.gemini.cfg.Gemini.OAuth.ClientID = geminicli.GeminiCLIOAuthClientID
	require.Nil(t, newSupplyOAuth(o.gemini, o.store, o.vault, "https://pool.test"))
	svc.oauth = nil
	require.Empty(t, svc.SupplyOAuthProviders())
	_, err := svc.StartSupplyOAuth(t.Context(), 12, PlatformGemini, "project-a", true)
	require.ErrorIs(t, err, errSupplyOAuthNotReady)
	_, err = svc.CompleteSupplyOAuth(t.Context(), 12, "missing", "unused")
	require.ErrorIs(t, err, errSupplyOAuthNotReady)
}

func TestSupplyOAuthPKCEOwnershipAndOneTimeUse(t *testing.T) {
	svc, client, _, _ := supplyOAuthFixture(t)
	ctx := t.Context()
	for _, project := range []string{"", "abc", "bad\nproject", "http://other.test", "wrong-"} {
		_, err := svc.StartSupplyOAuth(ctx, 12, PlatformGemini, project, true)
		require.Error(t, err)
	}
	_, err := svc.StartSupplyOAuth(ctx, 12, PlatformGemini, "project-a", false)
	require.Error(t, err)
	_, err = svc.StartSupplyOAuth(ctx, 12, PlatformOpenAI, "project-a", true)
	require.Error(t, err)
	start, err := svc.StartSupplyOAuth(ctx, 12, PlatformGemini, "project-a", true)
	require.NoError(t, err)
	require.NotContains(t, start.URL, "fixture-secret")
	u, err := url.Parse(start.URL)
	require.NoError(t, err)
	require.Equal(t, "accounts.google.com", u.Hostname())
	q := u.Query()
	require.Equal(t, "site-client", q.Get("client_id"))
	require.Equal(t, "https://pool.test/supplier/oauth/callback", q.Get("redirect_uri"))
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, "false", q.Get("include_granted_scopes"))
	require.Equal(t, supplyOAuthScope, q.Get("scope"))
	require.Equal(t, start.State, q.Get("state"))
	_, err = svc.CompleteSupplyOAuth(ctx, 13, start.State, "provider-code")
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	require.Zero(t, client.exchanges)
	grant, err := svc.CompleteSupplyOAuth(ctx, 12, start.State, "provider-code")
	require.NoError(t, err)
	require.Equal(t, q.Get("code_challenge"), geminicli.GenerateCodeChallenge(client.verifier))
	_, err = svc.CompleteSupplyOAuth(ctx, 12, start.State, "provider-code")
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	require.Equal(t, 1, client.exchanges)
	wire, err := json.Marshal(grant)
	require.NoError(t, err)
	require.NotContains(t, string(wire), "fixture-")
	for _, blob := range svc.oauth.store.(*ticketStoreStub).values {
		require.NotContains(t, blob, "fixture-")
	}
	require.NoError(t, svc.CancelSupplyOAuth(ctx, 13, grant.GrantID))
	_, err = svc.oauth.read(ctx, 13, "grant", grant.GrantID, false)
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	_, err = svc.oauth.read(ctx, 12, "grant", grant.GrantID, false)
	require.NoError(t, err)
	require.NoError(t, svc.CancelSupplyOAuth(ctx, 12, grant.GrantID))
	_, err = svc.oauth.read(ctx, 12, "grant", grant.GrantID, false)
	require.ErrorIs(t, err, errSupplyOAuthExpired)
}

func TestSupplyOAuthRefusesWrongScopesAndRedactsProviderErrors(t *testing.T) {
	for _, alter := range []func(*supplyOAuthClientStub){
		func(c *supplyOAuthClientStub) { c.err = errors.New("provider body with fixture-secret") },
		func(c *supplyOAuthClientStub) { c.response.Scope += " extra" },
		func(c *supplyOAuthClientStub) { c.response.Scope = "" },
		func(c *supplyOAuthClientStub) { c.response.RefreshToken = "" },
		func(c *supplyOAuthClientStub) { c.response.TokenType = "other" },
		func(c *supplyOAuthClientStub) { c.response.ExpiresIn = 1 },
	} {
		svc, client, _, _ := supplyOAuthFixture(t)
		alter(client)
		start, err := svc.StartSupplyOAuth(t.Context(), 12, PlatformGemini, "project-a", true)
		require.NoError(t, err)
		_, err = svc.CompleteSupplyOAuth(t.Context(), 12, start.State, "provider-code")
		require.ErrorIs(t, err, errSupplyOAuthExchange)
		require.NotContains(t, err.Error(), "fixture-secret")
	}
}

func fixtureSupplyInput(t *testing.T, svc *SupplierService) SupplierAccountInput {
	t.Helper()
	start, err := svc.StartSupplyOAuth(t.Context(), 12, PlatformGemini, "project-a", true)
	require.NoError(t, err)
	grant, err := svc.CompleteSupplyOAuth(t.Context(), 12, start.State, "provider-code")
	require.NoError(t, err)
	price := 0.000001
	models := []string{"gemini-flash"}
	return SupplierAccountInput{
		OAuthGrantID: grant.GrantID, Name: "Project A", Platform: PlatformGemini, Type: AccountTypeOAuth, ConnectionKind: "oauth",
		Authorized: true, Concurrency: 1, SupportedModels: models,
		SettlementPricing: []ChannelModelPricing{{Platform: PlatformGemini, Models: models, BillingMode: BillingModeToken, InputPrice: &price}},
	}
}

func fixtureSupplyPreflight(t *testing.T, svc *SupplierService, input SupplierAccountInput) string {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/supplier/accounts/test", nil)
	result, err := svc.TestSupplierAccount(c, 12, SupplierAccountPretestInput{SupplierAccountInput: input})
	require.NoError(t, err)
	return result.TestToken
}

func TestSupplyOAuthPreflightSubmissionAndWithdrawal(t *testing.T) {
	svc, _, accounts, upstream := supplyOAuthFixture(t)
	ctx := t.Context()
	input := fixtureSupplyInput(t, svc)
	for _, alter := range []func(*SupplierAccountInput){
		func(i *SupplierAccountInput) { i.Authorized = false },
		func(i *SupplierAccountInput) { i.Credentials = map[string]any{"access_token": "manual"} },
		func(i *SupplierAccountInput) { i.Credentials = map[string]any{"base_url": "https://other.test"} },
		func(i *SupplierAccountInput) { i.Platform = PlatformOpenAI },
		func(i *SupplierAccountInput) { i.Type = AccountTypeAPIKey },
		func(i *SupplierAccountInput) { i.SupportedModels = []string{"*"} },
		func(i *SupplierAccountInput) { id := int64(4); i.ProxyID = &id },
	} {
		attempt := input
		alter(&attempt)
		require.Error(t, svc.prepareSupplyInput(ctx, 12, &attempt))
	}
	input.TestToken = fixtureSupplyPreflight(t, svc, input)
	require.Equal(t, 1, upstream.calls)
	require.Equal(t, "generativelanguage.googleapis.com", upstream.lastReq.URL.Hostname())
	require.Equal(t, "Bearer fixture-access", upstream.lastReq.Header.Get("Authorization"))
	require.Equal(t, "project-a", upstream.lastReq.Header.Get("X-Goog-User-Project"))
	require.Empty(t, upstream.lastReq.Header.Get("x-goog-api-key"))
	invalid := input
	invalid.OAuthGrantID = fixtureSupplyInput(t, svc).OAuthGrantID
	_, err := svc.CreateSupplierAccount(ctx, 12, invalid)
	require.ErrorContains(t, err, "SUPPLIER_TEST_TOKEN_MISMATCH")
	invalid = input
	invalid.SettlementPricing = nil
	_, err = svc.CreateSupplierAccount(ctx, 12, invalid)
	require.Error(t, err)
	require.Nil(t, accounts.persisted)
	a, err := svc.CreateSupplierAccount(ctx, 12, input)
	require.NoError(t, err)
	require.Equal(t, AccountApprovalStatusPending, a.ApprovalStatus)
	require.False(t, a.Schedulable)
	require.Equal(t, "oauth", a.Extra["supply_kind"])
	require.NotEmpty(t, a.GetCredential(sealedSupplyKey))
	require.NotContains(t, a.Credentials, "oauth_grant_id")
	require.NotContains(t, a.Credentials, "access_token")
	require.NotContains(t, a.Credentials, "refresh_token")
	data, err := json.Marshal(a)
	require.NoError(t, err)
	require.NotContains(t, string(data), "fixture-access")
	require.NotContains(t, string(data), "fixture-refresh")
	_, err = svc.CreateSupplierAccount(ctx, 12, input)
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	p := svc.accountTestService.geminiTokenProvider
	_, err = p.GetAccessToken(ctx, a)
	require.ErrorIs(t, err, errSupplyOAuthInactive)
	a.ApprovalStatus = AccountApprovalStatusApproved
	a.Schedulable = true
	got, err := p.GetAccessToken(ctx, a)
	require.NoError(t, err)
	require.Equal(t, "fixture-access", got)
	require.False(t, NewGeminiTokenRefresher(svc.oauth.gemini).CanRefresh(a))
	a.Credentials["supply_quota_project"] = "another-project"
	_, err = p.GetAccessToken(ctx, a)
	require.ErrorIs(t, err, errSupplyOAuthInactive)
	a.Credentials["supply_quota_project"] = "project-a"
	a.SupportedModels = []string{"another-model"}
	_, err = p.GetAccessToken(ctx, a)
	require.ErrorIs(t, err, errSupplyOAuthInactive)
	a.SupportedModels = input.SupportedModels
	accounts.persisted = nil
	_, err = p.GetAccessToken(ctx, a)
	require.ErrorIs(t, err, errSupplyOAuthInactive)
}

func TestSupplyOAuthResubmitRequiresUpdateReceipt(t *testing.T) {
	svc, _, accounts, _ := supplyOAuthFixture(t)
	ctx := t.Context()
	profileID := int64(42)
	accounts.account = &Account{ID: 15, SupplierID: &profileID, ApprovalStatus: AccountApprovalStatusReturned}
	input := fixtureSupplyInput(t, svc)
	input.TestToken = fixtureSupplyPreflight(t, svc, input)
	_, err := svc.UpdateSupplierAccount(ctx, 12, 15, input)
	require.ErrorContains(t, err, "SUPPLIER_TEST_TOKEN_MISMATCH")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/supplier/accounts/15/test", nil)
	proof, err := svc.TestSupplierAccountUpdate(c, 12, 15, SupplierAccountPretestInput{SupplierAccountInput: input})
	require.NoError(t, err)
	input.TestToken = proof.TestToken
	accounts.account.OwnerType = AccountOwnerTypeSupplier
	a, err := svc.UpdateSupplierAccount(ctx, 12, 15, input)
	require.NoError(t, err)
	require.Equal(t, int64(15), a.ID)
	require.Equal(t, AccountApprovalStatusPending, a.ApprovalStatus)
	require.NotContains(t, a.Credentials, "access_token")
}

func TestSupplyOAuthRefreshIsSealedAndFailsClosedOnWithdrawal(t *testing.T) {
	for _, withdraw := range []bool{false, true} {
		svc, client, accounts, _ := supplyOAuthFixture(t)
		ctx := t.Context()
		input := fixtureSupplyInput(t, svc)
		input.TestToken = fixtureSupplyPreflight(t, svc, input)
		a, err := svc.CreateSupplierAccount(ctx, 12, input)
		require.NoError(t, err)
		a.ApprovalStatus = AccountApprovalStatusApproved
		a.Schedulable = true
		grant := a.openSupplyOAuth()
		require.NotNil(t, grant)
		grant.ExpiresAt = time.Now().Unix() - 5
		require.NoError(t, svc.vault.protectOAuth(a, grant))
		accounts.revokeDuringRefresh = withdraw
		p := svc.accountTestService.geminiTokenProvider
		got, err := p.GetAccessToken(ctx, a)
		require.Equal(t, 1, client.refreshes)
		if withdraw {
			require.ErrorIs(t, err, errSupplyOAuthInactive)
			require.Empty(t, got)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, "replacement", got)
		require.Equal(t, "fixture-refresh", a.openSupplyOAuth().Refresh)
		require.NotContains(t, a.Credentials, "access_token")
		got, err = p.GetAccessToken(ctx, a)
		require.NoError(t, err)
		require.Equal(t, "replacement", got)
		require.Equal(t, 1, client.refreshes)
	}
}

func TestSupplyOAuthOneSubmissionAcrossConcurrentRequests(t *testing.T) {
	svc, _, _, _ := supplyOAuthFixture(t)
	ctx := t.Context()
	input := fixtureSupplyInput(t, svc)
	input.TestToken = fixtureSupplyPreflight(t, svc, input)
	results := make(chan error, 8)
	for range cap(results) {
		go func() {
			_, err := svc.CreateSupplierAccount(ctx, 12, input)
			results <- err
		}()
	}
	var accepted int
	for range cap(results) {
		if err := <-results; err == nil {
			accepted++
		} else {
			require.ErrorIs(t, err, errSupplyOAuthExpired)
		}
	}
	require.Equal(t, 1, accepted)
}

func TestSupplyOAuthExpiredPendingTicketAndPausedOwner(t *testing.T) {
	svc, _, _, _ := supplyOAuthFixture(t)
	input := fixtureSupplyInput(t, svc)
	ctx := t.Context()
	ticket, err := svc.oauth.read(ctx, 12, "grant", input.OAuthGrantID, false)
	require.NoError(t, err)
	ticket.ExpiresAt = time.Now().Add(-time.Minute)
	plain, err := json.Marshal(ticket)
	require.NoError(t, err)
	expired, err := svc.vault.Encryptor.Encrypt(string(plain))
	require.NoError(t, err)
	svc.oauth.store.(*ticketStoreStub).values[ticket.Binding] = expired
	require.ErrorIs(t, svc.prepareSupplyInput(ctx, 12, &input), errSupplyOAuthExpired)
	svc.supplierRepo.(*supplierProfileRepoStub).existing.Status = SupplierStatusRejected
	_, err = svc.UpdateSupplierAccount(ctx, 12, 7, input)
	require.ErrorContains(t, err, "SUPPLIER_NOT_APPROVED")
}

func TestBuiltinSupplierOAuthConnectionsEnterUnifiedPool(t *testing.T) {
	svc, _, _, _ := supplyOAuthFixture(t)
	ctx := t.Context()

	// OpenAI built-in OAuth submission sanitizes unsafe keys and preserves standard OAuth credentials & extra.
	oaInput := SupplierAccountInput{
		Name:           "alice@example.com",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeOAuth,
		ConnectionKind: "oauth",
		Authorized:     true,
		Concurrency:    2,
		SupportedModels: []string{"gpt-5.2"},
		Credentials: map[string]any{
			"access_token":       "oa-access-token-1234",
			"refresh_token":      "oa-refresh-token-1234",
			"chatgpt_account_id": "acct-123",
			"expires_at":         int64(1900000000),
			"model_mapping":      map[string]any{"bad": "injected"},
			"api_key":            "ignored",
		},
		Extra: map[string]any{
			"email":        "alice@example.com",
			"privacy_mode": "training_off",
			"untrusted":    "drop-me",
		},
	}
	require.NoError(t, svc.prepareSupplyInput(ctx, 12, &oaInput))
	require.Equal(t, "oa-access-token-1234", oaInput.Credentials["access_token"])
	require.Equal(t, "oa-refresh-token-1234", oaInput.Credentials["refresh_token"])
	require.Equal(t, "acct-123", oaInput.Credentials["chatgpt_account_id"])
	require.NotContains(t, oaInput.Credentials, "model_mapping")
	require.NotContains(t, oaInput.Credentials, "api_key")
	require.Equal(t, "oauth", oaInput.Extra["supply_kind"])
	require.Equal(t, "training_off", oaInput.Extra["privacy_mode"])
	require.NotContains(t, oaInput.Extra, "untrusted")

	// Claude built-in OAuth & Setup Token both accepted.
	for _, acctType := range []string{AccountTypeOAuth, AccountTypeSetupToken} {
		clInput := SupplierAccountInput{
			Name:            "bob@example.com",
			Platform:        PlatformAnthropic,
			Type:            acctType,
			ConnectionKind:  "oauth",
			Authorized:      true,
			Concurrency:     1,
			SupportedModels: []string{"claude-sonnet-4-5"},
			Credentials: map[string]any{
				"access_token": "claude-token-123456",
				"org_uuid":     "org-1",
			},
			Extra: map[string]any{"email_address": "bob@example.com"},
		}
		require.NoError(t, svc.prepareSupplyInput(ctx, 12, &clInput))
		require.Equal(t, "claude-token-123456", clInput.Credentials["access_token"])
		require.Equal(t, "bob@example.com", clInput.Extra["email_address"])
	}

	// Standard Gemini built-in OAuth (non-sealed) works with GeminiTokenProvider (including ID=0 preflight) and GeminiTokenRefresher.
	gemInput := SupplierAccountInput{
		Name:            "Gemini CLI",
		Platform:        PlatformGemini,
		Type:            AccountTypeOAuth,
		ConnectionKind:  "oauth",
		Authorized:      true,
		Concurrency:     1,
		SupportedModels: []string{"gemini-2.5-pro"},
		Credentials: map[string]any{
			"access_token":  "gemini-access-token-1234",
			"refresh_token": "gemini-refresh-token-1234",
			"oauth_type":    "code_assist",
			"project_id":    "my-gcp-project",
		},
	}
	require.NoError(t, svc.prepareSupplyInput(ctx, 12, &gemInput))
	transient := supplierInputToTransientAccount(gemInput, 42)
	provider := svc.accountTestService.geminiTokenProvider
	gotToken, err := provider.GetAccessToken(ctx, transient)
	require.NoError(t, err)
	require.Equal(t, "gemini-access-token-1234", gotToken)
	require.True(t, NewGeminiTokenRefresher(svc.oauth.gemini).CanRefresh(transient))
	// Rejects non-official base_url on Gemini OAuth
	badGem := gemInput
	badGem.Credentials = map[string]any{
		"access_token": "gemini-access-token-1234",
		"base_url":     "https://evil.example.com",
	}
	require.Error(t, svc.prepareSupplyInput(ctx, 12, &badGem))

	// Capabilities probe reflects custom AI Studio & Code Assist availability.
	svc.SetOAuthServices(nil, nil, svc.oauth.gemini)
	caps := svc.GetGeminiOAuthCapabilities()
	require.True(t, caps.AIStudioOAuthEnabled)
	require.True(t, caps.CodeAssistOAuthEnabled)
}
