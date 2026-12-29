package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestBuildParts_ThinkingBlockWithoutSignature 测试thinking block无signature时的处理
func TestBuildParts_ThinkingBlockWithoutSignature(t *testing.T) {
	tests := []struct {
		name              string
		content           string
		allowDummyThought bool
		expectedParts     int
		description       string
	}{
		{
			name: "Claude model - downgrade thinking to text without signature",
			content: `[
				{"type": "text", "text": "Hello"},
				{"type": "thinking", "thinking": "Let me think...", "signature": ""},
				{"type": "text", "text": "World"}
			]`,
			allowDummyThought: false,
			expectedParts:     3, // thinking 内容降级为普通 text part
			description:       "Claude模型缺少signature时应将thinking降级为text，并在上层禁用thinking mode",
		},
		{
			name: "Claude model - preserve thinking block with signature",
			content: `[
				{"type": "text", "text": "Hello"},
				{"type": "thinking", "thinking": "Let me think...", "signature": "sig_real_123"},
				{"type": "text", "text": "World"}
			]`,
			allowDummyThought: false,
			expectedParts:     3,
			description:       "Claude模型应透传带 signature 的 thinking block（用于 Vertex 签名链路）",
		},
		{
			name: "Gemini model - use dummy signature",
			content: `[
				{"type": "text", "text": "Hello"},
				{"type": "thinking", "thinking": "Let me think...", "signature": ""},
				{"type": "text", "text": "World"}
			]`,
			allowDummyThought: true,
			expectedParts:     3, // 三个block都保留，thinking使用dummy signature
			description:       "Gemini模型应该为无signature的thinking block使用dummy signature",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			toolIDToName := make(map[string]string)
			parts, _, err := buildParts(json.RawMessage(tt.content), toolIDToName, tt.allowDummyThought)

			if err != nil {
				t.Fatalf("buildParts() error = %v", err)
			}

			if len(parts) != tt.expectedParts {
				t.Errorf("%s: got %d parts, want %d parts", tt.description, len(parts), tt.expectedParts)
			}

			switch tt.name {
			case "Claude model - preserve thinking block with signature":
				if len(parts) != 3 {
					t.Fatalf("expected 3 parts, got %d", len(parts))
				}
				if !parts[1].Thought || parts[1].ThoughtSignature != "sig_real_123" {
					t.Fatalf("expected thought part with signature sig_real_123, got thought=%v signature=%q",
						parts[1].Thought, parts[1].ThoughtSignature)
				}
			case "Claude model - downgrade thinking to text without signature":
				if len(parts) != 3 {
					t.Fatalf("expected 3 parts, got %d", len(parts))
				}
				if parts[1].Thought {
					t.Fatalf("expected downgraded text part, got thought=%v signature=%q",
						parts[1].Thought, parts[1].ThoughtSignature)
				}
				if parts[1].Text != "Let me think..." {
					t.Fatalf("expected downgraded text %q, got %q", "Let me think...", parts[1].Text)
				}
			case "Gemini model - use dummy signature":
				if len(parts) != 3 {
					t.Fatalf("expected 3 parts, got %d", len(parts))
				}
				if !parts[1].Thought || parts[1].ThoughtSignature != DummyThoughtSignature {
					t.Fatalf("expected dummy thought signature, got thought=%v signature=%q",
						parts[1].Thought, parts[1].ThoughtSignature)
				}
			}
		})
	}
}

