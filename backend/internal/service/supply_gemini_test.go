//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/stretchr/testify/require"
)

func TestSupplyGeminiSubscription(t *testing.T) {
	t.Setenv(geminicli.GeminiCLIOAuthClientSecretEnv, "test-secret")
	for _, kind := range []string{"google_one", "code_assist"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			s, _, accounts, _ := supplyOAuthFixture(t)
			s.settingService = &SettingService{settingRepo: &catalogMemory{}}
			g := s.oauth.gemini
			var challenge string
			g.oauthClient = &mockGeminiOAuthClient{
				exchangeCodeFunc: func(_ context.Context, typ, code, verifier, redirect, proxy string) (*geminicli.TokenResponse, error) {
					require.Equal(t, kind, typ)
					require.Equal(t, challenge, geminicli.GenerateCodeChallenge(verifier))
					require.Equal(t, geminicli.GeminiCLIRedirectURI, redirect)
					require.Empty(t, proxy)
					return &geminicli.TokenResponse{AccessToken: "test-access", RefreshToken: "test-refresh", ExpiresIn: 3600, TokenType: "Bearer"}, nil
				},
				refreshTokenFunc: func(_ context.Context, typ, rt, proxy string) (*geminicli.TokenResponse, error) {
					require.Equal(t, kind, typ)
					require.Equal(t, "test-refresh", rt)
					return &geminicli.TokenResponse{AccessToken: "replacement", ExpiresIn: 3600, TokenType: "Bearer"}, nil
				},
			}
			g.codeAssist = &mockGeminiCodeAssistClient{loadCodeAssistFunc: func(context.Context, string, string, *geminicli.LoadCodeAssistRequest) (*geminicli.LoadCodeAssistResponse, error) {
				return &geminicli.LoadCodeAssistResponse{CloudAICompanionProject: "auto-project"}, nil
			}}
			g.driveClient = &mockDriveClient{}
			s.geminiSubscription = newSupplyGemini(g, s.oauth.store, s.vault)
			s.oauth = nil // No AI Studio web client is required.
			q := sampleQuote()
			q.Auth, q.Mode, q.Channel, q.Platform, q.BaseURL, q.Model = "gemini_oauth", SupplyModeSubscription, "Gemini", PlatformGemini, geminicli.GeminiCliBaseURL, "gemini-4-argon"
			q.Discount = floatPtr(0.29)
			rev := submitCatalog(t, s, 0, q)
			key := q
			key.Auth, key.BaseURL = "key", geminicli.AIStudioBaseURL
			require.False(t, s.quoteEndpointReady(key))
			key.Mode = SupplyModeAPI
			require.True(t, s.quoteEndpointReady(key))
			_, err := s.StartSupplyGemini(ctx, 12, q.Channel, "ai_studio", "", true)
			require.Error(t, err)
			_, err = s.StartSupplyGemini(ctx, 12, "Other", kind, "", true)
			require.ErrorIs(t, err, ErrSupplyQuoteUnavailable)
			project, want := "", "auto-project"
			if kind == "google_one" {
				project, want = "manual-project", "manual-project"
			}
			start, err := s.StartSupplyGemini(ctx, 12, q.Channel, kind, project, true)
			require.NoError(t, err)
			link, err := url.Parse(start.URL)
			require.NoError(t, err)
			require.Equal(t, project, link.Query().Get("project_id"))
			require.Equal(t, start.State, link.Query().Get("state"))
			challenge = link.Query().Get("code_challenge")
			_, err = s.CompleteSupplyGemini(ctx, 13, start.State, "code")
			require.ErrorIs(t, err, errSupplyOAuthExpired)
			result, err := s.CompleteSupplyGemini(ctx, 12, start.State, "code")
			require.NoError(t, err)
			require.Equal(t, want, result.Project)
			_, err = s.CompleteSupplyGemini(ctx, 12, start.State, "code")
			require.ErrorIs(t, err, errSupplyOAuthExpired)
			raw, _ := json.Marshal(result)
			require.NotContains(t, string(raw), "test-")
			input := SupplierAccountInput{OAuthGrantID: result.GrantID, Name: "Gemini", Platform: q.Platform, Type: AccountTypeOAuth, ConnectionKind: "oauth", Authorized: true, SupportedModels: []string{q.Model}, SupplyMode: q.Mode, SupplyChannel: q.Channel, CatalogRevision: rev}
			require.ErrorIs(t, s.prepareSupplyInput(ctx, 13, &input), errSupplyOAuthExpired)
			input.TestToken = fixtureSupplyPreflight(t, s, input)
			a, err := s.CreateSupplierAccount(ctx, 12, input)
			require.NoError(t, err)
			require.True(t, a.IsSupplyGeminiSubscription())
			require.False(t, a.IsSupplyProject())
			require.False(t, a.Schedulable)
			require.True(t, canRenewSupplyAPI(a, input))
			require.NoError(t, s.checkSupplyDispatch(ctx, a))
			require.NotContains(t, a.Credentials, "refresh_token")
			require.NotContains(t, a.Credentials, "access_token")
			require.ErrorIs(t, s.prepareSupplyInput(ctx, 12, &input), errSupplyOAuthExpired)
			a.Schedulable = true
			require.True(t, a.IsSchedulable())
			grant := a.openSupplyOAuth()
			require.NotNil(t, grant)
			grant.ExpiresAt = time.Now().Unix() - 1
			require.NoError(t, s.vault.protectOAuth(a, grant))
			provider := NewGeminiTokenProvider(accounts, nil, g)
			token, err := provider.GetAccessToken(ctx, a)
			require.NoError(t, err)
			require.Equal(t, "replacement", token)
			require.Equal(t, "test-refresh", a.openSupplyOAuth().Refresh)
			a.Credentials["project_id"] = "altered-project"
			require.Nil(t, a.openSupplyOAuth())
			_, err = provider.GetAccessToken(ctx, a)
			require.Error(t, err)
		})
	}
}

func TestSupplyAntigravityQuotedModelPreflight(t *testing.T) {
	svc, _, _, _ := antigravitySupplyFixture(t)
	market, err := svc.SupplyMarket(t.Context())
	require.NoError(t, err)
	q := market.Offers[0]
	q.Model = "gemini-3.8-flash"
	q.Discount = floatPtr(0.29)
	q.Manual = q.Base
	rev := submitCatalog(t, svc, market.Revision, q)
	grant, err := svc.StartAntigravityGrant(t.Context(), 12, q.Channel, "1//rt-fixture", true, SupplyAntigravityProxy{})
	require.NoError(t, err)
	input := SupplierAccountInput{OAuthGrantID: grant.GrantID, Name: q.Channel, Platform: q.Platform, Type: AccountTypeOAuth, ConnectionKind: "oauth", Authorized: true, SupportedModels: []string{q.Model}, SupplyMode: q.Mode, SupplyChannel: q.Channel, CatalogRevision: rev}
	require.NoError(t, svc.prepareSupplyInput(t.Context(), 12, &input))
	a := supplierInputToTransientAccount(sanitizeSupplierAccountInput(input), 42)
	gateway := &AntigravityGatewayService{}
	require.Equal(t, q.Model, gateway.getMappedModel(a, q.Model))
	require.Empty(t, gateway.getMappedModel(a, "gemini-4-carbon"))
	require.NoError(t, svc.protectSubmission(t.Context(), 12, input, a))
	require.NoError(t, svc.checkSupplyDispatch(t.Context(), a))
}
