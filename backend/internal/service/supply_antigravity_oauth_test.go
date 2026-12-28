//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/stretchr/testify/require"
)

func TestSupplyAntigravityOAuthThroughSubmission(t *testing.T) {
	s, _, provider, store := antigravitySupplyFixture(t)
	ctx := t.Context()
	market, err := s.SupplyMarket(ctx)
	require.NoError(t, err)
	q := market.Offers[0]
	var challenge string
	const expectedProxy = "socks5://192.0.2.21:1080"
	s.antigravity.exchange = func(_ context.Context, code, verifier, proxy string) (*AntigravityTokenInfo, error) {
		require.Equal(t, "4/auth-code", code)
		require.Equal(t, challenge, antigravity.GenerateCodeChallenge(verifier))
		require.Equal(t, expectedProxy, proxy)
		return &AntigravityTokenInfo{AccessToken: "fixture-access", RefreshToken: "fixture-refresh", ExpiresAt: time.Now().Unix() + 3600}, nil
	}
	s.antigravity.validate = nil // Google authorization never asks for a pasted RT.
	_, err = s.StartSupplyAntigravity(ctx, 12, q.Channel, false)
	require.Error(t, err)
	_, err = s.StartSupplyAntigravity(ctx, 12, "other", true)
	require.ErrorIs(t, err, ErrSupplyQuoteUnavailable)
	start, err := s.StartSupplyAntigravity(ctx, 12, q.Channel, true)
	require.NoError(t, err)
	link, err := url.Parse(start.URL)
	require.NoError(t, err)
	require.Equal(t, antigravity.AuthorizeURL, link.Scheme+"://"+link.Host+link.Path)
	params := link.Query()
	require.Equal(t, antigravity.RedirectURI, params.Get("redirect_uri"))
	require.Equal(t, "offline", params.Get("access_type"))
	require.Equal(t, "S256", params.Get("code_challenge_method"))
	require.Equal(t, start.State, params.Get("state"))
	challenge = params.Get("code_challenge")
	require.NotEmpty(t, challenge)
	ticket, err := s.antigravity.read(ctx, 12, "state", start.State, false)
	require.NoError(t, err)
	require.NotEmpty(t, ticket.Verifier)
	require.NotContains(t, start.URL, ticket.Verifier)
	require.NotContains(t, store.values[ticket.Binding], ticket.Verifier)
	option := SupplyAntigravityProxy{ProxyMode: SupplyProxyModeSystem}
	_, err = s.CompleteSupplyAntigravity(ctx, 13, start.State, "4/auth-code", option)
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	_, err = s.CompleteSupplyAntigravity(ctx, 12, start.State, "bad code", option)
	require.ErrorIs(t, err, errSupplyOAuthExchange)
	grant, err := s.CompleteSupplyAntigravity(ctx, 12, start.State, "4/auth-code", option)
	require.NoError(t, err)
	_, err = s.CompleteSupplyAntigravity(ctx, 12, start.State, "4/auth-code", option)
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	wire, err := json.Marshal(grant)
	require.NoError(t, err)
	require.NotContains(t, string(wire), "fixture-")
	require.NotContains(t, string(wire), "192.0.2")
	for _, blob := range store.values {
		require.NotContains(t, blob, "fixture-")
	}
	input := SupplierAccountInput{
		OAuthGrantID: grant.GrantID, Name: q.Channel, Platform: q.Platform,
		Type: AccountTypeOAuth, ConnectionKind: "oauth", Authorized: true,
		SupportedModels: []string{q.Model}, SupplyMode: q.Mode, SupplyChannel: q.Channel,
		CatalogRevision: market.Revision, ProxyMode: option.ProxyMode,
	}
	wrong := input
	wrong.SupplyChannel = "other"
	require.ErrorIs(t, s.prepareSupplyGrant(ctx, 12, &wrong), errSupplyOAuthExpired)
	upstream := &antigravityProxyUpstream{status: 200}
	s.accountTestService = &AccountTestService{antigravityGatewayService: &AntigravityGatewayService{tokenProvider: provider, httpUpstream: upstream}}
	input.TestToken = fixtureSupplyPreflight(t, s, input)
	require.Equal(t, "https://cloudcode-pa.googleapis.com", upstream.target)
	require.Equal(t, expectedProxy, upstream.proxy)
	account, err := s.CreateSupplierAccount(ctx, 12, input)
	require.NoError(t, err)
	require.True(t, account.IsSupplyAntigravity())
	require.Equal(t, "fixture-refresh", account.openSupplyOAuth().Refresh)
	require.NotContains(t, account.Credentials, "refresh_token")
	require.ErrorIs(t, s.prepareSupplyGrant(ctx, 12, &input), errSupplyOAuthExpired)
}

func TestSupplyAntigravityCodeFailureAndCancellation(t *testing.T) {
	s, _, _, store := antigravitySupplyFixture(t)
	ctx := t.Context()
	proxy := SupplyAntigravityProxy{
		ProxyMode:   SupplyProxyModeCustom,
		CustomProxy: &SupplierProxyInput{Protocol: "https", Host: "192.0.2.9", Port: 443, Username: "alice", Password: "fixture"},
	}
	s.antigravity.exchange = func(_ context.Context, code, verifier, proxy string) (*AntigravityTokenInfo, error) {
		require.Equal(t, "https://alice:fixture@192.0.2.9:443", proxy)
		switch code {
		case "rejected":
			return nil, errors.New("invalid_grant: private-response")
		case "missing-rt":
			return &AntigravityTokenInfo{AccessToken: "access-only"}, nil
		}
		return &AntigravityTokenInfo{AccessToken: "access", RefreshToken: "rt", ExpiresAt: time.Now().Unix() + 3600}, nil
	}
	for _, code := range []string{"rejected", "missing-rt", "accepted"} {
		start, err := s.StartSupplyAntigravity(ctx, 12, "Antigravity", true)
		require.NoError(t, err)
		grant, err := s.CompleteSupplyAntigravity(ctx, 12, start.State, code, proxy)
		if code == "accepted" {
			require.NoError(t, err)
			require.NoError(t, s.CancelSupplyOAuth(ctx, 12, grant.GrantID))
		} else {
			require.ErrorIs(t, err, errSupplyOAuthExchange)
			require.NotContains(t, err.Error(), "private-response")
			require.Nil(t, grant)
		}
		require.Empty(t, store.values)
	}
}
