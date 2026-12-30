//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type antigravityProxyUpstream struct {
	httpUpstreamStub
	target, proxy, model string
	status, calls        int
	body                 string
}

func (s *antigravityProxyUpstream) DoWithTLS(r *http.Request, proxy string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return s.Do(r, proxy, accountID, concurrency)
}

func (s *antigravityProxyUpstream) Do(r *http.Request, proxy string, _ int64, _ int) (*http.Response, error) {
	s.calls++
	s.target = r.URL.Scheme + "://" + r.URL.Host
	s.proxy = proxy
	s.model = gjson.GetBytes(readAntigravityTestRequest(r), "model").String()
	body := s.body
	if body == "" {
		body = `data: {"response":{"candidates":[{"content":{"parts":[{"text":"OK"}]}}]}}`
	}
	return &http.Response{StatusCode: s.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func antigravityProxyFixture(t *testing.T, option SupplyAntigravityProxy) (*SupplierService, SupplierAccountInput, *antigravityProxyUpstream) {
	t.Helper()
	svc, _, provider, _ := antigravitySupplyFixture(t)
	if option.ProxyMode == SupplyProxyModeCustom {
		svc.proxyRepo = &memorySupplierProxyRepo{}
	}
	upstream := &antigravityProxyUpstream{status: 200}
	svc.accountTestService = &AccountTestService{antigravityGatewayService: &AntigravityGatewayService{tokenProvider: provider, httpUpstream: upstream}}
	validate := svc.antigravity.validate
	svc.antigravity.validate = func(ctx context.Context, rt, proxy string) (*AntigravityTokenInfo, error) {
		require.NotEmpty(t, proxy)
		if option.ProxyMode == SupplyProxyModeCustom {
			require.Equal(t, "https://alice:fixture@192.0.2.9:443", proxy)
		} else {
			require.Equal(t, "socks5://192.0.2.21:1080", proxy)
		}
		return validate(ctx, rt, proxy)
	}
	market, err := svc.SupplyMarket(t.Context())
	require.NoError(t, err)
	q := market.Offers[0]
	grant, err := svc.StartAntigravityGrant(t.Context(), 12, q.Channel, "1//fixture-token", true, option)
	require.NoError(t, err)
	input := SupplierAccountInput{OAuthGrantID: grant.GrantID, Name: q.Channel, Platform: q.Platform, Type: AccountTypeOAuth, ConnectionKind: "oauth", Authorized: true, SupportedModels: []string{q.Model}, SupplyMode: q.Mode, SupplyChannel: q.Channel, CatalogRevision: market.Revision, ProxyMode: option.ProxyMode, CustomProxy: option.CustomProxy}
	return svc, input, upstream
}

func TestAntigravitySupplyProxyThroughSubmission(t *testing.T) {
	t.Setenv(antigravityForwardBaseURLEnv, "")
	for _, mode := range []string{SupplyProxyModeSystem, SupplyProxyModeCustom} {
		t.Run(mode, func(t *testing.T) {
			option := SupplyAntigravityProxy{ProxyMode: mode}
			wantProxy := "socks5://192.0.2.21:1080"
			if mode == SupplyProxyModeCustom {
				option.CustomProxy = &SupplierProxyInput{Protocol: "https", Host: "192.0.2.9", Port: 443, Username: "alice", Password: "fixture"}
				wantProxy = "https://alice:fixture@192.0.2.9:443"
			}
			svc, input, upstream := antigravityProxyFixture(t, option)
			input.TestToken = fixtureSupplyPreflight(t, svc, input)
			require.Equal(t, 1, upstream.calls)
			require.Equal(t, supplyAntigravityBaseURL, upstream.target)
			require.Equal(t, wantProxy, upstream.proxy)
			changed := input
			changed.CustomProxy = &SupplierProxyInput{Protocol: "https", Host: "192.0.2.10", Port: 443}
			changed.ProxyMode = SupplyProxyModeCustom
			_, err := svc.CreateSupplierAccount(t.Context(), 12, changed)
			require.ErrorIs(t, err, errSupplyOAuthExpired)
			created, err := svc.CreateSupplierAccount(t.Context(), 12, input)
			require.NoError(t, err)
			require.NotNil(t, created.ProxyID)
			require.Positive(t, *created.ProxyID)
			require.Equal(t, *created.ProxyID, created.Proxy.ID)
			require.Equal(t, upstream.proxy, created.Proxy.URL())
			route, err := AntigravityProxyURL(created)
			require.NoError(t, err)
			require.Equal(t, wantProxy, route)
			require.Equal(t, mode, created.Extra["supply_proxy_mode"])
			require.NotNil(t, created.openSupplyOAuth())
			summary := created.SupplierProxySummary()
			if mode == SupplyProxyModeCustom {
				require.Equal(t, "custom", summary["supply_proxy_mode"])
				require.Equal(t, true, summary["supply_proxy"].(map[string]any)["has_auth"])
			} else {
				require.Nil(t, summary)
			}
			raw, err := json.Marshal(summary)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "fixture")
			require.NotContains(t, string(raw), "alice")
			swapped := *created
			swapped.ProxyID = int64Ptr(77)
			require.Nil(t, swapped.openSupplyOAuth())
			created.Proxy = nil
			_, err = created.antigravitySupplyProxyURL()
			require.ErrorIs(t, err, errSupplyOAuthInactive)
		})
	}
}

func TestAntigravitySupplyProxyInvalidPreflightStopsBeforeUpstream(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Account)
	}{
		{"missing proxy", func(a *Account) { a.Proxy = nil }},
		{"missing binding", func(a *Account) { a.ProxyID = nil }},
		{"disabled", func(a *Account) { a.Proxy.Status = StatusDisabled }},
		{"wrong proxy ID", func(a *Account) { a.Proxy.ID = 99 }},
		{"wrong binding ID", func(a *Account) { a.ProxyID = int64Ptr(99) }},
		{"system mode", func(a *Account) { a.Extra["supply_proxy_mode"] = SupplyProxyModeSystem }},
		{"persisted account", func(a *Account) { a.ID = 99 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, input, upstream := antigravityProxyFixture(t, SupplyAntigravityProxy{
				ProxyMode:   SupplyProxyModeCustom,
				CustomProxy: &SupplierProxyInput{Protocol: "https", Host: "192.0.2.9", Port: 443, Username: "alice", Password: "fixture"},
			})
			require.NoError(t, svc.prepareSupplyInput(t.Context(), 12, &input))
			account := supplierInputToTransientAccount(input, 42)
			tc.mutate(account)
			_, err := AntigravityProxyURL(account)
			require.ErrorIs(t, err, ErrAntigravityProxyUnavailable)
			_, err = svc.accountTestService.antigravityGatewayService.TestConnection(t.Context(), account, input.SupportedModels[0])
			require.ErrorIs(t, err, errSupplyOAuthInactive)
			require.Zero(t, upstream.calls)
		})
	}
}

