package antigravity

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	sessionRand      = rand.New(rand.NewSource(time.Now().UnixNano()))
	sessionRandMutex sync.Mutex
)

// generateStableSessionID 生成与官方客户端一致的会话级 session ID：
// 每个会话一个随机有符号 int64 的十进制字符串（可正可负），同一会话内所有请求保持一致。
// seed 为空时退回随机值。
func generateStableSessionID(seed string) string {
	if seed != "" {
		h := sha256.Sum256([]byte(seed))
		return strconv.FormatInt(int64(binary.BigEndian.Uint64(h[:8])), 10)
	}
	// 回退：生成随机 session ID
	sessionRandMutex.Lock()
	n := int64(sessionRand.Uint64())
	sessionRandMutex.Unlock()
	return strconv.FormatInt(n, 10)
}

// ConversationIDForSeed 由会话种子派生稳定的会话 UUID（同一会话的会话 ID 保持一致）。
func ConversationIDForSeed(seed string) string {
	if seed == "" {
		return uuid.New().String()
	}
	// 官方客户端会话 UUID 为 v4（随机）形态；这里用 SHA-256 派生但写入 v4 版本位，
	// 既保证同一会话稳定，又保持与官方一致的 UUID 版本/变体格式。
	h := sha256.Sum256([]byte("antigravity-conversation:" + seed))
	var u uuid.UUID
	copy(u[:], h[:16])
	u[6] = (u[6] & 0x0f) | 0x40
	u[8] = (u[8] & 0x3f) | 0x80
	return u.String()
}

// TrajectoryIDForConversation 由会话 UUID 派生稳定的轨迹 UUID。
// 官方客户端同一会话的所有轮次共用同一个 trajectory_id。
func TrajectoryIDForConversation(conversationID string) string {
	if conversationID == "" {
		return uuid.New().String()
	}
	h := sha256.Sum256([]byte("antigravity-trajectory:" + conversationID))
	var u uuid.UUID
	copy(u[:], h[:16])
	u[6] = (u[6] & 0x0f) | 0x40
	u[8] = (u[8] & 0x3f) | 0x80
	return u.String()
}

// ExecutionIDForConversationStep 由会话与步骤号派生稳定的执行 UUID，
// 用于多轮请求 labels 中的 last_execution_id。
func ExecutionIDForConversationStep(conversationID string, step int) string {
	h := sha256.Sum256([]byte("antigravity-execution:" + conversationID + ":" + strconv.Itoa(step)))
	var u uuid.UUID
	copy(u[:], h[:16])
	u[6] = (u[6] & 0x0f) | 0x40
	u[8] = (u[8] & 0x3f) | 0x80
	return u.String()
}

// AgentRequestMeta 官方客户端主请求的 requestId 与 labels 共用的会话/轨迹标识。
type AgentRequestMeta struct {
	ConversationID  string
	TrajectoryID    string
	RequestID       string
	StepIndex       int
	RequestIndex    int
	LastExecutionID string
}

// NewAgentRequestMeta 生成单轮请求的官方客户端元数据。
func NewAgentRequestMeta(conversationID string) AgentRequestMeta {
	return NewAgentRequestMetaForTurn(conversationID, 1, 1)
}

// NewAgentRequestMetaForTurn 按会话轮次生成官方客户端元数据：
//   - contentsCount 为本次请求携带的 contents 条数，last_step_index = contentsCount-1，
//     requestId 末尾步骤号 = last_step_index+1；
//   - userTurnCount 为用户轮次数，labels.request_id 后缀 = userTurnCount-1；
//   - 非首轮请求附带 last_execution_id。
func NewAgentRequestMetaForTurn(conversationID string, contentsCount, userTurnCount int) AgentRequestMeta {
	if conversationID == "" {
		conversationID = uuid.New().String()
	}
	stepIndex := contentsCount - 1
	if stepIndex < 0 {
		stepIndex = 0
	}
	requestIndex := userTurnCount - 1
	if requestIndex < 0 {
		requestIndex = 0
	}
	trajectoryID := TrajectoryIDForConversation(conversationID)
	lastExecutionID := ""
	if stepIndex > 0 {
		prevStep := stepIndex - 2
		if prevStep < 0 {
			prevStep = 0
		}
		lastExecutionID = ExecutionIDForConversationStep(conversationID, prevStep)
	}
	return AgentRequestMeta{
		ConversationID:  conversationID,
		TrajectoryID:    trajectoryID,
		RequestID:       fmt.Sprintf("agent/%s/%d/%s/%d", conversationID, time.Now().UnixMilli(), trajectoryID, stepIndex+1),
		StepIndex:       stepIndex,
		RequestIndex:    requestIndex,
		LastExecutionID: lastExecutionID,
	}
}

// TurnCounts 统计 contents 条数与用户轮次数，用于多轮轨迹字段。
func TurnCounts(contents []GeminiContent) (contentsCount, userTurnCount int) {
	contentsCount = len(contents)
	for _, content := range contents {
		if content.Role != "user" {
			continue
		}
		for _, part := range content.Parts {
			if part.Thought || part.FunctionCall != nil || part.FunctionResponse != nil || part.InlineData != nil {
				continue
			}
			if strings.TrimSpace(part.Text) != "" {
				userTurnCount++
				break
			}
		}
	}
	return contentsCount, userTurnCount
}

