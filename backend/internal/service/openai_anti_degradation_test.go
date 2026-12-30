package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestApplyCodexOAuthReasoningDefaults_ModelSuffixEffortAndInclude(t *testing.T) {
	reqBody := map[string]any{
		"model": "gpt-5.4-xhigh",
		"input": []any{},
	}
	require.True(t, applyCodexOAuthReasoningDefaults(reqBody, "gpt-5.4-xhigh"))
	reasoning, ok := reqBody["reasoning"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "xhigh", reasoning["effort"])
	require.Equal(t, "auto", reasoning["summary"])
	require.Equal(t, "all_turns", reasoning["context"])

	include, ok := reqBody["include"].([]any)
	require.True(t, ok)
	require.Contains(t, include, "reasoning.encrypted_content")

	// 幂等：再次调用不重复追加 include
	require.False(t, applyCodexOAuthReasoningDefaults(reqBody, "gpt-5.4-xhigh"))
}

func TestApplyCodexOAuthReasoningDefaults_ExplicitEffortWins(t *testing.T) {
	reqBody := map[string]any{
		"model":     "gpt-5.4-xhigh",
		"reasoning": map[string]any{"effort": "low"},
	}
	applyCodexOAuthReasoningDefaults(reqBody, "gpt-5.4-xhigh")
	reasoning := reqBody["reasoning"].(map[string]any)
	require.Equal(t, "low", reasoning["effort"])
	require.Equal(t, "auto", reasoning["summary"])
	require.Equal(t, "all_turns", reasoning["context"])

	// 显式 context 不被覆盖
	explicitContext := map[string]any{
		"model":     "gpt-5.4-xhigh",
		"reasoning": map[string]any{"effort": "low", "context": "current_turn"},
	}
	applyCodexOAuthReasoningDefaults(explicitContext, "gpt-5.4-xhigh")
	require.Equal(t, "current_turn", explicitContext["reasoning"].(map[string]any)["context"])
}

func TestFilterCodexInput_KeepsEncryptedReasoning(t *testing.T) {
	input := []any{
		map[string]any{"type": "reasoning", "id": "rs_123", "summary": []any{}, "encrypted_content": "gAAA"},
		map[string]any{"type": "reasoning", "id": "rs_bare", "summary": []any{}},
		map[string]any{"type": "message", "role": "user", "content": "hi"},
	}
	filtered := filterCodexInputWithOptions(input, codexInputFilterOptions{})
	require.Len(t, filtered, 2)
	first := filtered[0].(map[string]any)
	require.Equal(t, "reasoning", first["type"])
	require.Equal(t, "gAAA", first["encrypted_content"])
	_, hasID := first["id"]
	require.False(t, hasID, "encrypted reasoning 不应携带 rs_* id")
	second := filtered[1].(map[string]any)
	require.Equal(t, "message", second["type"])
}

func TestApplyInstructions_UsesOfficialCodexInstructions(t *testing.T) {
	reqBody := map[string]any{"model": "gpt-5.4"}
	require.True(t, applyInstructions(reqBody, false))
	require.Equal(t, strings.TrimSpace(openai.DefaultInstructions), reqBody["instructions"])
}

func TestOpenAIProxyURL_FailsFastWhenBoundProxyUnavailable(t *testing.T) {
	id := int64(7)
	_, err := OpenAIProxyURL(&Account{ProxyID: &id, Proxy: nil})
	require.ErrorIs(t, err, ErrOpenAIProxyUnavailable)

	_, err = OpenAIProxyURL(&Account{ProxyID: &id, Proxy: &Proxy{ID: 7, Status: "inactive"}})
	require.ErrorIs(t, err, ErrOpenAIProxyUnavailable)

	url, err := OpenAIProxyURL(&Account{ProxyID: &id, Proxy: &Proxy{ID: 7, Status: "active", Protocol: "http", Host: "127.0.0.1", Port: 8080}})
	require.NoError(t, err)
	require.NotEmpty(t, url)

	url, err = OpenAIProxyURL(&Account{})
	require.NoError(t, err)
	require.Empty(t, url)
}