func TestAntigravitySupplyProxyRecheck(t *testing.T) {
	svc, input, _ := antigravityProxyFixture(t, SupplyAntigravityProxy{})
	input.TestToken = fixtureSupplyPreflight(t, svc, input)
	repo := svc.proxyRepo.(*stubSystemProxyRepo)
	repo.proxies[0].UsedAccountCount = MaxSystemProxyLifetimeUses
	_, err := svc.CreateSupplierAccount(t.Context(), 12, input)
	require.Equal(t, "NO_AVAILABLE_SYSTEM_PROXY", infraerrors.Reason(err))
	repo.proxies[0].UsedAccountCount = 0
	repo.proxies[0].Host = "192.0.2.2"
	_, err = svc.CreateSupplierAccount(t.Context(), 12, input)
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	repo.proxies = nil
	_, err = svc.StartAntigravityGrant(t.Context(), 12, "Antigravity", "1//fixture-token", true, SupplyAntigravityProxy{})
	require.Equal(t, "NO_AVAILABLE_SYSTEM_PROXY", infraerrors.Reason(err))
	_, err = svc.StartAntigravityGrant(t.Context(), 12, "Antigravity", "1//fixture-token", true, SupplyAntigravityProxy{ProxyMode: "custom", CustomProxy: &SupplierProxyInput{Protocol: "http", Host: "127.0.0.1", Port: 3128}})
	require.Equal(t, "SUPPLIER_PROXY_INVALID", infraerrors.Reason(err))
}