func TestBuildParts_ToolUseSignatureHandling(t *testing.T) {
	content := `[
		{"type": "tool_use", "id": "t1", "name": "Bash", "input": {"command": "ls"}, "signature": "sig_tool_abc"}
	]`

	t.Run("Gemini preserves provided tool_use signature", func(t *testing.T) {
		toolIDToName := make(map[string]string)
		parts, _, err := buildParts(json.RawMessage(content), toolIDToName, true)
		if err != nil {
			t.Fatalf("buildParts() error = %v", err)
		}
		if len(parts) != 1 || parts[0].FunctionCall == nil {
			t.Fatalf("expected 1 functionCall part, got %+v", parts)
		}
		if parts[0].ThoughtSignature != "sig_tool_abc" {
			t.Fatalf("expected preserved tool signature %q, got %q", "sig_tool_abc", parts[0].ThoughtSignature)
		}
	})

	t.Run("Gemini falls back to dummy tool_use signature when missing", func(t *testing.T) {
		contentNoSig := `[
			{"type": "tool_use", "id": "t1", "name": "Bash", "input": {"command": "ls"}}
		]`
		toolIDToName := make(map[string]string)
		parts, _, err := buildParts(json.RawMessage(contentNoSig), toolIDToName, true)
		if err != nil {
			t.Fatalf("buildParts() error = %v", err)
		}
		if len(parts) != 1 || parts[0].FunctionCall == nil {
			t.Fatalf("expected 1 functionCall part, got %+v", parts)
		}
		if parts[0].ThoughtSignature != DummyThoughtSignature {
			t.Fatalf("expected dummy tool signature %q, got %q", DummyThoughtSignature, parts[0].ThoughtSignature)
		}
	})

	t.Run("Claude model - preserve valid signature for tool_use", func(t *testing.T) {
		toolIDToName := make(map[string]string)
		parts, _, err := buildParts(json.RawMessage(content), toolIDToName, false)
		if err != nil {
			t.Fatalf("buildParts() error = %v", err)
		}
		if len(parts) != 1 || parts[0].FunctionCall == nil {
			t.Fatalf("expected 1 functionCall part, got %+v", parts)
		}
		// Claude 模型应透传有效的 signature（Vertex/Google 需要完整签名链路）
		if parts[0].ThoughtSignature != "sig_tool_abc" {
			t.Fatalf("expected preserved tool signature %q, got %q", "sig_tool_abc", parts[0].ThoughtSignature)
		}
	})
}

// TestBuildTools_CustomTypeTools 测试custom类型工具转换
func TestBuildTools_CustomTypeTools(t *testing.T) {
	tests := []struct {
		name           string
		tools          []ClaudeTool
		expectedClient int
		description    string
	}{
		{
			name: "Standard tool format",
			tools: []ClaudeTool{
				{
					Name:        "get_weather",
					Description: "Get weather information",
					InputSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"location": map[string]any{"type": "string"},
						},
					},
				},
			},
			expectedClient: 1,
			description:    "标准工具格式应该正常转换",
		},
		{
			name: "Custom type tool (MCP format)",
			tools: []ClaudeTool{
				{
					Type: "custom",
					Name: "mcp_tool",
					Custom: &ClaudeCustomToolSpec{
						Description: "MCP tool description",
						InputSchema: map[string]any{
							"type": "object",
							"properties": map[string]any{
								"param": map[string]any{"type": "string"},
							},
						},
					},
				},
			},
			expectedClient: 1,
			description:    "Custom类型工具应该从Custom字段读取description和input_schema",
		},
		{
			name: "Mixed standard and custom tools",
			tools: []ClaudeTool{
				{
					Name:        "standard_tool",
					Description: "Standard tool",
					InputSchema: map[string]any{"type": "object"},
				},
				{
					Type: "custom",
					Name: "custom_tool",
					Custom: &ClaudeCustomToolSpec{
						Description: "Custom tool",
						InputSchema: map[string]any{"type": "object"},
					},
				},
			},
			expectedClient: 2, // 官方内置工具之外追加 2 个客户端工具
			description:    "混合标准和custom工具应该都能正确转换",
		},
		{
			name: "Invalid custom tool - nil Custom field",
			tools: []ClaudeTool{
				{
					Type: "custom",
					Name: "invalid_custom",
					// Custom 为 nil
				},
			},
			expectedClient: 0, // 应该被跳过
			description:    "Custom字段为nil的custom工具应该被跳过",
		},
		{
			name: "Invalid custom tool - nil InputSchema",
			tools: []ClaudeTool{
				{
					Type: "custom",
					Name: "invalid_custom",
					Custom: &ClaudeCustomToolSpec{
						Description: "Invalid",
						// InputSchema 为 nil
					},
				},
			},
			expectedClient: 0, // 应该被跳过
			description:    "InputSchema为nil的custom工具应该被跳过",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := buildTools(tt.tools)

			if len(result) != 1 {
				t.Fatalf("%s: got %d tool declarations, want 1", tt.description, len(result))
			}
			builtins := len(OfficialBuiltinTools())
			require.Equal(t, builtins, 10, "官方内置工具声明应有 10 个")
			if len(result[0].FunctionDeclarations) != builtins+tt.expectedClient {
				t.Errorf("%s: got %d function declarations, want %d",
					tt.description, len(result[0].FunctionDeclarations), builtins+tt.expectedClient)
			}
		})
	}
}