// TurnCountsFromRawContents 从原始 contents JSON 统计条数与用户轮次数。
func TurnCountsFromRawContents(raw json.RawMessage) (contentsCount, userTurnCount int) {
	if len(raw) == 0 {
		return 0, 0
	}
	var contents []GeminiContent
	if err := json.Unmarshal(raw, &contents); err != nil {
		return 0, 0
	}
	return TurnCounts(contents)
}

// defaultModelEnum 与官方客户端抓包一致的模型枚举默认值（gemini-4-hydrogen-tiered-high）。
const defaultModelEnum = "MODEL_PLACEHOLDER_M530"

// wireModelEnums 官方客户端模型目录中的 wire 模型 ID 与 labels.model_enum 的对应关系。
var wireModelEnums = map[string]string{
	"claude-opus-5-5-high":           "MODEL_PLACEHOLDER_M402",
	"claude-opus-5-5-low":            "MODEL_PLACEHOLDER_M400",
	"claude-opus-5-5-medium":         "MODEL_PLACEHOLDER_M401",
	"claude-sonnet-5-5-high":         "MODEL_PLACEHOLDER_M405",
	"claude-sonnet-5-5-low":          "MODEL_PLACEHOLDER_M403",
	"claude-sonnet-5-5-medium":       "MODEL_PLACEHOLDER_M404",
	"gemini-2.5-flash":               "MODEL_GOOGLE_GEMINI_2_5_FLASH",
	"gemini-2.5-flash-lite":          "MODEL_GOOGLE_GEMINI_2_5_FLASH_LITE",
	"gemini-2.5-flash-thinking":      "MODEL_GOOGLE_GEMINI_2_5_FLASH_THINKING",
	"gemini-3-flash":                 "MODEL_PLACEHOLDER_M18",
	"gemini-3.1-flash-image":         "MODEL_PLACEHOLDER_M21",
	"gemini-3.1-flash-lite":          "MODEL_PLACEHOLDER_M50",
	"gemini-3.5-flash-lite":          "MODEL_PLACEHOLDER_M198",
	"gemini-3.8-flash-tiered":        "MODEL_PLACEHOLDER_M322",
	"gemini-4-carbon-high":           "MODEL_PLACEHOLDER_M427",
	"gemini-4-carbon-medium":         "MODEL_PLACEHOLDER_M437",
	"gemini-4-carbon-low":            "MODEL_PLACEHOLDER_M438",
	"gemini-4-hydrogen-high":         "MODEL_PLACEHOLDER_M525",
	"gemini-4-hydrogen-medium":       "MODEL_PLACEHOLDER_M526",
	"gemini-4-hydrogen-low":          "MODEL_PLACEHOLDER_M527",
	"gemini-4-hydrogen-xhigh":        "MODEL_PLACEHOLDER_M528",
	"gemini-4-hydrogen-tiered-high":  "MODEL_PLACEHOLDER_M530",
	"gemini-4-hydrogen-tiered-xhigh": "MODEL_PLACEHOLDER_M531",
	"gemini-4-hydrogen-sonar":        "MODEL_PLACEHOLDER_M578",
	"gemini-4-neon-high":             "MODEL_PLACEHOLDER_M532",
	"gemini-4-neon-medium":           "MODEL_PLACEHOLDER_M533",
	"gemini-4-neon-low":              "MODEL_PLACEHOLDER_M534",
	"gemini-4-neon-xhigh":            "MODEL_PLACEHOLDER_M535",
	"gemini-helium-high":             "MODEL_PLACEHOLDER_M556",
	"gemini-helium-medium":           "MODEL_PLACEHOLDER_M557",
	"gemini-helium-low":              "MODEL_PLACEHOLDER_M558",
	"gemini-helium-xhigh":            "MODEL_PLACEHOLDER_M559",
	"gemini-helium-tiered-high":      "MODEL_PLACEHOLDER_M561",
	"gemini-helium-tiered-xhigh":     "MODEL_PLACEHOLDER_M562",
	"gemini-nano-banana-3":           "MODEL_PLACEHOLDER_M470",
	"gemini-pro-orchestrator":        "MODEL_PLACEHOLDER_M667",
	"gemini-pro-orchestrator-neon":   "MODEL_PLACEHOLDER_M537",
	"gemini-flash-worker-agy":        "MODEL_PLACEHOLDER_M669",
	"tab_flash_lite_preview":         "MODEL_PLACEHOLDER_M19",
	"tab_jump_flash_lite_preview":    "MODEL_PLACEHOLDER_M28",
}

// ModelEnumForModel 返回官方客户端对指定 wire 模型使用的 labels.model_enum；
// 未知模型回退到默认占位值。
func ModelEnumForModel(model string) string {
	if enum, ok := wireModelEnums[strings.TrimSpace(model)]; ok {
		return enum
	}
	return defaultModelEnum
}

// Labels 返回官方客户端主请求携带的 labels 字段（使用默认 model_enum）。
func (m AgentRequestMeta) Labels() map[string]string {
	return m.LabelsForModel("")
}

