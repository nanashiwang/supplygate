package service

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestEnsureGeminiRequestShape_AddsRoleAndWrapsContents(t *testing.T) {
	svcBody := []byte(`{"contents":[{"parts":[{"text":"hello & <world>"}],"role":"user"}],"generationConfig":{"maxOutputTokens":262144}}`)

	out, err := ensureGeminiRequestShape(svcBody)
	require.NoError(t, err)
	raw := string(out)

	require.NotContains(t, raw, `\u003c`)
	require.Contains(t, raw, `"contents":[{"role":"user","parts":[{"text":"<USER_REQUEST>\nhello & <world>\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: `)
	require.Contains(t, raw, `</ADDITIONAL_METADATA>"}]}]`)
	require.Contains(t, raw, `"systemInstruction":{"role":"user","parts":[{"text":"`)
	require.Contains(t, raw, `You are Antigravity`)
}

func TestEnsureGeminiRequestShape_PreservesExistingSystemInstructionAndSkipsNonTextParts(t *testing.T) {
	body := []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"},{"thought":true,"text":"internal"},{"functionResponse":{"name":"tool","response":{"ok":true}}}]}],"systemInstruction":{"parts":[{"text":"You are Antigravity custom"}],"role":"user"}}`)

	out, err := ensureGeminiRequestShape(body)
	require.NoError(t, err)
	raw := string(out)

	require.Equal(t, 1, strings.Count(raw, "You are Antigravity"))
	require.Contains(t, raw, `"systemInstruction":{"role":"user","parts":[{"text":"You are Antigravity custom"}]}`)
	require.Contains(t, raw, `{"text":"<USER_REQUEST>\nhello\n</USER_REQUEST>`)
	require.Contains(t, raw, `{"thought":true,"text":"internal"}`)
	require.NotContains(t, raw, `<USER_REQUEST>\ninternal`)
	require.Contains(t, raw, `{"functionResponse":{"name":"tool","response":{"ok":true}}}`)
}

func TestWrapV1InternalRequest_AddsSessionIDAndThinkingConfig(t *testing.T) {
	svc := &AntigravityGatewayService{}
	inner := []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"maxOutputTokens":262144}}`)

	first, err := svc.wrapV1InternalRequest("default-cli-project", "gemini-4-hydrogen-tiered-high", inner)
	require.NoError(t, err)

	sessionID := gjson.GetBytes(first, "request.sessionId").String()
	require.Regexp(t, regexp.MustCompile(`^-?[0-9]+$`), sessionID)
	require.True(t, gjson.GetBytes(first, "request.generationConfig.thinkingConfig.includeThoughts").Bool())
	require.Equal(t, "HIGH", gjson.GetBytes(first, "request.generationConfig.thinkingConfig.thinkingLevel").String())

	raw := string(first)
	require.Contains(t, raw, `"generationConfig":{"maxOutputTokens":262144,"thinkingConfig":{"includeThoughts":true,"thinkingLevel":"HIGH"}},"sessionId":"`)

	second, err := svc.wrapV1InternalRequest("default-cli-project", "gemini-4-hydrogen-tiered-high", inner)
	require.NoError(t, err)
	require.Equal(t, sessionID, gjson.GetBytes(second, "request.sessionId").String(), "同一会话的 sessionId 应保持稳定")
}

func TestWrapV1InternalRequest_PreservesExistingSessionIDAndThinkingConfig(t *testing.T) {
	svc := &AntigravityGatewayService{}
	inner := []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"thinkingConfig":{"includeThoughts":true,"thinkingLevel":"LOW"},"maxOutputTokens":32000},"sessionId":"-123"}`)

	out, err := svc.wrapV1InternalRequest("default-cli-project", "gemini-4-carbon-medium", inner)
	require.NoError(t, err)

	require.Equal(t, "-123", gjson.GetBytes(out, "request.sessionId").String())
	require.Equal(t, "LOW", gjson.GetBytes(out, "request.generationConfig.thinkingConfig.thinkingLevel").String())
	require.Equal(t, int64(32000), gjson.GetBytes(out, "request.generationConfig.maxOutputTokens").Int())
}

func TestWrapV1InternalRequest_NoThinkingConfigForNonLevelModel(t *testing.T) {
	svc := &AntigravityGatewayService{}
	inner := []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"maxOutputTokens":8192}}`)

	out, err := svc.wrapV1InternalRequest("default-cli-project", "gemini-2.5-flash", inner)
	require.NoError(t, err)

	require.False(t, gjson.GetBytes(out, "request.generationConfig.thinkingConfig").Exists())
	require.Regexp(t, regexp.MustCompile(`^-?[0-9]+$`), gjson.GetBytes(out, "request.sessionId").String())
}