func TestBuildTools_PreservesWebSearchAlongsideFunctions(t *testing.T) {
	tools := []ClaudeTool{
		{
			Name:        "get_weather",
			Description: "Get weather information",
			InputSchema: map[string]any{"type": "object"},
		},
		{
			Type: "web_search_20250305",
			Name: "web_search",
		},
	}

	result := buildTools(tools)
	require.Len(t, result, 2)
	builtins := len(OfficialBuiltinTools())
	require.Equal(t, builtins+1, len(result[0].FunctionDeclarations))
	require.Equal(t, "get_weather", result[0].FunctionDeclarations[builtins].Name)
	require.NotNil(t, result[1].GoogleSearch)
	require.NotNil(t, result[1].GoogleSearch.EnhancedContent)
	require.NotNil(t, result[1].GoogleSearch.EnhancedContent.ImageSearch)
	require.Equal(t, 5, result[1].GoogleSearch.EnhancedContent.ImageSearch.MaxResultCount)
}

func TestBuildGenerationConfig_ThinkingDynamicBudget(t *testing.T) {
	tests := []struct {
		name        string
		model       string
		thinking    *ThinkingConfig
		wantBudget  int
		wantPresent bool
	}{
		{
			name:        "enabled without budget defaults to dynamic (-1)",
			model:       "claude-opus-4-6-thinking",
			thinking:    &ThinkingConfig{Type: "enabled"},
			wantBudget:  -1,
			wantPresent: true,
		},
		{
			name:        "enabled with budget uses the provided value",
			model:       "claude-opus-4-6-thinking",
			thinking:    &ThinkingConfig{Type: "enabled", BudgetTokens: 1024},
			wantBudget:  1024,
			wantPresent: true,
		},
		{
			name:        "enabled with -1 budget uses dynamic (-1)",
			model:       "claude-opus-4-6-thinking",
			thinking:    &ThinkingConfig{Type: "enabled", BudgetTokens: -1},
			wantBudget:  -1,
			wantPresent: true,
		},
		{
			name:        "adaptive on opus4.6 maps to high budget (24576)",
			model:       "claude-opus-4-6-thinking",
			thinking:    &ThinkingConfig{Type: "adaptive", BudgetTokens: 20000},
			wantBudget:  ClaudeAdaptiveHighThinkingBudgetTokens,
			wantPresent: true,
		},
		{
			name:        "adaptive on non-opus model keeps default dynamic (-1)",
			model:       "claude-sonnet-4-5-thinking",
			thinking:    &ThinkingConfig{Type: "adaptive"},
			wantBudget:  -1,
			wantPresent: true,
		},
		{
			name:        "disabled does not emit thinkingConfig",
			model:       "claude-opus-4-6-thinking",
			thinking:    &ThinkingConfig{Type: "disabled", BudgetTokens: 1024},
			wantBudget:  0,
			wantPresent: false,
		},
		{
			name:        "nil thinking does not emit thinkingConfig",
			model:       "claude-opus-4-6-thinking",
			thinking:    nil,
			wantBudget:  0,
			wantPresent: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &ClaudeRequest{
				Model:    tt.model,
				Thinking: tt.thinking,
			}
			cfg := buildGenerationConfig(req)
			if cfg == nil {
				t.Fatalf("expected non-nil generationConfig")
			}

			if tt.wantPresent {
				if cfg.ThinkingConfig == nil {
					t.Fatalf("expected thinkingConfig to be present")
				}
				if !cfg.ThinkingConfig.IncludeThoughts {
					t.Fatalf("expected includeThoughts=true")
				}
				if cfg.ThinkingConfig.ThinkingBudget != tt.wantBudget {
					t.Fatalf("expected thinkingBudget=%d, got %d", tt.wantBudget, cfg.ThinkingConfig.ThinkingBudget)
				}
				return
			}

			if cfg.ThinkingConfig != nil {
				t.Fatalf("expected thinkingConfig to be nil, got %+v", cfg.ThinkingConfig)
			}
		})
	}
}