func TestBuildUpstreamRequest_OAuthCodexFingerprintHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))
	c.Request.Header.Set("User-Agent", "curl/8.0")
	c.Request.Header.Set("originator", "opencode")

	svc := &OpenAIGatewayService{}
	account := &Account{
		ID:          1,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "tok", "chatgpt_account_id": "acc"},
	}
	req, err := svc.buildUpstreamRequest(context.Background(), c, account, []byte(`{"model":"gpt-5.4"}`), "tok", true, "cache-key", false)
	require.NoError(t, err)
	require.Equal(t, codexCLIUserAgent, req.Header.Get("user-agent"))
	require.Equal(t, codexCLIVersion, req.Header.Get("version"))
	require.Equal(t, "codex_cli_rs", req.Header.Get("originator"))
	require.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, req.Header.Get("session_id"))
}

func TestBuildOpenAIWSHeaders_OAuthVersionAndOriginator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))
	c.Request.Header.Set("User-Agent", "curl/8.0")

	svc := &OpenAIGatewayService{}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"chatgpt_account_id": "acc"}}
	headers, _ := svc.buildOpenAIWSHeaders(c, account, "tok", OpenAIWSProtocolDecision{Transport: OpenAIUpstreamTransportResponsesWebsocketV2}, false, "", "", "cache")
	require.Equal(t, codexCLIVersion, headers.Get("version"))
	require.Equal(t, "codex_cli_rs", headers.Get("originator"))
	require.Equal(t, codexCLIUserAgent, headers.Get("user-agent"))
}

// 确保 httptest 响应体关闭逻辑不会因为新增逻辑破坏（占位，避免未使用导入）。
var _ = io.Discard

func TestEnsureCodexIncludeEncryptedReasoning_RepairsNonArrayInclude(t *testing.T) {
	reqBody := map[string]any{"include": "reasoning.encrypted_content"}
	require.True(t, ensureCodexIncludeEncryptedReasoning(reqBody))
	list, ok := reqBody["include"].([]any)
	require.True(t, ok)
	require.Equal(t, []any{"reasoning.encrypted_content"}, list)
}

func TestApplyCodexOAuthReasoningDefaultsRaw_PassthroughAndWS(t *testing.T) {
	body := []byte(`{"model":"gpt-5.4-high","input":[]}`)
	updated, changed, err := applyCodexOAuthReasoningDefaultsRaw(body, "gpt-5.4-high")
	require.NoError(t, err)
	require.True(t, changed)
	require.Contains(t, gjson.GetBytes(updated, "include").Raw, "reasoning.encrypted_content")
	require.Equal(t, "high", gjson.GetBytes(updated, "reasoning.effort").String())
	require.Equal(t, "auto", gjson.GetBytes(updated, "reasoning.summary").String())
	require.Equal(t, "all_turns", gjson.GetBytes(updated, "reasoning.context").String())

	// 幂等
	_, changedAgain, err := applyCodexOAuthReasoningDefaultsRaw(updated, "gpt-5.4-high")
	require.NoError(t, err)
	require.False(t, changedAgain)

	// 显式 effort 优先
	explicit := []byte(`{"model":"gpt-5.4-high","reasoning":{"effort":"low"}}`)
	out, changed, err := applyCodexOAuthReasoningDefaultsRaw(explicit, "gpt-5.4-high")
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, "low", gjson.GetBytes(out, "reasoning.effort").String())
	require.Equal(t, "auto", gjson.GetBytes(out, "reasoning.summary").String())
	require.Equal(t, "all_turns", gjson.GetBytes(out, "reasoning.context").String())

	// 显式 context 不被覆盖
	explicitContext := []byte(`{"model":"gpt-5.4-high","reasoning":{"effort":"low","context":"current_turn"}}`)
	out, _, err = applyCodexOAuthReasoningDefaultsRaw(explicitContext, "gpt-5.4-high")
	require.NoError(t, err)
	require.Equal(t, "current_turn", gjson.GetBytes(out, "reasoning.context").String())
}

