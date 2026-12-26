//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestNormalizeAzureSupplyBaseURL(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		name     string
		platform string
		raw      string
		want     string
	}{
		{"openai bare domain", PlatformOpenAI, "https://my-res.openai.azure.com", "https://my-res.openai.azure.com/openai/v1"},
		{"openai trailing slash", PlatformOpenAI, "https://My-Res.openai.azure.com/", "https://my-res.openai.azure.com/openai/v1"},
		{"openai v1 path", PlatformOpenAI, "https://my-res.openai.azure.com/openai/v1/", "https://my-res.openai.azure.com/openai/v1"},
		{"openai full responses path", PlatformOpenAI, "https://my-res.openai.azure.com/openai/v1/responses", "https://my-res.openai.azure.com/openai/v1"},
		{"openai full chat path", PlatformOpenAI, "https://my-res.openai.azure.com/openai/v1/chat/completions", "https://my-res.openai.azure.com/openai/v1"},
		{"openai foundry host", PlatformOpenAI, "https://foundry-prod.services.ai.azure.com/openai/v1", "https://foundry-prod.services.ai.azure.com/openai/v1"},
		{"openai foundry bare", PlatformOpenAI, "https://foundry-prod.services.ai.azure.com", "https://foundry-prod.services.ai.azure.com/openai/v1"},
		{"openai cognitive host", PlatformOpenAI, "https://cog-east.cognitiveservices.azure.com:443/openai", "https://cog-east.cognitiveservices.azure.com/openai/v1"},
		{"anthropic foundry bare", PlatformAnthropic, "https://foundry-prod.services.ai.azure.com", "https://foundry-prod.services.ai.azure.com/anthropic"},
		{"anthropic foundry path", PlatformAnthropic, "https://foundry-prod.services.ai.azure.com/anthropic/", "https://foundry-prod.services.ai.azure.com/anthropic"},
		{"anthropic foundry messages", PlatformAnthropic, "https://foundry-prod.services.ai.azure.com/anthropic/v1/messages", "https://foundry-prod.services.ai.azure.com/anthropic"},
	}
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := normalizeAzureSupplyBaseURL(tc.platform, tc.raw)
			require.True(t, ok, "expected valid for %s", tc.raw)
			require.Equal(t, tc.want, got)
		})
	}

	invalidCases := []struct {
		name     string
		platform string
		raw      string
	}{
		{"http scheme", PlatformOpenAI, "http://my-res.openai.azure.com/openai/v1"},
		{"placeholder template", PlatformOpenAI, AzureOpenAIEndpointTemplate},
		{"anthropic placeholder", PlatformAnthropic, AzureAnthropicEndpointTemplate},
		{"multi-label subdomain", PlatformOpenAI, "https://evil.sub.openai.azure.com/openai/v1"},
		{"bare suffix", PlatformOpenAI, "https://openai.azure.com/openai/v1"},
		{"non-azure host", PlatformOpenAI, "https://api.openai.com/v1"},
		{"evil suffix lookalike", PlatformOpenAI, "https://my-res.openai.azure.com.evil.test/openai/v1"},
		{"non-443 port", PlatformOpenAI, "https://my-res.openai.azure.com:8443/openai/v1"},
		{"userinfo present", PlatformOpenAI, "https://user:pass@my-res.openai.azure.com/openai/v1"},
		{"query string present", PlatformOpenAI, "https://my-res.openai.azure.com/openai/v1?api-version=2024-10-21"},
		{"fragment present", PlatformOpenAI, "https://my-res.openai.azure.com/openai/v1#frag"},
		{"unexpected path", PlatformOpenAI, "https://my-res.openai.azure.com/openai/deployments/gpt-4o"},
		{"path traversal", PlatformOpenAI, "https://my-res.openai.azure.com/openai/v1/../admin"},
		{"openai host for anthropic", PlatformAnthropic, "https://my-res.openai.azure.com/anthropic"},
		{"cognitive host for anthropic", PlatformAnthropic, "https://my-res.cognitiveservices.azure.com/anthropic"},
		{"gemini unsupported", PlatformGemini, "https://my-res.openai.azure.com/openai/v1"},
		{"leading hyphen resource", PlatformOpenAI, "https://-bad.openai.azure.com/openai/v1"},
	}
	for _, tc := range invalidCases {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := normalizeAzureSupplyBaseURL(tc.platform, tc.raw)
			require.False(t, ok, "expected invalid for %s, got %s", tc.raw, got)
			require.Empty(t, got)
		})
	}
}

