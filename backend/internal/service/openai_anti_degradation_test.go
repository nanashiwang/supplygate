package service

import (
	"bytes"
	"context"
	"encoding/json"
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
	sessionUUID := isolateOpenAISessionID(0, "cache-key")
	reqBody := map[string]any{"model": "gpt-5.4"}
	require.True(t, applyCodexOfficialClientMetadata(reqBody, sessionUUID, "codex_cli_rs", 0))
	bodyForHeaderTest, err := json.Marshal(reqBody)
	require.NoError(t, err)
	req, err := svc.buildUpstreamRequest(context.Background(), c, account, bodyForHeaderTest, "tok", true, "cache-key", false)
	require.NoError(t, err)
	require.Equal(t, codexOfficialUserAgent(codexCLIVersion), req.Header.Get("user-agent"))
	// 官方 HTTP 请求不携带 version / OpenAI-Beta
	require.Empty(t, req.Header.Get("version"))
	require.Empty(t, req.Header.Get("OpenAI-Beta"))
	require.Equal(t, "codex_cli_rs", req.Header.Get("originator"))
	uuidPattern := `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`
	require.Regexp(t, uuidPattern, req.Header.Get("session-id"))
	require.Equal(t, req.Header.Get("session-id"), req.Header.Get("thread-id"))
	require.Equal(t, req.Header.Get("session-id"), req.Header.Get("x-client-request-id"))
	require.Equal(t, req.Header.Get("session-id")+":0", req.Header.Get("x-codex-window-id"))
	// 官方 HTTP 抓包不携带 session_id / conversation_id
	require.Empty(t, req.Header.Get("session_id"))
	require.Empty(t, req.Header.Get("conversation_id"))
	require.Equal(t, codexOfficialBetaFeatures, req.Header.Get("x-codex-beta-features"))
	require.Equal(t, codexOfficialExcludeHeaders, req.Header.Get("x-codex-exclude"))
	require.Equal(t, codexOfficialExcludeStreamFields, req.Header.Get("x-codex-exclude-stream-fields"))
	require.Equal(t, "true", req.Header.Get(codexOfficialResponsesLiteHeader))
	turnMeta := req.Header.Get("x-codex-turn-metadata")
	require.NotEmpty(t, turnMeta)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(turnMeta), &parsed))
	require.Equal(t, req.Header.Get("session-id"), parsed["session_id"])
	require.Equal(t, req.Header.Get("session-id"), parsed["thread_id"])
	require.Equal(t, req.Header.Get("session-id")+":0", parsed["window_id"])
	require.Equal(t, codexOfficialInstallationID(0), parsed["installation_id"])
	require.Equal(t, "gpt-5.4", parsed["model"])
	// 请求头与 body.client_metadata 中的 turn-metadata 保持一致
	require.Equal(t, turnMeta, gjson.GetBytes(bodyForHeaderTest, "client_metadata.x-codex-turn-metadata").String())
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
	require.Empty(t, headers.Get("version"))
	require.Equal(t, openAIWSBetaV2Value, headers.Get("OpenAI-Beta"))
	require.Equal(t, "codex_cli_rs", headers.Get("originator"))
	require.Equal(t, codexOfficialUserAgent(codexCLIVersion), headers.Get("user-agent"))
	require.Equal(t, codexOfficialBetaFeatures, headers.Get("x-codex-beta-features"))
	require.NotEmpty(t, headers.Get("session-id"))
	require.Equal(t, headers.Get("session-id"), headers.Get("thread-id"))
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
	require.Equal(t, "codex_cli_rs/0.200.1 (Mac OS 26.5.0; arm64) unknown (codex_cli_rs; 0.200.1)", svc.codexCLIUserAgent())

	svcDefault := &OpenAIGatewayService{}
	require.Equal(t, codexCLIVersion, svcDefault.codexCLIVersion())
	require.Equal(t, codexOfficialUserAgent(codexCLIVersion), svcDefault.codexCLIUserAgent())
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