// LabelsForModel 返回官方客户端主请求携带的 labels 字段，model_enum 与实际 wire 模型一致。
func (m AgentRequestMeta) LabelsForModel(model string) map[string]string {
	labels := map[string]string{
		"cascade_id":               m.ConversationID,
		"last_step_index":          strconv.Itoa(m.StepIndex),
		"model_enum":               ModelEnumForModel(model),
		"request_id":               m.TrajectoryID + "-" + strconv.Itoa(m.RequestIndex),
		"root_cascade_id":          m.ConversationID,
		"trajectory_id":            m.TrajectoryID,
		"trajectory_source":        "CORTEX_TRAJECTORY_SOURCE_AGENT_API",
		"used_claude":              "false",
		"used_claude_conservative": "false",
		"used_non_gemini_model":    "false",
	}
	if m.LastExecutionID != "" {
		labels["last_execution_id"] = m.LastExecutionID
	}
	return labels
}

// NewAgentRequestID 生成官方客户端格式的 requestId：
// agent/<会话UUID>/<毫秒时间戳>/<轨迹UUID>/<步骤号>
func NewAgentRequestID(conversationID string) string {
	return NewAgentRequestMeta(conversationID).RequestID
}

// firstUserMessageText 返回首条用户消息的文本，用作会话种子。
func firstUserMessageText(contents []GeminiContent) string {
	for _, content := range contents {
		if content.Role == "user" && len(content.Parts) > 0 {
			if text := content.Parts[0].Text; text != "" {
				return text
			}
		}
	}
	return ""
}

// FirstUserText 返回首条用户消息文本，供 checkpoint 等场景使用。
func FirstUserText(contents []GeminiContent) string {
	return firstUserMessageText(contents)
}

// FirstClaudeUserText 从 Claude 请求消息中提取首条用户文本。
func FirstClaudeUserText(messages []ClaudeMessage) string {
	for _, msg := range messages {
		if msg.Role != "user" {
			continue
		}
		var text string
		if err := json.Unmarshal(msg.Content, &text); err == nil {
			if strings.TrimSpace(text) != "" {
				return text
			}
			continue
		}
		var blocks []ContentBlock
		if err := json.Unmarshal(msg.Content, &blocks); err == nil {
			for _, block := range blocks {
				if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
					return block.Text
				}
			}
		}
	}
	return ""
}

// wrapUserContents 对齐官方客户端：用户文本包在 <USER_REQUEST> 中，最后一条用户消息附加本地时间元数据。
func wrapUserContents(contents []GeminiContent, loc *time.Location) []GeminiContent {
	nowTime := time.Now()
	if loc != nil {
		nowTime = nowTime.In(loc)
	}
	now := nowTime.Format(time.RFC3339)
	lastUser := -1
	lastPart := -1
	for i := range contents {
		if contents[i].Role != "user" {
			continue
		}
		for j := range contents[i].Parts {
			part := &contents[i].Parts[j]
			if part.Text == "" || part.Thought || part.FunctionCall != nil || part.FunctionResponse != nil || part.InlineData != nil {
				continue
			}
			if !strings.HasPrefix(strings.TrimSpace(part.Text), "<USER_REQUEST>") {
				part.Text = "<USER_REQUEST>\n" + part.Text + "\n</USER_REQUEST>"
			}
			lastUser = i
			lastPart = j
		}
	}
	if lastUser >= 0 && lastPart >= 0 {
		part := &contents[lastUser].Parts[lastPart]
		part.Text += "\n<ADDITIONAL_METADATA>\nThe current local time is: " + now + ".\n</ADDITIONAL_METADATA>"
	}
	return contents
}

type TransformOptions struct {
	EnableIdentityPatch bool
	// IdentityPatch 可选：自定义注入到 systemInstruction 开头的身份防护提示词；
	// 为空时使用默认模板（包含 [IDENTITY_PATCH] 及 SYSTEM_PROMPT_BEGIN 标记）。
	IdentityPatch string
	EnableMCPXML  bool
	// Timezone 可选：写入 <ADDITIONAL_METADATA> 本地时间使用的时区；为空时使用进程本地时区。
	Timezone *time.Location
}

func DefaultTransformOptions() TransformOptions {
	return TransformOptions{
		EnableIdentityPatch: true,
		EnableMCPXML:        true,
	}
}

// webSearchFallbackModel web_search 请求使用的降级模型
const webSearchFallbackModel = "gemini-2.5-flash"

// MaxTokensBudgetPadding max_tokens 自动调整时在 budget_tokens 基础上增加的额度
// Claude API 要求 max_tokens > thinking.budget_tokens，否则返回 400 错误
const MaxTokensBudgetPadding = 1000

// Gemini 2.5 Flash thinking budget 上限
const Gemini25FlashThinkingBudgetLimit = 24576

// 对于 Antigravity 的 Claude（budget-only）模型，该语义最终等价为 thinkingBudget=24576。
// 这里复用相同数值以保持行为一致。
const ClaudeAdaptiveHighThinkingBudgetTokens = Gemini25FlashThinkingBudgetLimit

// ensureMaxTokensGreaterThanBudget 确保 max_tokens > budget_tokens
// Claude API 要求启用 thinking 时，max_tokens 必须大于 thinking.budget_tokens
// 返回调整后的 maxTokens 和是否进行了调整
func ensureMaxTokensGreaterThanBudget(maxTokens, budgetTokens int) (int, bool) {
	if budgetTokens > 0 && maxTokens <= budgetTokens {
		return budgetTokens + MaxTokensBudgetPadding, true
	}
	return maxTokens, false
}