func TestSupplyCatalogAzureDynamicEndpointAndSettlement(t *testing.T) {
	ctx := t.Context()
	s, _ := sampleCatalog()

	azureOpenAI := SupplyQuote{
		Mode: SupplyModeAPI, Channel: "Azure OpenAI", Model: "gpt-4o",
		Platform: PlatformOpenAI, Auth: "key", BaseURL: AzureOpenAIEndpointTemplate,
		Discount: floatPtr(0.45), Enabled: true,
		Manual: &SupplyBasePrice{Input: 2.5, Output: 10, CacheRead: 1.25},
	}
	azureClaude := SupplyQuote{
		Mode: SupplyModeAPI, Channel: "Azure Claude", Model: "claude-sonnet-5",
		Platform: PlatformAnthropic, Auth: "key", BaseURL: AzureAnthropicEndpointTemplate,
		Discount: floatPtr(0.80), Enabled: true,
		Manual: &SupplyBasePrice{Input: 2, Output: 10, CacheRead: 0.2, CacheWrite: 2.5},
	}
	stdOpenAI := sampleQuote()
	stdOpenAI.Channel, stdOpenAI.Model, stdOpenAI.Discount = "OpenAI（小额）", "gpt-4o", floatPtr(0.45)

	rev := submitCatalog(t, s, 0, azureOpenAI, azureClaude, stdOpenAI)

	// Market exposes the dynamic Azure templates cleanly.
	market, err := s.SupplyMarket(ctx)
	require.NoError(t, err)
	require.Len(t, market.Offers, 3)

	// Contributor submitting bare Azure resource URL gets canonicalized and accepted.
	inOpenAI := SupplierAccountInput{
		Name: "Azure East US", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		ConnectionKind: "api", Authorized: true, SupportedModels: []string{"gpt-4o"},
		SupplyMode: SupplyModeAPI, SupplyChannel: "Azure OpenAI", CatalogRevision: rev,
		Credentials: map[string]any{"base_url": "https://Contoso-East.openai.azure.com/", "api_key": "azure-key-1234567890"},
	}
	require.NoError(t, s.prepareSupplyInput(ctx, 12, &inOpenAI))
	require.Equal(t, "https://contoso-east.openai.azure.com/openai/v1", inOpenAI.Credentials["base_url"])

	// Azure AI Foundry endpoint also accepted for Azure OpenAI channel.
	inFoundryOpenAI := inOpenAI
	inFoundryOpenAI.Credentials = map[string]any{"base_url": "https://my-foundry.services.ai.azure.com", "api_key": "azure-key-1234567890"}
	require.NoError(t, s.prepareSupplyInput(ctx, 12, &inFoundryOpenAI))
	require.Equal(t, "https://my-foundry.services.ai.azure.com/openai/v1", inFoundryOpenAI.Credentials["base_url"])

	// Azure AI Foundry Claude accepted for Azure Claude channel.
	inClaude := SupplierAccountInput{
		Name: "Azure Claude", Platform: PlatformAnthropic, Type: AccountTypeAPIKey,
		ConnectionKind: "api", Authorized: true, SupportedModels: []string{"claude-sonnet-5"},
		SupplyMode: SupplyModeAPI, SupplyChannel: "Azure Claude", CatalogRevision: rev,
		Credentials: map[string]any{"base_url": "https://my-foundry.services.ai.azure.com/anthropic/v1/messages", "api_key": "azure-key-1234567890"},
	}
	require.NoError(t, s.prepareSupplyInput(ctx, 12, &inClaude))
	require.Equal(t, "https://my-foundry.services.ai.azure.com/anthropic", inClaude.Credentials["base_url"])

	// Reject placeholder template or standard OpenAI URL against Azure channel.
	for _, badURL := range []string{AzureOpenAIEndpointTemplate, "https://api.openai.com/v1", "https://evil.example.com/openai/v1"} {
		bad := inOpenAI
		bad.Credentials = map[string]any{"base_url": badURL, "api_key": "azure-key-1234567890"}
		require.Error(t, s.prepareSupplyInput(ctx, 12, &bad), "should reject %s", badURL)
	}

	// Reject Azure URL against standard OpenAI channel.
	cross := inOpenAI
	cross.SupplyChannel = "OpenAI（小额）"
	cross.Credentials = map[string]any{"base_url": "https://contoso-east.openai.azure.com/openai/v1", "api_key": "azure-key-1234567890"}
	require.ErrorIs(t, s.prepareSupplyInput(ctx, 12, &cross), ErrSupplyQuoteUnavailable)

	// Runtime offer matching & 45% settlement calculation work for concrete Azure account.
	azureAcc := &Account{
		ID: 88, OwnerType: AccountOwnerTypeSupplier, SupplierID: i64p(9),
		Type: AccountTypeAPIKey, Platform: PlatformOpenAI, SupportedModels: []string{"gpt-4o"},
		Credentials: map[string]any{"base_url": "https://contoso-east.openai.azure.com/openai/v1"},
		Extra:       map[string]any{"supply_mode": SupplyModeAPI, "supply_channel": "Azure OpenAI"},
	}
	require.NoError(t, s.checkSupplyDispatch(ctx, azureAcc))
	selection, err := selectWithSupplyPrices(ctx, s.settingService, "gpt-4o", nil,
		func(map[int64]struct{}) (*AccountSelectionResult, error) {
			return &AccountSelectionResult{Account: azureAcc}, nil
		})
	require.NoError(t, err)
	cost, snapshot := catalogUsage(selection.Account, &BillingService{}, "gpt-4o",
		UsageTokens{InputTokens: 4_000_000, OutputTokens: 1_000_000}, 0, "")
	require.InDelta(t, 20.0, snapshot.OfficialUSD, 1e-9)
	require.InDelta(t, 9.0, cost.ActualCost, 1e-9) // 20 * 45% = 9.0

	// Tampered non-Azure URL fails runtime offer matching.
	tampered := *azureAcc
	tampered.Credentials = map[string]any{"base_url": "https://attacker.invalid/openai/v1"}
	require.ErrorIs(t, s.checkSupplyDispatch(ctx, &tampered), ErrSupplyQuoteUnavailable)
}