func TestTransformClaudeToGeminiWithOptions_PreservesBillingHeaderSystemBlock(t *testing.T) {
	tests := []struct {
		name   string
		system json.RawMessage
	}{
		{
			name:   "system array",
			system: json.RawMessage(`[{"type":"text","text":"x-anthropic-billing-header keep"}]`),
		},
		{
			name:   "system string",
			system: json.RawMessage(`"x-anthropic-billing-header keep"`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claudeReq := &ClaudeRequest{
				Model:  "claude-3-5-sonnet-latest",
				System: tt.system,
				Messages: []ClaudeMessage{
					{
						Role:    "user",
						Content: json.RawMessage(`[{"type":"text","text":"hello"}]`),
					},
				},
			}

			body, err := TransformClaudeToGeminiWithOptions(claudeReq, "project-1", "gemini-2.5-flash", DefaultTransformOptions())
			require.NoError(t, err)

			var req V1InternalRequest
			require.NoError(t, json.Unmarshal(body, &req))
			require.NotNil(t, req.Request.SystemInstruction)

			found := false
			for _, part := range req.Request.SystemInstruction.Parts {
				if strings.Contains(part.Text, "x-anthropic-billing-header keep") {
					found = true
					break
				}
			}

			require.True(t, found, "转换后的 systemInstruction 应保留 x-anthropic-billing-header 内容")
		})
	}
}

func TestTransformClaudeToGeminiWithOptions_PreservesWebSearchAlongsideFunctions(t *testing.T) {
	claudeReq := &ClaudeRequest{
		Model: "claude-3-5-sonnet-latest",
		Messages: []ClaudeMessage{
			{
				Role:    "user",
				Content: json.RawMessage(`[{"type":"text","text":"hello"}]`),
			},
		},
		Tools: []ClaudeTool{
			{
				Name:        "get_weather",
				Description: "Get weather information",
				InputSchema: map[string]any{"type": "object"},
			},
			{
				Type: "web_search_20250305",
				Name: "web_search",
			},
		},
	}

	body, err := TransformClaudeToGeminiWithOptions(claudeReq, "project-1", "gemini-2.5-flash", DefaultTransformOptions())
	require.NoError(t, err)

	var req V1InternalRequest
	require.NoError(t, json.Unmarshal(body, &req))
	require.Len(t, req.Request.Tools, 2)
	builtins := len(OfficialBuiltinTools())
	require.Equal(t, builtins+1, len(req.Request.Tools[0].FunctionDeclarations))
	require.Equal(t, "get_weather", req.Request.Tools[0].FunctionDeclarations[builtins].Name)
	require.NotNil(t, req.Request.Tools[1].GoogleSearch)
}

func TestTransformClaudeToGemini_SessionIDMatchesOfficialShape(t *testing.T) {
	newReq := func(userID, text string) *ClaudeRequest {
		req := &ClaudeRequest{
			Model: "claude-3-5-sonnet-latest",
			Messages: []ClaudeMessage{
				{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"` + text + `"}]`)},
			},
		}
		if userID != "" {
			req.Metadata = &ClaudeMetadata{UserID: userID}
		}
		return req
	}

	// 同一会话（同一 metadata.user_id）多轮请求应得到同一个 sessionId，且为有符号 int64 十进制。
	first, err := TransformClaudeToGeminiWithOptions(newReq("user_abc_session_1", "say hi"), "p", "gemini-2.5-flash", DefaultTransformOptions())
	require.NoError(t, err)
	second, err := TransformClaudeToGeminiWithOptions(newReq("user_abc_session_1", "second turn"), "p", "gemini-2.5-flash", DefaultTransformOptions())
	require.NoError(t, err)
	var r1, r2 V1InternalRequest
	require.NoError(t, json.Unmarshal(first, &r1))
	require.NoError(t, json.Unmarshal(second, &r2))
	require.Equal(t, r1.Request.SessionID, r2.Request.SessionID)
	_, parseErr := strconv.ParseInt(r1.Request.SessionID, 10, 64)
	require.NoError(t, parseErr, "sessionId 应为有符号 int64 十进制: %q", r1.Request.SessionID)

	// 不同会话应得到不同 sessionId。
	other, err := TransformClaudeToGeminiWithOptions(newReq("user_abc_session_2", "say hi"), "p", "gemini-2.5-flash", DefaultTransformOptions())
	require.NoError(t, err)
	var r3 V1InternalRequest
	require.NoError(t, json.Unmarshal(other, &r3))
	require.NotEqual(t, r1.Request.SessionID, r3.Request.SessionID)

	// 没有 metadata.user_id 时，相同首条消息仍稳定。
	plain1, err := TransformClaudeToGeminiWithOptions(newReq("", "say hi"), "p", "gemini-2.5-flash", DefaultTransformOptions())
	require.NoError(t, err)
	plain2, err := TransformClaudeToGeminiWithOptions(newReq("", "say hi"), "p", "gemini-2.5-flash", DefaultTransformOptions())
	require.NoError(t, err)
	var p1, p2 V1InternalRequest
	require.NoError(t, json.Unmarshal(plain1, &p1))
	require.NoError(t, json.Unmarshal(plain2, &p2))
	require.Equal(t, p1.Request.SessionID, p2.Request.SessionID)
	_, parseErr = strconv.ParseInt(p1.Request.SessionID, 10, 64)
	require.NoError(t, parseErr)
}

func TestTransformClaudeToGemini_RequestIDAndNoToolConfig(t *testing.T) {
	claudeReq := &ClaudeRequest{
		Model: "claude-3-5-sonnet-latest",
		Messages: []ClaudeMessage{
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"hello"}]`)},
		},
	}
	body, err := TransformClaudeToGeminiWithOptions(claudeReq, "project-1", "gemini-2.5-flash", DefaultTransformOptions())
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(body, &raw))
	reqID, _ := raw["requestId"].(string)
	require.Regexp(t, `^agent/[0-9a-f-]{36}/\d+/[0-9a-f-]{36}/1$`, reqID)

	var req V1InternalRequest
	require.NoError(t, json.Unmarshal(body, &req))
	require.Nil(t, req.Request.ToolConfig, "官方客户端不发送 toolConfig")
}