func TestApplyCodexOAuthResponseDefaults_MatchesOfficialCapture(t *testing.T) {
	reqBody := map[string]any{
		"model": "gpt-6.3-astra",
		"tools": []any{map[string]any{"type": "function", "name": "exec"}},
	}
	require.True(t, applyCodexOAuthResponseDefaults(reqBody))
	require.Equal(t, "low", reqBody["text"].(map[string]any)["verbosity"])
	require.Equal(t, false, reqBody["parallel_tool_calls"])
	require.Equal(t, "auto", reqBody["tool_choice"])

	// 显式参数不被覆盖
	explicit := map[string]any{
		"text":                map[string]any{"verbosity": "high", "format": map[string]any{"type": "text"}},
		"parallel_tool_calls": true,
		"tool_choice":         "required",
	}
	require.False(t, applyCodexOAuthResponseDefaults(explicit))
	require.Equal(t, "high", explicit["text"].(map[string]any)["verbosity"])
	require.Equal(t, true, explicit["parallel_tool_calls"])
	require.Equal(t, "required", explicit["tool_choice"])

	// 无 tools 时不注入 tool_choice
	noTools := map[string]any{"model": "gpt-6.3-astra"}
	require.True(t, applyCodexOAuthResponseDefaults(noTools))
	_, hasToolChoice := noTools["tool_choice"]
	require.False(t, hasToolChoice)
}

func TestApplyCodexOAuthResponseDefaultsRaw_MatchesOfficialCapture(t *testing.T) {
	body := []byte(`{"model":"gpt-6.3-astra","tools":[{"type":"function","name":"exec"}],"text":{"format":{"type":"text"}}}`)
	updated, changed, err := applyCodexOAuthResponseDefaultsRaw(body)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, "low", gjson.GetBytes(updated, "text.verbosity").String())
	require.Equal(t, "text", gjson.GetBytes(updated, "text.format.type").String())
	require.False(t, gjson.GetBytes(updated, "parallel_tool_calls").Bool())
	require.True(t, gjson.GetBytes(updated, "parallel_tool_calls").Exists())
	require.Equal(t, "auto", gjson.GetBytes(updated, "tool_choice").String())

	_, changedAgain, err := applyCodexOAuthResponseDefaultsRaw(updated)
	require.NoError(t, err)
	require.False(t, changedAgain)
}

func TestApplyInstructions_SkipsForOfficialCodexWithDeveloperInput(t *testing.T) {
	reqBody := map[string]any{
		"model": "gpt-6.3-astra",
		"input": []any{
			map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": "You are Codex"}}},
			map[string]any{"type": "message", "role": "user", "content": "hi"},
		},
	}
	require.False(t, applyInstructions(reqBody, true))
	_, hasInstructions := reqBody["instructions"]
	require.False(t, hasInstructions)

	// 非 Codex 客户端仍填充官方提示词
	nonCodex := map[string]any{"model": "gpt-6.3-astra", "input": reqBody["input"]}
	require.True(t, applyInstructions(nonCodex, false))
	require.Contains(t, nonCodex["instructions"], "Codex")
}

func TestApplyCodexOfficialClientMetadata(t *testing.T) {
	session := "01a2c672-ba03-7f80-b086-5944509a65cf"
	reqBody := map[string]any{"model": "gpt-6.3-astra", "reasoning": map[string]any{"effort": "high"}, "client_metadata": map[string]any{"session_id": session, "custom": "keep"}}
	require.True(t, applyCodexOfficialClientMetadata(reqBody, session, "codex_cli_rs", 42))
	meta := reqBody["client_metadata"].(map[string]any)
	require.Equal(t, session, meta["session_id"])
	require.Equal(t, session+":0", meta["x-codex-window-id"])
	require.Equal(t, "keep", meta["custom"])
	require.Equal(t, "codex_cli_rs", meta["originator"])
	require.True(t, isUUIDForm(meta["x-codex-installation-id"].(string)))
	require.Equal(t, codexOfficialInstallationID(42), meta["x-codex-installation-id"])
	// 官方完整 body 抓包：client_metadata 含 thread_id / turn_id / root_turn_id
	require.Equal(t, session, meta["thread_id"])
	require.True(t, isUUIDForm(meta["turn_id"].(string)))
	require.Equal(t, meta["turn_id"], meta["root_turn_id"])
	require.True(t, isUUIDForm(meta["root_turn_id"].(string)))
	// turn-metadata 与抓包结构对齐
	raw, ok := meta["x-codex-turn-metadata"].(string)
	require.True(t, ok)
	var tm map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &tm))
	require.Equal(t, meta["x-codex-installation-id"], tm["installation_id"])
	require.Equal(t, session, tm["session_id"])
	require.Equal(t, session, tm["thread_id"])
	require.Equal(t, session+":0", tm["window_id"])
	require.Equal(t, meta["root_turn_id"], tm["root_turn_id"])
	require.Equal(t, tm["turn_id"], tm["root_turn_id"])
	require.Equal(t, meta["turn_id"], tm["turn_id"])
	require.Equal(t, session, meta["thread_id"])
	require.True(t, isUUIDForm(tm["turn_id"].(string)))
	require.Equal(t, "gpt-6.3-astra", tm["model"])
	require.Equal(t, "high", tm["reasoning_effort"])
	require.Equal(t, "turn", tm["request_kind"])
	// 幂等
	require.False(t, applyCodexOfficialClientMetadata(reqBody, session, "codex_cli_rs", 42))
	// 同一 API Key 的不同会话共享稳定 installation id
	other := map[string]any{"model": "gpt-6.3-astra"}
	require.True(t, applyCodexOfficialClientMetadata(other, "11111111-2222-4333-8444-555555555555", "codex_cli_rs", 42))
	otherMeta := other["client_metadata"].(map[string]any)
	require.Equal(t, meta["x-codex-installation-id"], otherMeta["x-codex-installation-id"])
	// 不同 API Key 的 installation id 不同
	third := map[string]any{"model": "gpt-6.3-astra"}
	require.True(t, applyCodexOfficialClientMetadata(third, "11111111-2222-4333-8444-555555555555", "codex_cli_rs", 43))
	require.NotEqual(t, meta["x-codex-installation-id"], third["client_metadata"].(map[string]any)["x-codex-installation-id"])
}