func TestAzureUpstreamAuthHeadersAndURLs(t *testing.T) {
	t.Parallel()

	// OpenAI Azure vs standard OpenAI
	hAzure := http.Header{"Authorization": []string{"Bearer stale"}}
	setOpenAIAPIKeyAuthHeader(hAzure, "https://my-res.openai.azure.com/openai/v1/responses", "az-secret")
	require.Equal(t, "az-secret", hAzure.Get("api-key"))
	require.Empty(t, hAzure.Get("Authorization"))

	hFoundry := http.Header{}
	setOpenAIAPIKeyAuthHeader(hFoundry, "https://my-res.services.ai.azure.com/openai/v1/chat/completions", "az-secret")
	require.Equal(t, "az-secret", hFoundry.Get("api-key"))
	require.Empty(t, hFoundry.Get("Authorization"))

	hStd := http.Header{"api-key": []string{"stale"}}
	setOpenAIAPIKeyAuthHeader(hStd, "https://api.openai.com/v1/responses", "sk-openai")
	require.Equal(t, "Bearer sk-openai", hStd.Get("Authorization"))
	require.Empty(t, hStd.Get("api-key"))

	// Anthropic Azure Foundry vs standard Anthropic
	require.Equal(t, "https://my-res.services.ai.azure.com/anthropic/v1/messages",
		buildAnthropicAPIKeyURL("https://my-res.services.ai.azure.com/anthropic", "/v1/messages"))
	require.Equal(t, "https://api.anthropic.com/v1/messages?beta=true",
		buildAnthropicAPIKeyURL("https://api.anthropic.com", "/v1/messages"))

	hAnthAzure := http.Header{}
	setAnthropicAPIKeyAuthHeader(hAnthAzure, "https://my-res.services.ai.azure.com/anthropic/v1/messages", "az-claude-key")
	require.Equal(t, "az-claude-key", hAnthAzure.Get("x-api-key"))
	require.Equal(t, "az-claude-key", hAnthAzure.Get("api-key"))
	require.Empty(t, hAnthAzure.Get("Authorization"))

	hAnthStd := http.Header{}
	setAnthropicAPIKeyAuthHeader(hAnthStd, "https://api.anthropic.com/v1/messages?beta=true", "sk-ant")
	require.Equal(t, "sk-ant", hAnthStd.Get("x-api-key"))
	require.Empty(t, hAnthStd.Get("api-key"))
}

type azureTestUpstreamRecorder struct {
	reqs      []*http.Request
	responses []*http.Response
}

func (r *azureTestUpstreamRecorder) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return r.record(req)
}

func (r *azureTestUpstreamRecorder) DoWithTLS(req *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return r.record(req)
}