// TransformClaudeToGemini 将 Claude 请求转换为 v1internal Gemini 格式
func TransformClaudeToGemini(claudeReq *ClaudeRequest, projectID, mappedModel string) ([]byte, error) {
	return TransformClaudeToGeminiWithOptions(claudeReq, projectID, mappedModel, DefaultTransformOptions())
}

// TransformClaudeToGeminiWithOptions 将 Claude 请求转换为 v1internal Gemini 格式（可配置身份补丁等行为）
func TransformClaudeToGeminiWithOptions(claudeReq *ClaudeRequest, projectID, mappedModel string, opts TransformOptions) ([]byte, error) {
	// 用于存储 tool_use id -> name 映射
	toolIDToName := make(map[string]string)

	// 检测是否有 web_search 工具
	hasWebSearchTool := hasWebSearchTool(claudeReq.Tools)
	requestType := "agent"
	targetModel := mappedModel
	if hasWebSearchTool {
		requestType = "web_search"
		if targetModel != webSearchFallbackModel {
			targetModel = webSearchFallbackModel
		}
	}

	// 检测是否启用 thinking
	isThinkingEnabled := claudeReq.Thinking != nil && (claudeReq.Thinking.Type == "enabled" || claudeReq.Thinking.Type == "adaptive")

	// 只有 Gemini 模型支持 dummy thought workaround
	// Claude 模型通过 Vertex/Google API 需要有效的 thought signatures
	allowDummyThought := strings.HasPrefix(targetModel, "gemini-")

	// 1. 构建 contents
	contents, strippedThinking, err := buildContents(claudeReq.Messages, toolIDToName, isThinkingEnabled, allowDummyThought)
	if err != nil {
		return nil, fmt.Errorf("build contents: %w", err)
	}

	// 优先用 metadata.user_id 作为会话种子，其次用首条用户消息，同一会话得到相同 sessionId
	sessionSeed := strings.TrimSpace(firstUserMessageText(contents))
	if claudeReq.Metadata != nil && strings.TrimSpace(claudeReq.Metadata.UserID) != "" {
		sessionSeed = strings.TrimSpace(claudeReq.Metadata.UserID)
	}
	conversationID := ConversationIDForSeed(sessionSeed)

	// 2. 构建 systemInstruction（使用 targetModel 而非原始请求模型，确保身份注入基于最终模型）
	systemInstruction := buildSystemInstruction(claudeReq.System, targetModel, opts, claudeReq.Tools, conversationID)

	// 3. 构建 generationConfig
	reqForConfig := claudeReq
	if strippedThinking {
		// If we had to downgrade thinking blocks to plain text due to missing/invalid signatures,
		// disable upstream thinking mode to avoid signature/structure validation errors.
		reqCopy := *claudeReq
		reqCopy.Thinking = nil
		reqForConfig = &reqCopy
	}
	if targetModel != "" && targetModel != reqForConfig.Model {
		reqCopy := *reqForConfig
		reqCopy.Model = targetModel
		reqForConfig = &reqCopy
	}
	generationConfig := buildGenerationConfig(reqForConfig)

	// 4. 构建 tools
	tools := buildTools(claudeReq.Tools)

	// 官方客户端把用户输入包在 <USER_REQUEST> 标签中，并在最后一条用户消息后附加当前时间元数据。
	contents = wrapUserContents(contents, opts.Timezone)

	contentsCount, userTurnCount := TurnCounts(contents)
	requestMeta := NewAgentRequestMetaForTurn(conversationID, contentsCount, userTurnCount)

	// 5. 构建内部请求（官方客户端不发送 toolConfig）
	innerRequest := GeminiRequest{
		Contents:  contents,
		Labels:    requestMeta.LabelsForModel(targetModel),
		SessionID: generateStableSessionID(sessionSeed),
	}

	if systemInstruction != nil {
		innerRequest.SystemInstruction = systemInstruction
	}
	if generationConfig != nil {
		innerRequest.GenerationConfig = generationConfig
	}
	if len(tools) > 0 {
		innerRequest.Tools = tools
	}

	// 6. 包装为 v1internal 请求
	v1Req := V1InternalRequest{
		Project:     projectID,
		RequestID:   requestMeta.RequestID,
		Request:     innerRequest,
		Model:       targetModel,
		UserAgent:   "antigravity", // 固定值，与官方客户端一致
		RequestType: requestType,
	}

	return MarshalJSONNoEscape(v1Req)
}

func defaultIdentityPatch(conversationID string) string {
	return renderOfficialSystemInstruction(conversationID)
}

// GetDefaultIdentityPatch 返回默认的 Antigravity 身份提示词（官方客户端 systemInstruction 内容）
func GetDefaultIdentityPatch() string {
	return renderOfficialSystemInstruction(uuid.New().String())
}

// modelInfo 模型信息
type modelInfo struct {
	DisplayName string // 人类可读名称，如 "Claude Opus 4.5"
	CanonicalID string // 规范模型 ID，如 "claude-opus-4-5-20250929"
}

