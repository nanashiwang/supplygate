//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type capturingAntigravityUpstream struct {
	status  int
	ua      string
	profile *tlsfingerprint.Profile
	calls   int
}

func (u *capturingAntigravityUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.respond(req, nil)
}

func (u *capturingAntigravityUpstream) DoWithTLS(req *http.Request, _ string, _ int64, _ int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	return u.respond(req, profile)
}

func (u *capturingAntigravityUpstream) respond(req *http.Request, profile *tlsfingerprint.Profile) (*http.Response, error) {
	u.calls++
	if req != nil {
		u.ua = req.Header.Get("User-Agent")
	}
	u.profile = profile
	status := u.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{"response":{}}`)),
		Request:    req,
	}, nil
}

func TestAccountAntigravityFingerprintSeed(t *testing.T) {
	seeded := &Account{ID: 9, Extra: map[string]any{antigravityFingerprintSeedExtraKey: "123456789012345"}}
	require.Equal(t, int64(123456789012345), seeded.AntigravityFingerprintSeed(), "persisted seed must win over account ID")

	numeric := &Account{ID: 9, Extra: map[string]any{antigravityFingerprintSeedExtraKey: int64(777)}}
	require.Equal(t, int64(777), numeric.AntigravityFingerprintSeed())

	legacy := &Account{ID: 9}
	require.Equal(t, int64(9), legacy.AntigravityFingerprintSeed(), "legacy account without seed falls back to stable ID")

	first := &Account{Credentials: map[string]any{"refresh_token": "rt-transient-a"}}
	again := &Account{Credentials: map[string]any{"refresh_token": "rt-transient-a"}}
	second := &Account{Credentials: map[string]any{"refresh_token": "rt-transient-b"}}
	require.NotZero(t, first.AntigravityFingerprintSeed())
	require.Equal(t, first.AntigravityFingerprintSeed(), again.AntigravityFingerprintSeed())
	require.NotEqual(t, first.AntigravityFingerprintSeed(), second.AntigravityFingerprintSeed())
}

func TestAntigravityIdentityAndTLSAreStablePerAccount(t *testing.T) {
	a := &Account{ID: 2001, Platform: PlatformAntigravity, Type: AccountTypeOAuth}
	b := &Account{ID: 2002, Platform: PlatformAntigravity, Type: AccountTypeOAuth}

	require.Equal(t, a.AntigravityClientIdentity().UserAgent(), a.AntigravityClientIdentity().UserAgent())
	require.Equal(t, a.AntigravityTLSProfile().CacheKey(), a.AntigravityTLSProfile().CacheKey())
	require.NotEqual(t, a.AntigravityTLSProfile().CacheKey(), b.AntigravityTLSProfile().CacheKey(),
		"different accounts must use different ClientHello variants")
	require.NotEqual(t, a.AntigravityClientIdentity().UserAgent(), b.AntigravityClientIdentity().UserAgent(),
		"adjacent accounts should not share the same platform metadata")

	variants := make(map[string]struct{})
	for id := int64(1); id <= 64; id++ {
		account := &Account{ID: id, Platform: PlatformAntigravity, Type: AccountTypeOAuth}
		variants[account.AntigravityClientIdentity().UserAgent()] = struct{}{}
	}
	require.GreaterOrEqual(t, len(variants), 3, "accounts should spread across platform variants")
}

func TestDoAntigravityRequestUsesAccountIdentityAndTLSProfile(t *testing.T) {
	upstream := &capturingAntigravityUpstream{}
	account := &Account{
		ID:       301,
		Platform: PlatformAntigravity,
		Type:     AccountTypeOAuth,
		Extra:    map[string]any{antigravityFingerprintSeedExtraKey: "123456789012345"},
	}
	req, err := antigravity.NewAPIRequestWithURL(context.Background(), "https://ag.example.test", "generateContent", "token", []byte(`{}`))
	require.NoError(t, err)

	resp, err := doAntigravityRequest(upstream, req, account, "socks5://127.0.0.1:1080")
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, account.AntigravityClientIdentity().UserAgent(), upstream.ua)
	require.NotEqual(t, antigravity.GetUserAgent(), upstream.ua, "gateway request must not use the global User-Agent")
	require.NotNil(t, upstream.profile)
	require.Equal(t, account.AntigravityTLSProfile().CacheKey(), upstream.profile.CacheKey())

	// The same account keeps the same identity and ClientHello on later requests.
	reqAgain, err := antigravity.NewAPIRequestWithURL(context.Background(), "https://ag.example.test", "generateContent", "token", []byte(`{}`))
	require.NoError(t, err)
	_, err = doAntigravityRequest(upstream, reqAgain, account, "socks5://127.0.0.1:1080")
	require.NoError(t, err)
	require.Equal(t, upstream.ua, account.AntigravityClientIdentity().UserAgent())
	require.Equal(t, account.AntigravityTLSProfile().CacheKey(), upstream.profile.CacheKey())
}

func TestAntigravityRetryLoopAppliesAccountIdentityAndTLS(t *testing.T) {
	t.Setenv(antigravityForwardBaseURLEnv, "")
	upstream := &capturingAntigravityUpstream{status: http.StatusOK}
	account := &Account{
		ID:       302,
		Name:     "ag-302",
		Platform: PlatformAntigravity,
		Type:     AccountTypeOAuth,
		Extra:    map[string]any{antigravityFingerprintSeedExtraKey: "987654321098765"},
	}
	svc := &AntigravityGatewayService{httpUpstream: upstream}
	result, err := svc.antigravityRetryLoop(antigravityRetryLoopParams{
		ctx:          t.Context(),
		prefix:       "[test]",
		account:      account,
		accessToken:  "token",
		action:       "generateContent",
		body:         []byte(`{"project":"p","model":"m","request":{}}`),
		httpUpstream: upstream,
		handleError: func(context.Context, string, *Account, int, http.Header, []byte, string, int64, string, bool) *handleModelRateLimitResult {
			return nil
		},
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotNil(t, result.resp)
	require.NoError(t, result.resp.Body.Close())
	require.Equal(t, account.AntigravityClientIdentity().UserAgent(), upstream.ua)
	require.NotNil(t, upstream.profile)
	require.Equal(t, account.AntigravityTLSProfile().CacheKey(), upstream.profile.CacheKey())
}

func TestAntigravitySupplyFingerprintSeedPersistsAndSurvivesRenewal(t *testing.T) {
	svc, _, _, _ := antigravitySupplyFixture(t)
	ctx := t.Context()
	market, err := svc.SupplyMarket(ctx)
	require.NoError(t, err)
	quote := market.Offers[0]

	grant, err := svc.StartAntigravityGrant(ctx, 12, quote.Channel, "1//refresh-token-fixture", true, SupplyAntigravityProxy{})
	require.NoError(t, err)
	input := SupplierAccountInput{
		OAuthGrantID: grant.GrantID, Name: "Antigravity A", Platform: PlatformAntigravity, Type: AccountTypeOAuth,
		ConnectionKind: "oauth", Authorized: true, SupportedModels: []string{quote.Model},
		SupplyMode: quote.Mode, SupplyChannel: quote.Channel, CatalogRevision: market.Revision,
	}
	require.NoError(t, svc.prepareSupplyInput(ctx, 12, &input))
	seed := readAntigravityFingerprintSeed(input.Extra)
	require.NotZero(t, seed)
	require.Equal(t, antigravitySeedFromRefreshToken("1//refresh-token-fixture"), seed)

	account := supplierInputToTransientAccount(input, 42)
	account.ID = 77
	require.Equal(t, seed, account.AntigravityFingerprintSeed(), "saved account must keep the grant identity")

	// Renewing with a rotated refresh token keeps the account's original identity.
	// Each system IP can only be bound to one account per vendor, so provide a
	// second healthy IP for the renewed grant.
	proxyRepo := svc.proxyRepo.(*stubSystemProxyRepo)
	proxyRepo.proxies = append(proxyRepo.proxies, ProxyWithAccountCount{Proxy: Proxy{
		ID: 22, Name: "system-2", Protocol: "socks5", Host: "192.0.2.22", Port: 1080, Status: StatusActive,
	}})
	account.ApprovalStatus = AccountApprovalStatusApproved
	svc.accountRepo.(*supplierOAuthAccountsStub).account = account
	rotated, err := svc.StartAntigravityGrant(ctx, 12, quote.Channel, "1//rotated-refresh-token-fixture", true, SupplyAntigravityProxy{
		ProxyMode: SupplyProxyModeSystem,
		AccountID: account.ID,
	})
	require.NoError(t, err)
	renewed := SupplierAccountInput{
		OAuthGrantID: rotated.GrantID, Name: "Antigravity A", Platform: PlatformAntigravity, Type: AccountTypeOAuth,
		ConnectionKind: "oauth", Authorized: true, SupportedModels: []string{quote.Model},
		SupplyMode: quote.Mode, SupplyChannel: quote.Channel, CatalogRevision: market.Revision,
		ProxyMode:       SupplyProxyModeSystem,
		existingAccount: account, existingProxyID: account.ProxyID, existingProxy: account.Proxy,
	}
	require.NoError(t, svc.prepareSupplyInput(ctx, 12, &renewed))
	require.Equal(t, seed, readAntigravityFingerprintSeed(renewed.Extra))
}

func TestAdminCreateAccountSeedsAntigravityFingerprint(t *testing.T) {
	repo := &privacyTestRepo{}
	svc := &adminServiceImpl{accountRepo: repo}
	account, err := svc.CreateAccount(t.Context(), &CreateAccountInput{
		Name: "test", Platform: PlatformAntigravity, Type: AccountTypeOAuth, ProxyID: int64Ptr(ProxyIDClear),
		Credentials: map[string]any{
			"access_token":  "example",
			"refresh_token": "rt-admin-fixture",
			"project_id":    "demo",
		},
		SkipDefaultGroupBind: true,
	})
	require.NoError(t, err)
	require.Equal(t, antigravitySeedFromRefreshToken("rt-admin-fixture"), readAntigravityFingerprintSeed(account.Extra))
	require.Equal(t, antigravitySeedFromRefreshToken("rt-admin-fixture"), account.AntigravityFingerprintSeed())
}