func TestWrapV1InternalRequest_SessionSeedStripsOfficialWrapper(t *testing.T) {
	svc := &AntigravityGatewayService{}
	wrapped := []byte(`{"contents":[{"role":"user","parts":[{"text":"<USER_REQUEST>\nhello\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-12-29T00:00:00+08:00.\n</ADDITIONAL_METADATA>"}]}]}`)
	plain := []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`)

	wrappedOut, err := svc.wrapV1InternalRequest("default-cli-project", "gemini-4-hydrogen-tiered-high", wrapped)
	require.NoError(t, err)
	plainOut, err := svc.wrapV1InternalRequest("default-cli-project", "gemini-4-hydrogen-tiered-high", plain)
	require.NoError(t, err)

	require.Equal(t, gjson.GetBytes(plainOut, "request.sessionId").String(), gjson.GetBytes(wrappedOut, "request.sessionId").String())
	require.Equal(t, gjson.GetBytes(plainOut, "request.labels.cascade_id").String(), gjson.GetBytes(wrappedOut, "request.labels.cascade_id").String())
}

func TestEnsureGeminiRequestShape_KeepsJSONValid(t *testing.T) {
	body := []byte(`{"contents":[{"role":"model","parts":[{"functionCall":{"name":"tool","args":{"x":1}}}]},{"role":"user","parts":[{"text":"hi"}]}]}`)
	out, err := ensureGeminiRequestShape(body)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(out, &payload))
}

func TestCleanGeminiRequest_PreservesOrderAndEscaping(t *testing.T) {
	body := []byte(`{"contents":[{"role":"user","parts":[{"text":"<tag> & value"}]}],"tools":[{"functionDeclarations":[{"name":"f","parameters":{"$schema":"http://json-schema.org/draft-07/schema#","additionalProperties":false,"properties":{"a":{"type":"string"}}}}]}]}`)

	shaped, err := ensureGeminiRequestShape(body)
	require.NoError(t, err)
	cleaned, err := cleanGeminiRequest(shaped)
	require.NoError(t, err)
	raw := string(cleaned)

	require.Contains(t, raw, `"contents":[{"role":"user","parts":[{"text":"<USER_REQUEST>\n<tag> & value\n</USER_REQUEST>`)
	require.NotContains(t, raw, `\u003c`)
	require.NotContains(t, raw, `\u0026`)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(cleaned, &payload))
}

func TestWrapV1InternalRequest_ModelEnumMatchesModel(t *testing.T) {
	svc := &AntigravityGatewayService{}
	inner := []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`)

	out, err := svc.wrapV1InternalRequest("p", "gemini-4-neon-high", inner)
	require.NoError(t, err)
	require.Equal(t, "MODEL_PLACEHOLDER_M532", gjson.GetBytes(out, "request.labels.model_enum").String())

	out, err = svc.wrapV1InternalRequest("p", "gemini-4-carbon-medium", inner)
	require.NoError(t, err)
	require.Equal(t, "MODEL_PLACEHOLDER_M437", gjson.GetBytes(out, "request.labels.model_enum").String())
}

func TestWrapV1InternalRequest_SessionScopeAvoidsCrossAccountCollision(t *testing.T) {
	svc := &AntigravityGatewayService{}
	inner := []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)

	a1, err := svc.wrapV1InternalRequestWithScope("p", "gemini-4-hydrogen-tiered-high", inner, "antigravity-account:1")
	require.NoError(t, err)
	a2, err := svc.wrapV1InternalRequestWithScope("p", "gemini-4-hydrogen-tiered-high", inner, "antigravity-account:2")
	require.NoError(t, err)
	a1Again, err := svc.wrapV1InternalRequestWithScope("p", "gemini-4-hydrogen-tiered-high", inner, "antigravity-account:1")
	require.NoError(t, err)

	require.NotEqual(t, gjson.GetBytes(a1, "request.sessionId").String(), gjson.GetBytes(a2, "request.sessionId").String())
	require.NotEqual(t, gjson.GetBytes(a1, "request.labels.cascade_id").String(), gjson.GetBytes(a2, "request.labels.cascade_id").String())
	require.Equal(t, gjson.GetBytes(a1, "request.sessionId").String(), gjson.GetBytes(a1Again, "request.sessionId").String())
}

func TestEnsureGeminiRequestShapeWithLocation_UsesAccountTimezone(t *testing.T) {
	body := []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`)
	loc := time.FixedZone("Test/Minus0700", -7*3600)
	out, err := ensureGeminiRequestShapeWithLocation(body, loc)
	require.NoError(t, err)
	require.Contains(t, string(out), "-07:00.\\n</ADDITIONAL_METADATA>")
}

func TestWrapV1InternalRequest_MultiTurnTrajectoryFields(t *testing.T) {
	svc := &AntigravityGatewayService{}
	first := []byte(`{"contents":[{"role":"user","parts":[{"text":"first"}]}]}`)
	second := []byte(`{"contents":[{"role":"user","parts":[{"text":"first"}]},{"role":"model","parts":[{"text":"reply"}]},{"role":"user","parts":[{"text":"second"}]}]}`)

	out1, err := svc.wrapV1InternalRequestWithScope("p", "gemini-4-hydrogen-tiered-high", first, "antigravity-account:1")
	require.NoError(t, err)
	out2, err := svc.wrapV1InternalRequestWithScope("p", "gemini-4-hydrogen-tiered-high", second, "antigravity-account:1")
	require.NoError(t, err)

	require.Equal(t, gjson.GetBytes(out1, "request.labels.cascade_id").String(), gjson.GetBytes(out2, "request.labels.cascade_id").String())
	require.Equal(t, gjson.GetBytes(out1, "request.labels.trajectory_id").String(), gjson.GetBytes(out2, "request.labels.trajectory_id").String())
	require.Equal(t, gjson.GetBytes(out1, "request.sessionId").String(), gjson.GetBytes(out2, "request.sessionId").String())

	require.False(t, gjson.GetBytes(out1, "request.labels.last_execution_id").Exists())
	require.Equal(t, "0", gjson.GetBytes(out1, "request.labels.last_step_index").String())
	require.True(t, strings.HasSuffix(gjson.GetBytes(out1, "requestId").String(), "/1"))

	require.Equal(t, "2", gjson.GetBytes(out2, "request.labels.last_step_index").String())
	require.Equal(t, gjson.GetBytes(out2, "request.labels.trajectory_id").String()+"-1", gjson.GetBytes(out2, "request.labels.request_id").String())
	require.NotEmpty(t, gjson.GetBytes(out2, "request.labels.last_execution_id").String())
	require.True(t, strings.HasSuffix(gjson.GetBytes(out2, "requestId").String(), "/3"))
}