func TestNormalizeCodexPromptCacheKeyForOfficial(t *testing.T) {
	existing := "01a2c672-ba03-7f80-b086-5944509a65cf"
	require.Equal(t, existing, normalizeCodexPromptCacheKeyForOfficial(1, existing))
	derived := normalizeCodexPromptCacheKeyForOfficial(1, "compat_cs_abc123")
	require.True(t, isUUIDForm(derived))
	require.Equal(t, derived, normalizeCodexPromptCacheKeyForOfficial(1, "compat_cs_abc123"))
	require.NotEqual(t, derived, normalizeCodexPromptCacheKeyForOfficial(2, "compat_cs_abc123"))
	require.Equal(t, "", normalizeCodexPromptCacheKeyForOfficial(1, ""))
}

func TestApplyCodexOAuthReasoningDefaults_NoReasoningStillSetsAllTurnsContext(t *testing.T) {
	reqBody := map[string]any{"model": "gpt-6.3-astra", "input": []any{}}
	require.True(t, applyCodexOAuthReasoningDefaults(reqBody, "gpt-6.3-astra"))
	reasoning, ok := reqBody["reasoning"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "all_turns", reasoning["context"])
	require.Equal(t, "auto", reasoning["summary"])
	require.Equal(t, "low", reqBody["text"].(map[string]any)["verbosity"])
	require.Equal(t, false, reqBody["parallel_tool_calls"])

	body := []byte(`{"model":"gpt-6.3-astra","input":[]}`)
	updated, changed, err := applyCodexOAuthReasoningDefaultsRaw(body, "gpt-6.3-astra")
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, "all_turns", gjson.GetBytes(updated, "reasoning.context").String())
	require.Equal(t, "auto", gjson.GetBytes(updated, "reasoning.summary").String())
	require.Equal(t, "low", gjson.GetBytes(updated, "text.verbosity").String())
	require.True(t, gjson.GetBytes(updated, "parallel_tool_calls").Exists())
}

func TestBuildUpstreamRequest_OAuthFallbackSessionWithoutPromptCacheKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))

	svc := &OpenAIGatewayService{}
	account := &Account{
		ID:          1,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "tok", "chatgpt_account_id": "acc"},
	}
	body := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":"hello"}]}`)

	// 没有任何 prompt_cache_key/session 时按内容派生稳定会话并补齐头
	req, err := svc.buildUpstreamRequest(context.Background(), c, account, body, "tok", true, "", false)
	require.NoError(t, err)
	derived := req.Header.Get("session-id")
	require.True(t, isUUIDForm(derived))
	require.Equal(t, derived, req.Header.Get("thread-id"))
	require.Equal(t, derived, req.Header.Get("x-client-request-id"))
	require.Equal(t, derived+":0", req.Header.Get("x-codex-window-id"))
	turnMeta := req.Header.Get("x-codex-turn-metadata")
	require.NotEmpty(t, turnMeta)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(turnMeta), &parsed))
	require.Equal(t, derived, parsed["session_id"])
	require.Equal(t, "gpt-6.3-astra", parsed["model"])
	// 同一内容再次请求得到相同会话
	req2, err := svc.buildUpstreamRequest(context.Background(), c, account, body, "tok", true, "", false)
	require.NoError(t, err)
	require.Equal(t, derived, req2.Header.Get("session-id"))

	// body 已含 client_metadata.session_id 时复用该会话
	sessionUUID := codexOfficialFallbackSessionUUID(nil, 0, []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":"hello"}]}`))
	reqBody := map[string]any{"model": "gpt-6.3-astra", "reasoning": map[string]any{"effort": "high"}}
	require.True(t, applyCodexOfficialClientMetadata(reqBody, sessionUUID, "codex_cli_rs", 0))
	bodyWithMeta, err := json.Marshal(reqBody)
	require.NoError(t, err)
	req3, err := svc.buildUpstreamRequest(context.Background(), c, account, bodyWithMeta, "tok", true, "", false)
	require.NoError(t, err)
	require.Equal(t, sessionUUID, req3.Header.Get("session-id"))
	require.Empty(t, req3.Header.Get("session_id"))
	require.Empty(t, req3.Header.Get("conversation_id"))
	require.Equal(t, sessionUUID, req3.Header.Get("thread-id"))
	require.Equal(t, sessionUUID+":0", req3.Header.Get("x-codex-window-id"))
	tm3 := req3.Header.Get("x-codex-turn-metadata")
	require.Equal(t, tm3, gjson.GetBytes(bodyWithMeta, "client_metadata.x-codex-turn-metadata").String())
}

