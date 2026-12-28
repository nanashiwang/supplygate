//go:build unit

package service

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAntigravityGemini4Hub(t *testing.T) {
	for _, tc := range []struct {
		model, level, upstream string
		stream                 bool
	}{
		{"gemini-4-neon", "", "gemini-4-neon-high", true},
		{"gemini-4-hydrogen", "", "gemini-4-hydrogen-high", false},
		{"gemini-4-carbon", "", "gemini-4-carbon-medium", false},
		{"gemini-4-carbon", "LOW", "gemini-4-carbon-low", true},
		{"gemini-4-neon", "XHIGH", "gemini-4-neon-xhigh", false},
	} {
		t.Run(tc.upstream, func(t *testing.T) {
			svc := newAntigravityTestService(&config.Config{})
			svc.tokenProvider = &AntigravityTokenProvider{}
			backend := &antigravityProxyUpstream{status: http.StatusOK}
			svc.httpUpstream = backend
			account := &Account{
				OwnerType: AccountOwnerTypeSupplier, SupplierID: int64Ptr(1), Platform: PlatformAntigravity, Type: AccountTypeOAuth,
				Credentials:     map[string]any{"base_url": supplyAntigravityBaseURL},
				SupportedModels: []string{tc.model},
				supplyPreflight: &supplyOAuthTokens{OAuthType: "antigravity", Access: "fixture", ExpiresAt: time.Now().Add(time.Minute).Unix()},
			}
			check, err := svc.TestConnection(t.Context(), account, tc.model)
			require.NoError(t, err)
			require.Equal(t, "OK", check.Text)
			require.Equal(t, "https://daily-cloudcode-pa.googleapis.com", backend.target)
			require.Equal(t, antigravityHubModel(tc.model, ""), backend.model)
			require.Empty(t, mapAntigravityModel(account, tc.upstream))
			rec := httptest.NewRecorder()
			backend.body = "data: " + `{"response":{"candidates":[{"content":{"parts":[{"text":"OK"}]}}]}}` +
				"\n\ndata: " + `{"response":{"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"totalTokenCount":24}}}` + "\n\n"
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			body := fmt.Sprintf(`{"contents":[{"role":"user","parts":[{"text":"ping"}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":%q}}}`, tc.level)
			result, err := svc.ForwardGemini(t.Context(), c, account, tc.model, "generateContent", tc.stream, []byte(body), false)
			require.NoError(t, err)
			require.Equal(t, "https://daily-cloudcode-pa.googleapis.com", backend.target)
			require.Equal(t, tc.upstream, backend.model)
			require.Equal(t, tc.model, result.UpstreamModel)
			require.Contains(t, rec.Body.String(), "OK")
			require.Contains(t, rec.Body.String(), "STOP")
			require.Contains(t, rec.Body.String(), `"totalTokenCount":24`)
			backend.body = "data: {}"
			_, err = svc.TestConnection(t.Context(), account, tc.model)
			require.Error(t, err)
		})
	}
	require.Equal(t, "gemini-4-argon", antigravityHubModel("gemini-4-argon", ""))
}

func TestAntigravityNoticeRejectedBeforeStreamingOrBilling(t *testing.T) {
	const notice = `: ping

data: {"response":{"candidates":[{"content":{"parts":[{"text":"This version of Anti"}]}}]}}

data: {"response":{"candidates":[{"content":{"parts":[{"text":"gravity is no longer supported. Please download private-details"}]}}]}}

`
	svc, input, upstream := antigravityProxyFixture(t, SupplyAntigravityProxy{})
	upstream.body = notice
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	result, err := svc.TestSupplierAccount(c, 12, SupplierAccountPretestInput{SupplierAccountInput: input})
	require.ErrorIs(t, err, errAntigravityClientVersion)
	require.Nil(t, result)
	require.NotContains(t, err.Error(), "private-details")
	gateway := newAntigravityTestService(&config.Config{})
	for _, protocol := range []string{"gemini", "gemini stream", "claude", "claude stream"} {
		t.Run(protocol, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(notice))}
			var out *antigravityStreamResult
			var err error
			switch protocol {
			case "gemini":
				out, err = gateway.handleGeminiStreamToNonStreaming(c, resp, time.Now())
			case "gemini stream":
				out, err = gateway.handleGeminiStreamingResponse(c, resp, time.Now())
			case "claude":
				out, err = gateway.handleClaudeStreamToNonStreaming(c, resp, time.Now(), "gemini-4-neon")
			case "claude stream":
				out, err = gateway.handleClaudeStreamingResponse(c, resp, time.Now(), "gemini-4-neon")
			}
			require.Nil(t, out)
			require.ErrorIs(t, err, errAntigravityClientVersion)
			require.Equal(t, http.StatusBadGateway, rec.Code)
			require.True(t, gjson.Get(rec.Body.String(), "error.message").Exists())
			require.NotContains(t, rec.Body.String(), "private-details")
		})
	}
}

func TestAntigravityNoticePreservesOrdinaryResponse(t *testing.T) {
	for _, input := range []string{
		"data: " + `{"candidates":[{"content":{"parts":[{"text":"This version of "}]}}]}` + "\n\ndata: " + `{"candidates":[{"content":{"parts":[{"text":"Go"}]}}]}`,
		`data: {"modelVersion":"gemini-4-neon","candidates":[{"content":{"parts":[{"text":"This version of Antigravity is no longer supported."}]}}]}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"This"}]}}]}`,
	} {
		var last int64
		var lines []string
		for ev := range scanAntigravityEvents(strings.NewReader(input), defaultMaxLineSize, nil, &last) {
			require.NoError(t, ev.err)
			lines = append(lines, ev.line)
		}
		require.Equal(t, input, strings.Join(lines, "\n"))
	}
}

func TestGemini4ListRespectsAntigravitySupplyScope(t *testing.T) {
	a := Account{ID: 1, Platform: PlatformAntigravity, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, SupportedModels: []string{"gemini-4-neon"}, Extra: map[string]any{"mixed_scheduling": true}}
	svc := &GeminiMessagesCompatService{accountRepo: &mockAccountRepoForGemini{accounts: []Account{a}}}
	models, ok := svc.AntigravityGeminiModels(t.Context(), nil, false)
	require.True(t, ok)
	require.Len(t, models.Models, 1)
	require.Equal(t, "models/gemini-4-neon", models.Models[0].Name)
	models, ok = svc.AntigravityGeminiModels(WithPoolScopes(t.Context(), []string{PoolScopeGeminiAPI}), nil, false)
	require.False(t, ok)
	require.Empty(t, models.Models)
}