// modelInfoMap 模型前缀 → 模型信息映射
// 只有在此映射表中的模型才会注入身份提示词
// 注意：模型映射逻辑在网关层完成；这里仅用于按模型前缀判断是否注入身份提示词。
var modelInfoMap = map[string]modelInfo{
	"claude-opus-4-5":   {DisplayName: "Claude Opus 4.5", CanonicalID: "claude-opus-4-5-20250929"},
	"claude-opus-4-6":   {DisplayName: "Claude Opus 4.6", CanonicalID: "claude-opus-4-6"},
	"claude-sonnet-4-6": {DisplayName: "Claude Sonnet 4.6", CanonicalID: "claude-sonnet-4-6"},
	"claude-sonnet-4-5": {DisplayName: "Claude Sonnet 4.5", CanonicalID: "claude-sonnet-4-5-20250929"},
	"claude-haiku-4-5":  {DisplayName: "Claude Haiku 4.5", CanonicalID: "claude-haiku-4-5-20251001"},
}

// getModelInfo 根据模型 ID 获取模型信息（前缀匹配）
func getModelInfo(modelID string) (info modelInfo, matched bool) {
	var bestMatch string

	for prefix, mi := range modelInfoMap {
		if strings.HasPrefix(modelID, prefix) && len(prefix) > len(bestMatch) {
			bestMatch = prefix
			info = mi
		}
	}

	return info, bestMatch != ""
}

// GetModelDisplayName 根据模型 ID 获取人类可读的显示名称
func GetModelDisplayName(modelID string) string {
	if info, ok := getModelInfo(modelID); ok {
		return info.DisplayName
	}
	return modelID
}

// mcpXMLProtocol MCP XML 工具调用协议（与 Antigravity-Manager 保持一致）
const mcpXMLProtocol = `
==== MCP XML 工具调用协议 (Workaround) ====
当你需要调用名称以 ` + "`mcp__`" + ` 开头的 MCP 工具时：
1) 优先尝试 XML 格式调用：输出 ` + "`<mcp__tool_name>{\"arg\":\"value\"}</mcp__tool_name>`" + `。
2) 必须直接输出 XML 块，无需 markdown 包装，内容为 JSON 格式的入参。
3) 这种方式具有更高的连通性和容错性，适用于大型结果返回场景。
===========================================`

// hasMCPTools 检测是否有 mcp__ 前缀的工具
func hasMCPTools(tools []ClaudeTool) bool {
	for _, tool := range tools {
		if strings.HasPrefix(tool.Name, "mcp__") {
			return true
		}
	}
	return false
}

// filterOpenCodePrompt 过滤 OpenCode 默认提示词，只保留用户自定义指令
func filterOpenCodePrompt(text string) string {
	if !strings.Contains(text, "You are an interactive CLI tool") {
		return text
	}
	// 提取 "Instructions from:" 及之后的部分
	if idx := strings.Index(text, "Instructions from:"); idx >= 0 {
		return text[idx:]
	}
	// 如果没有自定义指令，返回空
	return ""
}

// buildSystemInstruction 构建 systemInstruction（与 Antigravity-Manager 保持一致）
func buildSystemInstruction(system json.RawMessage, modelName string, opts TransformOptions, tools []ClaudeTool, conversationID string) *GeminiContent {
	var parts []GeminiPart

	// 先解析用户的 system prompt，检测是否已包含 Antigravity identity
	userHasAntigravityIdentity := false
	var userSystemParts []GeminiPart

	if len(system) > 0 {
		// 尝试解析为字符串
		var sysStr string
		if err := json.Unmarshal(system, &sysStr); err == nil {
			if strings.TrimSpace(sysStr) != "" {
				if strings.Contains(sysStr, "You are Antigravity") {
					userHasAntigravityIdentity = true
				}
				// 过滤 OpenCode 默认提示词
				filtered := filterOpenCodePrompt(sysStr)
				if filtered != "" {
					userSystemParts = append(userSystemParts, GeminiPart{Text: filtered})
				}
			}
		} else {
			// 尝试解析为数组
			var sysBlocks []SystemBlock
			if err := json.Unmarshal(system, &sysBlocks); err == nil {
				for _, block := range sysBlocks {
					if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
						if strings.Contains(block.Text, "You are Antigravity") {
							userHasAntigravityIdentity = true
						}
						// 过滤 OpenCode 默认提示词
						filtered := filterOpenCodePrompt(block.Text)
						if filtered != "" {
							userSystemParts = append(userSystemParts, GeminiPart{Text: filtered})
						}
					}
				}
			}
		}
	}

	// 仅在用户未提供 Antigravity identity 时注入
	if opts.EnableIdentityPatch && !userHasAntigravityIdentity {
		identityPatch := strings.TrimSpace(opts.IdentityPatch)
		if identityPatch == "" {
			identityPatch = defaultIdentityPatch(conversationID)
		}
		parts = append(parts, GeminiPart{Text: identityPatch})
	}

	// 添加用户的 system prompt
	parts = append(parts, userSystemParts...)

	// 检测是否有 MCP 工具，如有且启用了 MCP XML 注入则注入 XML 调用协议
	if opts.EnableMCPXML && hasMCPTools(tools) {
		parts = append(parts, GeminiPart{Text: mcpXMLProtocol})
	}

	if len(parts) == 0 {
		return nil
	}

	// 官方客户端 systemInstruction 只有一个 text part；把分段内容合并为单个 part。
	if len(parts) > 1 {
		texts := make([]string, 0, len(parts))
		for _, part := range parts {
			if part.Text != "" {
				texts = append(texts, part.Text)
			}
		}
		parts = []GeminiPart{{Text: strings.Join(texts, "\n")}}
	}

	return &GeminiContent{
		Role:  "user",
		Parts: parts,
	}
}