func TestAntigravitySupplySeparatesGrantAndModelErrors(t *testing.T) {
	svc, input, upstream := antigravityProxyFixture(t, SupplyAntigravityProxy{})
	upstream.status = http.StatusForbidden
	upstream.body = "private-response"
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/supplier/accounts/test", nil)
	_, err := svc.TestSupplierAccount(c, 12, SupplierAccountPretestInput{SupplierAccountInput: input})
	require.ErrorIs(t, err, errSupplyAntigravityForbidden)
	require.NotContains(t, err.Error(), "private-response")
	for _, rt := range []string{"4/one-time-code", "4%2Fone-time-code", "https://localhost/?code=fixture"} {
		_, err = svc.StartAntigravityGrant(t.Context(), 12, "Antigravity", rt, true, SupplyAntigravityProxy{})
		require.ErrorIs(t, err, errSupplyAntigravityCode)
	}
	for _, reason := range []string{"ANTIGRAVITY_OAUTH_CONFIG", "ANTIGRAVITY_CONNECTION_FAILED", "ANTIGRAVITY_UPSTREAM_ERROR", "ANTIGRAVITY_INVALID_RT"} {
		svc, _, _, _ := antigravitySupplyFixture(t)
		svc.antigravity.validate = func(context.Context, string, string) (*AntigravityTokenInfo, error) {
			return nil, infraerrors.BadRequest(reason, "private-response")
		}
		_, err = svc.StartAntigravityGrant(t.Context(), 12, "Antigravity", "1//fixture-token", true, SupplyAntigravityProxy{})
		if reason == "ANTIGRAVITY_INVALID_RT" {
			require.ErrorIs(t, err, errSupplyAntigravityInvalid)
		} else {
			require.Equal(t, reason, infraerrors.Reason(err))
		}
		require.NotContains(t, err.Error(), "private-response")
	}
}

func TestAntigravitySupplyProxyKeepOnRenewal(t *testing.T) {
	option := SupplyAntigravityProxy{ProxyMode: SupplyProxyModeCustom, CustomProxy: &SupplierProxyInput{Protocol: "https", Host: "192.0.2.9", Port: 443, Username: "alice", Password: "fixture"}}
	svc, in, _ := antigravityProxyFixture(t, option)
	in.TestToken = fixtureSupplyPreflight(t, svc, in)
	saved, err := svc.CreateSupplierAccount(t.Context(), 12, in)
	require.NoError(t, err)
	svc.accountRepo.(*supplierOAuthAccountsStub).account = saved
	keep := SupplyAntigravityProxy{ProxyMode: SupplyProxyModeKeep, AccountID: saved.ID}
	grant, err := svc.StartAntigravityGrant(t.Context(), 12, in.SupplyChannel, "1//fixture-renewal", true, keep)
	require.NoError(t, err)
	in.ProxyMode, in.CustomProxy, in.OAuthGrantID = SupplyProxyModeKeep, nil, grant.GrantID
	require.ErrorIs(t, svc.prepareSupplyInput(t.Context(), 12, &in), errSupplyOAuthExpired)
	in.Credentials, in.Extra = nil, nil
	in.existingAccount, in.existingProxyID, in.existingProxy = saved, saved.ProxyID, saved.Proxy
	require.NoError(t, svc.prepareSupplyInput(t.Context(), 12, &in))
	require.Equal(t, saved.Proxy.URL(), in.resolvedProxy.URL())
	saved.Proxy.Name = "other"
	_, err = svc.StartAntigravityGrant(t.Context(), 12, in.SupplyChannel, "1//fixture-renewal", true, keep)
	require.Equal(t, "SUPPLIER_PROXY_INVALID", infraerrors.Reason(err))
}