func TestCodexOfficialFallbackSessionUUID(t *testing.T) {
	body := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":"hello"}]}`)
	a := codexOfficialFallbackSessionUUID(nil, 7, body)
	b := codexOfficialFallbackSessionUUID(nil, 7, body)
	require.True(t, isUUIDForm(a))
	require.Equal(t, a, b)
	require.NotEqual(t, a, codexOfficialFallbackSessionUUID(nil, 8, body))
	// 不同内容得到不同会话
	other := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":"other"}]}`)
	require.NotEqual(t, a, codexOfficialFallbackSessionUUID(nil, 7, other))
}

func TestBuildOpenAIWSFallbackSessionWithoutPromptCacheKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))

	svc := &OpenAIGatewayService{}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"chatgpt_account_id": "acc"}}
	reqBody := map[string]any{"model": "gpt-6.3-astra", "input": []any{map[string]any{"role": "user", "content": "hello"}}}
	payload := svc.buildOpenAIWSCreatePayload(reqBody, account, 0)
	meta, ok := payload["client_metadata"].(map[string]any)
	require.True(t, ok)
	session, _ := meta["session_id"].(string)
	require.True(t, isUUIDForm(session))
	require.NotEmpty(t, meta["x-codex-turn-metadata"])

	headers, _ := svc.buildOpenAIWSHeaders(c, account, "tok", OpenAIWSProtocolDecision{Transport: OpenAIUpstreamTransportResponsesWebsocketV2}, false, "", "", "")
	require.Empty(t, headers.Get("session-id"))
	ensureOpenAIWSTurnMetadataHeader(headers, c, account, payloadAsJSONBytes(payload))
	require.Equal(t, session, headers.Get("session-id"))
	require.Equal(t, session, headers.Get("thread-id"))
	require.Equal(t, session, headers.Get("x-client-request-id"))
	require.Equal(t, session+":0", headers.Get("x-codex-window-id"))
	require.Equal(t, meta["x-codex-turn-metadata"], headers.Get("x-codex-turn-metadata"))
}