func TestTransformClaudeToGemini_LabelsAndFieldOrder(t *testing.T) {
	claudeReq := &ClaudeRequest{
		Model: "claude-3-5-sonnet-latest",
		Messages: []ClaudeMessage{
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"hello"}]`)},
		},
		Tools: []ClaudeTool{{Name: "get_weather", InputSchema: map[string]any{"type": "object"}}},
	}
	body, err := TransformClaudeToGeminiWithOptions(claudeReq, "project-1", "gemini-2.5-flash", DefaultTransformOptions())
	require.NoError(t, err)

	var req V1InternalRequest
	require.NoError(t, json.Unmarshal(body, &req))

	// labels 与 requestId 共用同一组 UUID。
	parts := strings.Split(req.RequestID, "/")
	require.Len(t, parts, 5)
	require.Equal(t, "agent", parts[0])
	convID, trajID := parts[1], parts[3]

	labels := req.Request.Labels
	require.Equal(t, convID, labels["cascade_id"])
	require.Equal(t, convID, labels["root_cascade_id"])
	require.Equal(t, trajID, labels["trajectory_id"])
	require.Equal(t, trajID+"-0", labels["request_id"])
	require.Equal(t, "0", labels["last_step_index"])
	require.Equal(t, "MODEL_GOOGLE_GEMINI_2_5_FLASH", labels["model_enum"])
	require.Equal(t, "CORTEX_TRAJECTORY_SOURCE_AGENT_API", labels["trajectory_source"])
	require.Equal(t, "false", labels["used_claude"])
	require.Equal(t, "false", labels["used_claude_conservative"])
	require.Equal(t, "false", labels["used_non_gemini_model"])

	// 内层字段顺序与官方抓包一致：contents, systemInstruction, tools, labels, generationConfig, sessionId。
	raw := string(body)
	order := []string{`"contents"`, `"systemInstruction"`, `"tools"`, `"labels"`, `"generationConfig"`, `"sessionId"`}
	last := -1
	for _, key := range order {
		idx := strings.Index(raw, key)
		require.Greater(t, idx, last, "字段 %s 顺序不对: %s", key, raw)
		last = idx
	}
}

func TestBuildGenerationConfig_Gemini4UsesThinkingLevelAndMaxOutput(t *testing.T) {
	req := &ClaudeRequest{
		Model:    "gemini-4-hydrogen-tiered-high",
		Thinking: &ThinkingConfig{Type: "enabled", BudgetTokens: 24576},
	}
	cfg := buildGenerationConfig(req)
	require.NotNil(t, cfg.ThinkingConfig)
	require.Equal(t, "HIGH", cfg.ThinkingConfig.ThinkingLevel)
	require.Equal(t, 0, cfg.ThinkingConfig.ThinkingBudget)
	require.Equal(t, 262144, cfg.MaxOutputTokens)

	low := buildGenerationConfig(&ClaudeRequest{
		Model:    "gemini-4-hydrogen-tiered-high",
		Thinking: &ThinkingConfig{Type: "enabled", BudgetTokens: 1024},
	})
	require.Equal(t, "LOW", low.ThinkingConfig.ThinkingLevel)
}

func TestTransformClaudeToGemini_WrapsUserRequestAndMetadata(t *testing.T) {
	claudeReq := &ClaudeRequest{
		Model: "claude-3-5-sonnet-latest",
		Messages: []ClaudeMessage{
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"say hi"}]`)},
		},
	}
	body, err := TransformClaudeToGeminiWithOptions(claudeReq, "project-1", "gemini-4-hydrogen-tiered-high", DefaultTransformOptions())
	require.NoError(t, err)

	var req V1InternalRequest
	require.NoError(t, json.Unmarshal(body, &req))
	require.Len(t, req.Request.Contents, 1)
	text := req.Request.Contents[0].Parts[0].Text
	require.Contains(t, text, "<USER_REQUEST>\nsay hi\n</USER_REQUEST>")
	require.Contains(t, text, "<ADDITIONAL_METADATA>\nThe current local time is: ")
	require.Contains(t, text, "\n</ADDITIONAL_METADATA>")
	require.NotContains(t, req.RequestID, "checkpoint")
}