func (r *azureTestUpstreamRecorder) record(req *http.Request) (*http.Response, error) {
	idx := len(r.reqs)
	r.reqs = append(r.reqs, req.Clone(context.Background()))
	if idx < len(r.responses) {
		return r.responses[idx], nil
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader("data: [DONE]\n\n")),
	}, nil
}

func TestAccountTestService_AzureOpenAIUsesAPIKeyAndFallbacksOn404(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.Security.URLAllowlist.Enabled = false

	t.Run("responses api uses api-key header", func(t *testing.T) {
		upstream := &azureTestUpstreamRecorder{
			responses: []*http.Response{
				{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader("data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\ndata: {\"type\":\"response.completed\"}\n\n")),
				},
			},
		}
		svc := &AccountTestService{httpUpstream: upstream, cfg: cfg}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)

		account := &Account{
			ID:        1,
			Platform:  PlatformOpenAI,
			Type:      AccountTypeAPIKey,
			OwnerType: AccountOwnerTypeSupplier,
			Credentials: map[string]any{
				"api_key":  "azure-secret-key-1234",
				"base_url": "https://my-res.openai.azure.com/openai/v1",
			},
		}
		err := svc.testOpenAIAccountConnection(c, account, "gpt-4o", "", "")
		require.NoError(t, err)
		require.Len(t, upstream.reqs, 1)
		require.Equal(t, "https://my-res.openai.azure.com/openai/v1/responses", upstream.reqs[0].URL.String())
		require.Equal(t, "azure-secret-key-1234", upstream.reqs[0].Header.Get("api-key"))
		require.Empty(t, upstream.reqs[0].Header.Get("Authorization"))
	})

	t.Run("responses 404 falls back to chat completions on azure", func(t *testing.T) {
		upstream := &azureTestUpstreamRecorder{
			responses: []*http.Response{
				{
					StatusCode: http.StatusNotFound,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"not found"}}`)),
				},
				{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"OK"}}]}`)),
				},
			},
		}
		svc := &AccountTestService{httpUpstream: upstream, cfg: cfg}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)

		account := &Account{
			ID:        2,
			Platform:  PlatformOpenAI,
			Type:      AccountTypeAPIKey,
			OwnerType: AccountOwnerTypeSupplier,
			Credentials: map[string]any{
				"api_key":  "azure-secret-key-5678",
				"base_url": "https://my-res.services.ai.azure.com/openai/v1",
			},
		}
		err := svc.testOpenAIAccountConnection(c, account, "gpt-4o", "", "")
		require.NoError(t, err)
		require.Len(t, upstream.reqs, 2)
		require.Equal(t, "https://my-res.services.ai.azure.com/openai/v1/responses", upstream.reqs[0].URL.String())
		require.Equal(t, "https://my-res.services.ai.azure.com/openai/v1/chat/completions", upstream.reqs[1].URL.String())
		require.Equal(t, "azure-secret-key-5678", upstream.reqs[1].Header.Get("api-key"))
		require.Empty(t, upstream.reqs[1].Header.Get("Authorization"))
		require.Contains(t, w.Body.String(), `"success":true`)
	})

	t.Run("azure foundry anthropic skips beta query and beta header", func(t *testing.T) {
		upstream := &azureTestUpstreamRecorder{
			responses: []*http.Response{
				{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader("data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"OK\"}}\n\ndata: [DONE]\n\n")),
				},
			},
		}
		svc := &AccountTestService{httpUpstream: upstream, cfg: cfg}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)

		account := &Account{
			ID:        3,
			Platform:  PlatformAnthropic,
			Type:      AccountTypeAPIKey,
			OwnerType: AccountOwnerTypeSupplier,
			Credentials: map[string]any{
				"api_key":  "azure-claude-key-9999",
				"base_url": "https://my-foundry.services.ai.azure.com/anthropic",
			},
		}
		err := svc.testClaudeAccountConnection(c, account, "claude-sonnet-5")
		require.NoError(t, err)
		require.Len(t, upstream.reqs, 1)
		require.Equal(t, "https://my-foundry.services.ai.azure.com/anthropic/v1/messages", upstream.reqs[0].URL.String())
		require.Equal(t, "azure-claude-key-9999", upstream.reqs[0].Header.Get("x-api-key"))
		require.Equal(t, "azure-claude-key-9999", upstream.reqs[0].Header.Get("api-key"))
		require.Empty(t, upstream.reqs[0].Header.Get("anthropic-beta"))
	})
}