// buildContents 构建 contents
func buildContents(messages []ClaudeMessage, toolIDToName map[string]string, isThinkingEnabled, allowDummyThought bool) ([]GeminiContent, bool, error) {
	var contents []GeminiContent
	strippedThinking := false

	for i, msg := range messages {
		role := msg.Role
		if role == "assistant" {
			role = "model"
		}

		parts, strippedThisMsg, err := buildParts(msg.Content, toolIDToName, allowDummyThought)
		if err != nil {
			return nil, false, fmt.Errorf("build parts for message %d: %w", i, err)
		}
		if strippedThisMsg {
			strippedThinking = true
		}

		// 只有 Gemini 模型支持 dummy thinking block workaround
		// 只对最后一条 assistant 消息添加（Pre-fill 场景）
		// 历史 assistant 消息不能添加没有 signature 的 dummy thinking block
		if allowDummyThought && role == "model" && isThinkingEnabled && i == len(messages)-1 {
			hasThoughtPart := false
			for _, p := range parts {
				if p.Thought {
					hasThoughtPart = true
					break
				}
			}
			if !hasThoughtPart && len(parts) > 0 {
				// 在开头添加 dummy thinking block
				parts = append([]GeminiPart{{
					Text:             "Thinking...",
					Thought:          true,
					ThoughtSignature: DummyThoughtSignature,
				}}, parts...)
			}
		}

		if len(parts) == 0 {
			continue
		}

		contents = append(contents, GeminiContent{
			Role:  role,
			Parts: parts,
		})
	}

	return contents, strippedThinking, nil
}

// DummyThoughtSignature 用于跳过 Gemini 3 thought_signature 验证
// 参考: https://ai.google.dev/gemini-api/docs/thought-signatures
// 导出供跨包使用（如 gemini_native_signature_cleaner 跨账号修复）
const DummyThoughtSignature = "skip_thought_signature_validator"

// buildParts 构建消息的 parts
// allowDummyThought: 只有 Gemini 模型支持 dummy thought signature
func buildParts(content json.RawMessage, toolIDToName map[string]string, allowDummyThought bool) ([]GeminiPart, bool, error) {
	var parts []GeminiPart
	strippedThinking := false

	// 尝试解析为字符串
	var textContent string
	if err := json.Unmarshal(content, &textContent); err == nil {
		if textContent != "(no content)" && strings.TrimSpace(textContent) != "" {
			parts = append(parts, GeminiPart{Text: strings.TrimSpace(textContent)})
		}
		return parts, false, nil
	}

	// 解析为内容块数组
	var blocks []ContentBlock
	if err := json.Unmarshal(content, &blocks); err != nil {
		return nil, false, fmt.Errorf("parse content blocks: %w", err)
	}

	for _, block := range blocks {
		switch block.Type {
		case "text":
			if block.Text != "(no content)" && strings.TrimSpace(block.Text) != "" {
				parts = append(parts, GeminiPart{Text: block.Text})
			}

		case "thinking":
			part := GeminiPart{
				Text:    block.Thinking,
				Thought: true,
			}
			// signature 处理：
			// - Claude 模型（allowDummyThought=false）：必须是上游返回的真实 signature（dummy 视为缺失）
			// - Gemini 模型（allowDummyThought=true）：优先透传真实 signature，缺失时使用 dummy signature
			if block.Signature != "" && (allowDummyThought || block.Signature != DummyThoughtSignature) {
				part.ThoughtSignature = block.Signature
			} else if !allowDummyThought {
				// Claude 模型需要有效 signature；在缺失时降级为普通文本，并在上层禁用 thinking mode。
				if strings.TrimSpace(block.Thinking) != "" {
					parts = append(parts, GeminiPart{Text: block.Thinking})
				}
				strippedThinking = true
				continue
			} else {
				// Gemini 模型使用 dummy signature
				part.ThoughtSignature = DummyThoughtSignature
			}
			parts = append(parts, part)

		case "image":
			if block.Source != nil && block.Source.Type == "base64" {
				parts = append(parts, GeminiPart{
					InlineData: &GeminiInlineData{
						MimeType: block.Source.MediaType,
						Data:     block.Source.Data,
					},
				})
			}

		case "tool_use":
			// 存储 id -> name 映射
			if block.ID != "" && block.Name != "" {
				toolIDToName[block.ID] = block.Name
			}

			part := GeminiPart{
				FunctionCall: &GeminiFunctionCall{
					Name: block.Name,
					Args: block.Input,
					ID:   block.ID,
				},
			}
			// tool_use 的 signature 处理：
			// - Claude 模型（allowDummyThought=false）：必须是上游返回的真实 signature（dummy 视为缺失）
			// - Gemini 模型（allowDummyThought=true）：优先透传真实 signature，缺失时使用 dummy signature
			if block.Signature != "" && (allowDummyThought || block.Signature != DummyThoughtSignature) {
				part.ThoughtSignature = block.Signature
			} else if allowDummyThought {
				part.ThoughtSignature = DummyThoughtSignature
			}
			parts = append(parts, part)

		case "tool_result":
			// 获取函数名
			funcName := block.Name
			if funcName == "" {
				if name, ok := toolIDToName[block.ToolUseID]; ok {
					funcName = name
				} else {
					funcName = block.ToolUseID
				}
			}

			// 解析 content
			resultContent := parseToolResultContent(block.Content, block.IsError)

			parts = append(parts, GeminiPart{
				FunctionResponse: &GeminiFunctionResponse{
					Name: funcName,
					Response: map[string]any{
						"result": resultContent,
					},
					ID: block.ToolUseID,
				},
			})
		}
	}

	return parts, strippedThinking, nil
}