func TestNewCheckpointRequest_OfficialShape(t *testing.T) {
	body, err := NewCheckpointRequest("project-1", "-6519614617997470589", "say hi")
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(body, &raw))
	reqID, _ := raw["requestId"].(string)
	require.Regexp(t, `^checkpoint/[0-9a-f-]{36}$`, reqID)
	require.Equal(t, "checkpoint", raw["requestType"])
	require.Equal(t, CheckpointModel, raw["model"])
	require.Equal(t, "antigravity", raw["userAgent"])

	rawStr := string(body)
	order := []string{`"project"`, `"requestId"`, `"request"`, `"contents"`, `"systemInstruction"`, `"generationConfig"`, `"sessionId"`, `"model"`, `"userAgent"`, `"requestType"`}
	last := -1
	for _, key := range order {
		idx := strings.Index(rawStr, key)
		require.Greater(t, idx, last, "checkpoint 字段顺序不对: %s", key)
		last = idx
	}
	require.Contains(t, rawStr, `"thinkingLevel":"LOW"`)
	require.NotContains(t, rawStr, `"labels"`)
}

func TestTransformClaudeToGemini_RawJSONMatchesOfficialEscaping(t *testing.T) {
	claudeReq := &ClaudeRequest{
		Model: "claude-3-5-sonnet-latest",
		Messages: []ClaudeMessage{
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"a & b <tag>"}]`)},
		},
	}
	body, err := TransformClaudeToGeminiWithOptions(claudeReq, "project-1", "gemini-4-hydrogen-tiered-high", DefaultTransformOptions())
	require.NoError(t, err)
	raw := string(body)
	require.Contains(t, raw, "<USER_REQUEST>")
	require.Contains(t, raw, "</USER_REQUEST>")
	require.NotContains(t, raw, `\u003c`)
	require.NotContains(t, raw, `\u0026`)

	var req V1InternalRequest
	require.NoError(t, json.Unmarshal(body, &req))
	require.Len(t, req.Request.SystemInstruction.Parts, 1, "官方 systemInstruction 为单个 text part")
}

func TestConversationIDForSeed_IsUUIDv4Shape(t *testing.T) {
	id := ConversationIDForSeed("session-seed")
	require.Len(t, id, 36)
	require.Equal(t, byte('4'), id[14], "会话 UUID 版本位应为 v4: %s", id)
	require.Contains(t, "89ab", string(id[19]))
	require.Equal(t, id, ConversationIDForSeed("session-seed"))
	require.NotEqual(t, id, ConversationIDForSeed("other-seed"))
}

func TestNewCheckpointRequest_RawJSONNoHTMLEscaping(t *testing.T) {
	body, err := NewCheckpointRequest("project-1", "-1", "a & b <tag>")
	require.NoError(t, err)
	raw := string(body)
	require.Contains(t, raw, `"text":"a & b <tag>"`)
	require.NotContains(t, raw, `\u003c`)
}

func TestRenderOfficialSystemInstruction_MatchesOfficialPrompt(t *testing.T) {
	id := ConversationIDForSeed("session-seed")
	text := renderOfficialSystemInstruction(id)
	require.NotContains(t, text, "{{")
	for _, section := range []string{
		"<identity>", "</identity>", "<terminal_sandbox>", "</terminal_sandbox>",
		"<artifacts>", "</artifacts>", "<guidelines>", "</guidelines>",
		"<work_efficiently>", "</work_efficiently>", "<communication_style>", "</communication_style>",
		"<slash_commands>", "</slash_commands>", "<messaging>", "</messaging>",
		"<user_information>", "</user_information>",
	} {
		require.Contains(t, text, section)
	}
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	appDataDir := filepath.Join(home, ".gemini", "antigravity-cli")
	require.Contains(t, text, "App Data Directory: "+appDataDir)
	require.Contains(t, text, "Conversation ID: "+id)
	require.Contains(t, text, "Artifact Directory Path: "+filepath.Join(appDataDir, "brain", id))
}

func TestTransformClaudeToGemini_SystemInstructionUsesOfficialPrompt(t *testing.T) {
	claudeReq := &ClaudeRequest{
		Model:     "gemini-4-hydrogen-tiered-high",
		MaxTokens: 1024,
		Messages:  []ClaudeMessage{{Role: "user", Content: json.RawMessage(`"hello"`)}},
		Metadata:  &ClaudeMetadata{UserID: "user-42"},
	}
	body, err := TransformClaudeToGeminiWithOptions(claudeReq, "project-1", "gemini-4-hydrogen-tiered-high", DefaultTransformOptions())
	require.NoError(t, err)
	var req V1InternalRequest
	require.NoError(t, json.Unmarshal(body, &req))
	require.Len(t, req.Request.SystemInstruction.Parts, 1)
	text := req.Request.SystemInstruction.Parts[0].Text
	require.Equal(t, renderOfficialSystemInstruction(ConversationIDForSeed("user-42")), text, "无用户 system prompt 时应与官方 systemInstruction 完全一致")
	require.NotContains(t, text, "{{")
	require.NotContains(t, text, "SYSTEM_PROMPT_END")
	require.NotContains(t, text, "internal initialization logs")
}

func TestBuildGenerationConfig_GeminiLevelModelDefaultsThinking(t *testing.T) {
	cfg := buildGenerationConfig(&ClaudeRequest{Model: "gemini-4-hydrogen-tiered-high"})
	require.NotNil(t, cfg.ThinkingConfig)
	require.True(t, cfg.ThinkingConfig.IncludeThoughts)
	require.Equal(t, "HIGH", cfg.ThinkingConfig.ThinkingLevel)
	require.Equal(t, 0, cfg.ThinkingConfig.ThinkingBudget)

	low := buildGenerationConfig(&ClaudeRequest{Model: "gemini-4-hydrogen-tiered-low"})
	require.NotNil(t, low.ThinkingConfig)
	require.Equal(t, "LOW", low.ThinkingConfig.ThinkingLevel)

	disabled := buildGenerationConfig(&ClaudeRequest{Model: "gemini-4-hydrogen-tiered-high", Thinking: &ThinkingConfig{Type: "disabled"}})
	require.Nil(t, disabled.ThinkingConfig)
}

func TestOfficialBuiltinTools_MatchOfficialDeclaration(t *testing.T) {
	decls := OfficialBuiltinTools()
	names := make([]string, 0, len(decls))
	for _, d := range decls {
		names = append(names, d.Name)
	}
	require.Equal(t, []string{
		"read_file", "run_command", "manage_task", "send_message", "schedule",
		"write_file", "edit_file", "generate_image", "search_web", "ask_question",
	}, names)

	raw, err := MarshalJSONNoEscape(decls[0])
	require.NoError(t, err)
	// 官方参数的字段顺序与类型大小写需原样保留（type 在前、类型为大写）。
	require.Contains(t, string(raw), `"parameters":{"type":"OBJECT","properties":{`)
	require.Contains(t, string(raw), `"required":["Path"]}`)
}

func TestModelEnumForModel(t *testing.T) {
	cases := map[string]string{
		"gemini-4-hydrogen-tiered-high":  "MODEL_PLACEHOLDER_M530",
		"gemini-4-hydrogen-tiered-xhigh": "MODEL_PLACEHOLDER_M531",
		"gemini-4-hydrogen-high":         "MODEL_PLACEHOLDER_M525",
		"gemini-4-neon-high":             "MODEL_PLACEHOLDER_M532",
		"gemini-4-neon-medium":           "MODEL_PLACEHOLDER_M533",
		"gemini-4-carbon-high":           "MODEL_PLACEHOLDER_M427",
		"gemini-4-carbon-medium":         "MODEL_PLACEHOLDER_M437",
		"gemini-4-carbon-low":            "MODEL_PLACEHOLDER_M438",
		"gemini-helium-high":             "MODEL_PLACEHOLDER_M556",
		"gemini-helium-tiered-high":      "MODEL_PLACEHOLDER_M561",
		"gemini-helium-tiered-xhigh":     "MODEL_PLACEHOLDER_M562",
		"gemini-3.8-flash-tiered":        "MODEL_PLACEHOLDER_M322",
		"gemini-3.5-flash-lite":          "MODEL_PLACEHOLDER_M198",
		"unknown-model":                  "MODEL_PLACEHOLDER_M530",
	}
	for model, want := range cases {
		require.Equal(t, want, ModelEnumForModel(model), model)
	}
}

func TestLabelsForModelUsesWireModelEnum(t *testing.T) {
	meta := AgentRequestMeta{ConversationID: "c", TrajectoryID: "t"}
	require.Equal(t, "MODEL_PLACEHOLDER_M532", meta.LabelsForModel("gemini-4-neon-high")["model_enum"])
	require.Equal(t, "MODEL_PLACEHOLDER_M530", meta.Labels()["model_enum"])
}

func TestTransformClaudeToGemini_UsesAccountTimezone(t *testing.T) {
	loc := time.FixedZone("Test/Plus0530", 5*3600+30*60)
	req := &ClaudeRequest{
		Model: "gemini-4-hydrogen-tiered-high",
		Messages: []ClaudeMessage{
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"hello"}]`)},
		},
	}
	opts := DefaultTransformOptions()
	opts.Timezone = loc
	body, err := TransformClaudeToGeminiWithOptions(req, "project-1", "gemini-4-hydrogen-tiered-high", opts)
	require.NoError(t, err)
	require.Contains(t, string(body), "The current local time is: ")
	require.Contains(t, string(body), "+05:30.\\n</ADDITIONAL_METADATA>")
}