func TestBuildUpstreamRequest_OAuthHeaderIgnoresClientTurnMetadataMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))
	c.Request.Header.Set("x-codex-turn-metadata", `{"session_id":"bogus"}`)

	svc := &OpenAIGatewayService{}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "tok", "chatgpt_account_id": "acc"}}
	body := []byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"high"},"input":[{"role":"user","content":"hi"}],"client_metadata":{"x-codex-turn-metadata":"{\"session_id\":\"bogus\"}"}}`)

	req, err := svc.buildUpstreamRequest(context.Background(), c, account, body, "tok", true, "", false)
	require.NoError(t, err)
	headerMeta := req.Header.Get("x-codex-turn-metadata")
	require.NotEmpty(t, headerMeta)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(headerMeta), &parsed))
	require.Equal(t, req.Header.Get("session-id"), parsed["session_id"])
	require.Equal(t, "high", parsed["reasoning_effort"])
	require.NotEqual(t, "bogus", parsed["session_id"])
}

func TestApplyCodexOfficialClientMetadata_RegeneratesInvalidTurnMetadata(t *testing.T) {
	session := "01a2c672-ba03-7f80-b086-5944509a65cf"
	reqBody := map[string]any{
		"model":           "gpt-6.3-astra",
		"reasoning":       map[string]any{"effort": "high"},
		"client_metadata": map[string]any{"x-codex-turn-metadata": `{"session_id":"bogus","model":"old"}`},
	}
	require.True(t, applyCodexOfficialClientMetadata(reqBody, session, "codex_cli_rs", 42))
	meta := reqBody["client_metadata"].(map[string]any)
	var tm map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta["x-codex-turn-metadata"].(string)), &tm))
	require.Equal(t, session, tm["session_id"])
	require.Equal(t, "gpt-6.3-astra", tm["model"])
	require.Equal(t, "high", tm["reasoning_effort"])
	// 再次调用保持幂等
	require.False(t, applyCodexOfficialClientMetadata(reqBody, session, "codex_cli_rs", 42))
}

func TestShouldAutoInjectPromptCacheKeyForCompat_GPT6AndReserve(t *testing.T) {
	require.True(t, shouldAutoInjectPromptCacheKeyForCompat("gpt-6.3-astra"))
	require.True(t, shouldAutoInjectPromptCacheKeyForCompat("gpt-6.2-sol"))
	require.True(t, shouldAutoInjectPromptCacheKeyForCompat("gpt-reserve"))
	require.True(t, shouldAutoInjectPromptCacheKeyForCompat("codex-auto-review"))
	require.False(t, shouldAutoInjectPromptCacheKeyForCompat("gpt-4o"))
	require.False(t, shouldAutoInjectPromptCacheKeyForCompat("claude-sonnet-4-5"))
}

func TestCodexOfficialTurnIDPerTurn(t *testing.T) {
	session := "01a2c672-ba03-7f80-b086-5944509a65cf"
	install := codexOfficialInstallationID(9)
	parse := func(raw string) map[string]any {
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &m))
		return m
	}
	a := parse(codexOfficialTurnMetadata(session, install, "codex_cli_rs", "gpt-6.3-astra", "high"))
	b := parse(codexOfficialTurnMetadata(session, install, "codex_cli_rs", "gpt-6.3-astra", "high"))
	// 官方实测：每轮 turn_id 新生成，root_turn_id 与该轮 turn_id 相同
	require.True(t, isUUIDForm(a["turn_id"].(string)))
	require.Equal(t, a["turn_id"], a["root_turn_id"])
	require.Equal(t, b["turn_id"], b["root_turn_id"])
	require.NotEqual(t, a["turn_id"], b["turn_id"], "each turn must get a fresh turn_id")
	require.Equal(t, "new", a["history_initialization"])
	// 同一份元数据仍通过校验，不会被重复覆盖
	require.True(t, isValidCodexTurnMetadata(codexOfficialTurnMetadata(session, install, "codex_cli_rs", "gpt-6.3-astra", "high"), session, install, "gpt-6.3-astra", "high"))

	// 续轮携带 assistant 历史时 history_initialization 为 cold_resume
	cont := parse(codexOfficialTurnMetadataWithHistory(session, install, "codex_exec", "gpt-6.3-astra", "high", "cold_resume"))
	require.Equal(t, "cold_resume", cont["history_initialization"])
	require.Equal(t, "cold_resume", codexOfficialHistoryInitializationRaw([]byte(`{"input":[{"role":"user","content":"hi"},{"role":"assistant","content":"hello"}]}`)))
	require.Equal(t, "new", codexOfficialHistoryInitializationRaw([]byte(`{"input":[{"role":"user","content":"hi"}]}`)))
}

func TestBuildUpstreamRequest_CodexExecUAMatchesOriginator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))
	c.Request.Header.Set("User-Agent", "codex_exec/0.180.0 (Mac OS 26.5.0; arm64) unknown (codex_exec; 0.180.0)")
	c.Request.Header.Set("originator", "codex_exec")

	svc := &OpenAIGatewayService{}
	account := &Account{
		ID:          1,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "tok", "chatgpt_account_id": "acc"},
	}
	body := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":"hello"}]}`)
	req, err := svc.buildUpstreamRequest(context.Background(), c, account, body, "tok", true, "", true)
	require.NoError(t, err)
	require.Equal(t, "codex_exec", req.Header.Get("originator"))
	require.True(t, strings.HasPrefix(req.Header.Get("user-agent"), "codex_exec/"))

	// 非官方客户端 UA 兜底时，originator=codex_exec 对应 codex_exec UA 家族
	require.Equal(t, "codex_exec", resolveOpenAIUpstreamOriginator(c, true))
	ua := svc.codexCLIUserAgentForOriginator("codex_exec")
	require.True(t, strings.HasPrefix(ua, "codex_exec/0.180.0 "))
	require.Contains(t, ua, "unknown (codex_exec; 0.180.0)")
	require.True(t, strings.HasPrefix(svc.codexCLIUserAgentForOriginator(""), "codex_cli_rs/"))
}
