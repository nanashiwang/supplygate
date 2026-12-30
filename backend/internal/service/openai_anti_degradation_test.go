package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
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