func TestTransformClaudeToGemini_MultiTurnTrajectoryFields(t *testing.T) {
	req1 := &ClaudeRequest{
		Model: "gemini-4-hydrogen-tiered-high",
		Messages: []ClaudeMessage{
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"first"}]`)},
		},
	}
	body1, err := TransformClaudeToGemini(req1, "project-1", "gemini-4-hydrogen-tiered-high")
	require.NoError(t, err)
	var out1 V1InternalRequest
	require.NoError(t, json.Unmarshal(body1, &out1))

	req2 := &ClaudeRequest{
		Model: "gemini-4-hydrogen-tiered-high",
		Messages: []ClaudeMessage{
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"first"}]`)},
			{Role: "assistant", Content: json.RawMessage(`[{"type":"text","text":"reply"}]`)},
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"second"}]`)},
		},
	}
	body2, err := TransformClaudeToGemini(req2, "project-1", "gemini-4-hydrogen-tiered-high")
	require.NoError(t, err)
	var out2 V1InternalRequest
	require.NoError(t, json.Unmarshal(body2, &out2))

	require.Equal(t, out1.Request.Labels["cascade_id"], out2.Request.Labels["cascade_id"])
	require.Equal(t, out1.Request.Labels["trajectory_id"], out2.Request.Labels["trajectory_id"])
	require.Equal(t, out1.Request.SessionID, out2.Request.SessionID)
	require.NotContains(t, out1.Request.Labels, "last_execution_id")
	require.Equal(t, "0", out1.Request.Labels["last_step_index"])
	require.Equal(t, out1.Request.Labels["trajectory_id"]+"-0", out1.Request.Labels["request_id"])
	require.True(t, strings.HasSuffix(out1.RequestID, "/1"))

	require.Equal(t, "2", out2.Request.Labels["last_step_index"])
	require.Equal(t, out2.Request.Labels["trajectory_id"]+"-1", out2.Request.Labels["request_id"])
	require.NotEmpty(t, out2.Request.Labels["last_execution_id"])
	require.True(t, strings.HasSuffix(out2.RequestID, "/3"))
}