// parseToolResultContent 解析 tool_result 的 content
func parseToolResultContent(content json.RawMessage, isError bool) string {
	if len(content) == 0 {
		if isError {
			return "Tool execution failed with no output."
		}
		return "Command executed successfully."
	}

	// 尝试解析为字符串
	var str string
	if err := json.Unmarshal(content, &str); err == nil {
		if strings.TrimSpace(str) == "" {
			if isError {
				return "Tool execution failed with no output."
			}
			return "Command executed successfully."
		}
		return str
	}

	// 尝试解析为数组
	var arr []map[string]any
	if err := json.Unmarshal(content, &arr); err == nil {
		var texts []string
		for _, item := range arr {
			if text, ok := item["text"].(string); ok {
				texts = append(texts, text)
			}
		}
		result := strings.Join(texts, "\n")
		if strings.TrimSpace(result) == "" {
			if isError {
				return "Tool execution failed with no output."
			}
			return "Command executed successfully."
		}
		return result
	}

	// 返回原始 JSON
	return string(content)
}

// usesThinkingLevel 判断模型是否使用官方客户端的 thinkingLevel 字段。
func usesThinkingLevel(model string) bool {
	lower := strings.ToLower(model)
	return strings.HasPrefix(lower, "gemini-3.5") ||
		strings.HasPrefix(lower, "gemini-3.8") ||
		strings.HasPrefix(lower, "gemini-4") ||
		strings.HasPrefix(lower, "gemini-helium")
}

// thinkingLevelForBudget 将 Claude thinking 预算映射为官方 thinkingLevel。
func thinkingLevelForBudget(thinkingType string, budget int) string {
	if thinkingType == "adaptive" {
		return "HIGH"
	}
	switch {
	case budget <= 0:
		return "HIGH"
	case budget >= ClaudeAdaptiveHighThinkingBudgetTokens:
		return "HIGH"
	case budget >= 8192:
		return "MEDIUM"
	default:
		return "LOW"
	}
}

// thinkingLevelForModelName 从模型名推断官方 thinkingLevel（如 gemini-4-hydrogen-tiered-high）。
func thinkingLevelForModelName(model string) string {
	lower := strings.ToLower(model)
	switch {
	case strings.Contains(lower, "-low"):
		return "LOW"
	case strings.Contains(lower, "-medium"):
		return "MEDIUM"
	default:
		return "HIGH"
	}
}

// buildGenerationConfig 构建 generationConfig
const (
	defaultMaxOutputTokens    = 64000
	maxOutputTokensUpperBound = 65000
	maxOutputTokensClaude     = 64000
	maxOutputTokensGemini4    = 262144
)

func maxOutputTokensLimit(model string) int {
	lower := strings.ToLower(model)
	if strings.HasPrefix(lower, "claude-") {
		return maxOutputTokensClaude
	}
	if strings.HasPrefix(lower, "gemini-4") || strings.HasPrefix(lower, "gemini-helium") || strings.HasPrefix(lower, "gemini-3.8") {
		return maxOutputTokensGemini4
	}
	return maxOutputTokensUpperBound
}

func defaultMaxOutputTokensFor(model string) int {
	if maxOutputTokensLimit(model) > defaultMaxOutputTokens {
		return maxOutputTokensLimit(model)
	}
	return defaultMaxOutputTokens
}

// isAntigravityOpusHighTierModel 判断是否为高阶 Opus 模型（4.6+），
// 用于 adaptive thinking 时覆写为高预算。
func isAntigravityOpusHighTierModel(model string) bool {
	lower := strings.ToLower(model)
	return strings.HasPrefix(lower, "claude-opus-4-6") ||
		strings.HasPrefix(lower, "claude-opus-4-7")
}

