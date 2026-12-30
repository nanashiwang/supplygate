package handler

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type fallbackTestVault struct{ grant string }

func (v *fallbackTestVault) Encrypt(s string) (string, error) {
	v.grant = s
	return "test-grant", nil
}

func (v *fallbackTestVault) Decrypt(string) (string, error) { return v.grant, nil }

type fallbackTestUpstream struct {
	service.HTTPUpstream
	request *http.Request
	body    []byte
}

func (u *fallbackTestUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.request = req
	defer req.Body.Close()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	u.body = body
	response := `{"candidates":[{"content":{"role":"model","parts":[{"thought":true,"text":"private-test-marker"},{"text":"OK","thoughtSignature":"test-signature"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":2,"thoughtsTokenCount":3}}`
	contentType := "application/json"
	if req.URL.Query().Get("alt") == "sse" {
		contentType = "text/event-stream"
		response = "data: " + response + "\n\n"
	}
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {contentType}},
		Body: io.NopCloser(strings.NewReader(response)),
	}, nil
}

func TestMessagesAntigravityFallback(t *testing.T) {
	for _, tt := range []struct {
		name, platform, path string
		stream               bool
	}{
		{"scoped key", "", EndpointMessages, false},
		{"scoped key streaming", "", EndpointMessages, true},
		{"forced antigravity", service.PlatformAntigravity, "/antigravity/v1/messages", true},
		{"gemini group", service.PlatformGemini, EndpointMessages, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			account := &service.Account{
				ID: 10, Platform: service.PlatformAntigravity, Type: service.AccountTypeAPIKey,
				OwnerType: service.AccountOwnerTypePlatform, ApprovalStatus: service.AccountApprovalStatusApproved,
				Extra:           map[string]any{service.AntigravityFallbackKey: true},
				SupportedModels: []string{"gemini-4-neon"},
				Credentials:     map[string]any{"base_url": "https://upstream.example.com", "api_key": "upstream-test-key"},
			}
			vault := &service.SupplyVault{Encryptor: &fallbackTestVault{}}
			require.NoError(t, vault.ProtectAntigravityFallback(account))
			upstream := &fallbackTestUpstream{}
			h := GatewayHandler{geminiCompatService: service.NewGeminiMessagesCompatService(nil, nil, nil, nil, nil, nil, upstream, nil, &config.Config{})}
			body := fmt.Sprintf(`{"model":"gemini-4-neon","messages":[{"role":"user","content":"Reply only OK"}],"system":"Be brief","max_tokens":64,"stream":%t}`, tt.stream)
			req, err := service.ParseGatewayRequest([]byte(body), service.PlatformAnthropic)
			require.NoError(t, err)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(body))
			c.Request.Header.Set("Authorization", "Bearer client-test-key")
			result, err := h.forwardMessages(t.Context(), c, tt.platform, account, req, false)
			require.NoError(t, err)
			require.NotNil(t, upstream.request)
			url := "https://upstream.example.com/v1beta/models/gemini-4-neon:generateContent"
			if tt.stream {
				url = "https://upstream.example.com/v1beta/models/gemini-4-neon:streamGenerateContent?alt=sse"
			}
			require.Equal(t, url, upstream.request.URL.String())
			require.Equal(t, "upstream-test-key", upstream.request.Header.Get("x-goog-api-key"))
			require.Empty(t, upstream.request.Header.Get("Authorization"))
			require.JSONEq(t, `{"systemInstruction":{"parts":[{"text":"Be brief"}]},"contents":[{"role":"user","parts":[{"text":"Reply only OK"}]}],"generationConfig":{"maxOutputTokens":64}}`, string(upstream.body))
			require.Equal(t, upstream.body, c.MustGet(service.OpsUpstreamRequestBodyKey))
			require.Equal(t, EndpointMessages, GetInboundEndpoint(c))
			require.Equal(t, EndpointGeminiModels, GetUpstreamEndpoint(c, account.Platform))
			require.Equal(t, tt.stream, result.Stream)
			require.Equal(t, 7, result.Usage.InputTokens)
			require.Equal(t, 5, result.Usage.OutputTokens)
			require.NotContains(t, w.Body.String(), "private-test-marker")
			require.Equal(t, http.StatusOK, w.Code)
			if tt.stream {
				require.Contains(t, w.Header().Get("Content-Type"), "text/event-stream")
				require.Contains(t, w.Body.String(), "event: message_start")
				require.Contains(t, w.Body.String(), `"text":"OK"`)
				require.Contains(t, w.Body.String(), "event: message_stop")
			} else {
				require.Equal(t, "message", gjson.Get(w.Body.String(), "type").String())
				require.Equal(t, "OK", gjson.Get(w.Body.String(), "content.0.text").String())
				require.Equal(t, "end_turn", gjson.Get(w.Body.String(), "stop_reason").String())
			}
		})
	}
}