func TestEnsureOpenAIPassthroughCodexInstructions_FillsDefault(t *testing.T) {
	body := []byte(`{"model":"gpt-5.1-codex-max","input":[]}`)
	updated, filled, err := ensureOpenAIPassthroughCodexInstructions("gpt-5.1-codex-max", body)
	require.NoError(t, err)
	require.True(t, filled)
	require.Contains(t, gjson.GetBytes(updated, "instructions").String(), "You are")

	// 已有 instructions 不覆盖
	existing := []byte(`{"model":"gpt-5.1-codex-max","instructions":"custom"}`)
	_, filled, err = ensureOpenAIPassthroughCodexInstructions("gpt-5.1-codex-max", existing)
	require.NoError(t, err)
	require.False(t, filled)

	// 非 codex 模型不填充
	_, filled, err = ensureOpenAIPassthroughCodexInstructions("gpt-5.4", body)
	require.NoError(t, err)
	require.False(t, filled)
}

func TestDetectOpenAIAnomaly_ExtendedCodesAndRetryAfter(t *testing.T) {
	anomaly, reason := detectOpenAIAnomaly(http.StatusForbidden, nil, []byte(`{"error":{"code":"account_deactivated","message":"gone"}}`))
	require.True(t, anomaly)
	require.Equal(t, "account_deactivated", reason)

	anomaly, reason = detectOpenAIAnomaly(http.StatusTooManyRequests, nil, []byte(`{"error":{"code":"usage_limit_reached"}}`))
	require.True(t, anomaly)
	require.Equal(t, "usage_limit_reached", reason)

	anomaly, reason = detectOpenAIAnomalyFromMessage("", "", "Your account has been suspended")
	require.True(t, anomaly)
	require.NotEmpty(t, reason)

	header := http.Header{"Retry-After": []string{"120"}}
	require.Equal(t, 120*time.Second, parseOpenAIRetryAfter(header))
	require.Equal(t, time.Duration(0), parseOpenAIRetryAfter(http.Header{"Retry-After": []string{"not-a-date"}}))
}

func TestCodexCLIVersionConfigurable(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{CodexCLIVersion: "0.200.1"}}}
	require.Equal(t, "0.200.1", svc.codexCLIVersion())
	require.Equal(t, "codex_cli_rs/0.200.1", svc.codexCLIUserAgent())

	svcDefault := &OpenAIGatewayService{}
	require.Equal(t, codexCLIVersion, svcDefault.codexCLIVersion())
	require.Equal(t, codexCLIUserAgent, svcDefault.codexCLIUserAgent())
}

type stubOpenAIConcurrencyCache struct {
	stubAntigravityPacingCache
	mu       sync.Mutex
	acquired int
	released int
}

func (s *stubOpenAIConcurrencyCache) AcquireOpenAIPacingConcurrency(_ context.Context, _ int64, _ string, _ int, _ time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acquired++
	return true, nil
}

func (s *stubOpenAIConcurrencyCache) ReleaseOpenAIPacingConcurrency(_ context.Context, _ int64, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released++
	return nil
}

func TestAcquireOpenAIPacing_CrossInstanceConcurrencyLease(t *testing.T) {
	cache := &stubOpenAIConcurrencyCache{}
	svc := &OpenAIGatewayService{
		settingService: &SettingService{cfg: &config.Config{Gateway: config.GatewayConfig{
			OpenAIPacing: config.OpenAIPacingConfig{Enabled: true, MaxConcurrent: 2, MaxWaitMs: 1000},
		}}},
		pacingCache: cache,
	}
	account := &Account{ID: 99, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	release, err := svc.acquireOpenAIPacing(context.Background(), account)
	require.NoError(t, err)
	require.NotNil(t, release)
	release()
	require.Equal(t, 1, cache.acquired)
	require.Equal(t, 1, cache.released)
}