func buildGenerationConfig(req *ClaudeRequest) *GeminiGenerationConfig {
	maxLimit := maxOutputTokensLimit(req.Model)
	config := &GeminiGenerationConfig{
		MaxOutputTokens: defaultMaxOutputTokensFor(req.Model), // 默认最大输出
	}

	// 如果请求中指定了 MaxTokens，使用请求值
	if req.MaxTokens > 0 {
		config.MaxOutputTokens = req.MaxTokens
	}

	// Thinking 配置
	if req.Thinking != nil && (req.Thinking.Type == "enabled" || req.Thinking.Type == "adaptive") {
		config.ThinkingConfig = &GeminiThinkingConfig{
			IncludeThoughts: true,
		}

		// - thinking.type=enabled：budget_tokens>0 用显式预算
		// - thinking.type=adaptive：在 Antigravity 的高阶 Opus（4.6+）上覆写为 （24576）
		budget := -1
		if req.Thinking.BudgetTokens > 0 {
			budget = req.Thinking.BudgetTokens
		}
		if req.Thinking.Type == "adaptive" && isAntigravityOpusHighTierModel(req.Model) {
			budget = ClaudeAdaptiveHighThinkingBudgetTokens
		}

		// 正预算需要做上限与 max_tokens 约束；动态预算（-1）直接透传给上游。
		if budget > 0 {
			// gemini-2.5-flash 上限
			if strings.Contains(req.Model, "gemini-2.5-flash") && budget > Gemini25FlashThinkingBudgetLimit {
				budget = Gemini25FlashThinkingBudgetLimit
			}

			// 自动修正：max_tokens 必须大于 budget_tokens（Claude 上游要求）
			if adjusted, ok := ensureMaxTokensGreaterThanBudget(config.MaxOutputTokens, budget); ok {
				log.Printf("[Antigravity] Auto-adjusted max_tokens from %d to %d (must be > budget_tokens=%d)",
					config.MaxOutputTokens, adjusted, budget)
				config.MaxOutputTokens = adjusted
			}
		}
		if usesThinkingLevel(req.Model) {
			config.ThinkingConfig.ThinkingLevel = thinkingLevelForBudget(req.Thinking.Type, budget)
		} else {
			config.ThinkingConfig.ThinkingBudget = budget
		}
	}

	// 官方客户端对带 thinkingLevel 的模型始终发送 thinkingConfig；
	// 客户端未指定 thinking 时按模型档位补全，与官方请求保持一致。
	if req.Thinking == nil && config.ThinkingConfig == nil && usesThinkingLevel(req.Model) {
		config.ThinkingConfig = &GeminiThinkingConfig{
			IncludeThoughts: true,
			ThinkingLevel:   thinkingLevelForModelName(req.Model),
		}
	}

	if config.MaxOutputTokens > maxLimit {
		config.MaxOutputTokens = maxLimit
	}

	// 其他参数
	if req.Temperature != nil {
		config.Temperature = req.Temperature
	}
	if req.TopP != nil {
		config.TopP = req.TopP
	}
	if req.TopK != nil {
		config.TopK = req.TopK
	}

	return config
}

func hasWebSearchTool(tools []ClaudeTool) bool {
	for _, tool := range tools {
		if isWebSearchTool(tool) {
			return true
		}
	}
	return false
}

func isWebSearchTool(tool ClaudeTool) bool {
	if strings.HasPrefix(tool.Type, "web_search") || tool.Type == "google_search" {
		return true
	}

	name := strings.TrimSpace(tool.Name)
	switch name {
	case "web_search", "google_search", "web_search_20250305":
		return true
	default:
		return false
	}
}

// buildTools 构建 tools：官方内置工具声明在前，客户端工具在后（同名以官方声明为准）。
func buildTools(tools []ClaudeTool) []GeminiToolDeclaration {
	hasWebSearch := hasWebSearchTool(tools)

	// 官方客户端始终携带内置工具声明，先按官方顺序放入。
	builtinDecls := OfficialBuiltinTools()
	builtinNames := make(map[string]bool, len(builtinDecls))
	funcDecls := make([]GeminiFunctionDecl, 0, len(builtinDecls)+len(tools))
	for _, decl := range builtinDecls {
		funcDecls = append(funcDecls, decl)
		builtinNames[decl.Name] = true
	}

	for _, tool := range tools {
		if isWebSearchTool(tool) {
			continue
		}
		// 跳过无效工具名称
		if strings.TrimSpace(tool.Name) == "" {
			log.Printf("Warning: skipping tool with empty name")
			continue
		}
		// 与官方内置工具同名时保留官方声明
		if builtinNames[strings.TrimSpace(tool.Name)] {
			continue
		}

		var description string
		var inputSchema map[string]any

		// 检查是否为 custom 类型工具 (MCP)
		if tool.Type == "custom" {
			if tool.Custom == nil || tool.Custom.InputSchema == nil {
				log.Printf("[Warning] Skipping invalid custom tool '%s': missing custom spec or input_schema", tool.Name)
				continue
			}
			description = tool.Custom.Description
			inputSchema = tool.Custom.InputSchema

		} else {
			// 标准格式: 从顶层字段获取
			description = tool.Description
			inputSchema = tool.InputSchema
		}

		// 清理 JSON Schema
		// 1. 深度清理 [undefined] 值
		DeepCleanUndefined(inputSchema)
		// 2. 转换为符合 Gemini v1internal 的 schema
		params := CleanJSONSchema(inputSchema)
		// 为 nil schema 提供默认值
		if params == nil {
			params = map[string]any{
				"type":       "object", // lowercase type
				"properties": map[string]any{},
			}
		}

		funcDecls = append(funcDecls, GeminiFunctionDecl{
			Name:        tool.Name,
			Description: description,
			Parameters:  params,
		})
	}

	var declarations []GeminiToolDeclaration
	if len(funcDecls) > 0 {
		declarations = append(declarations, GeminiToolDeclaration{
			FunctionDeclarations: funcDecls,
		})
	}
	if hasWebSearch {
		declarations = append(declarations, GeminiToolDeclaration{
			GoogleSearch: &GeminiGoogleSearch{
				EnhancedContent: &GeminiEnhancedContent{
					ImageSearch: &GeminiImageSearch{
						MaxResultCount: 5,
					},
				},
			},
		})
	}
	if len(declarations) == 0 {
		return nil
	}

	return declarations
}
