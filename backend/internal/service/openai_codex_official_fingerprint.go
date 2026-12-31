package service

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// 以下常量与官方 Codex CLI 0.180.0 抓包保持一致，用于 OAuth 订阅账号
// 出站请求的客户端指纹对齐，降低上游风控/降智概率。
const (
	codexOfficialBetaFeatures         = "remote_compaction_v2"
	codexOfficialExcludeHeaders       = "tools,usage.attribution"
	codexOfficialExcludeStreamFields  = "delta.sequence_number,reasoning.added.encrypted_content"
	codexOfficialResponsesLiteHeader  = "x-openai-internal-codex-responses-lite"
	codexOfficialDefaultVerbosityLow  = "low"
	codexOfficialDefaultInstructionUA = " (Mac OS 26.5.0; arm64) unknown (codex_cli_rs; %s)"
)

// codexOfficialHeaderedFingerprintHeaders 是官方 Codex CLI 抓包中出现的
// 客户端指纹头，客户端已携带时原样转发，未携带时由网关补齐官方默认值。
var codexOfficialHeaderedFingerprintHeaders = []string{
	"x-codex-beta-features",
	"x-codex-exclude",
	"x-codex-exclude-stream-fields",
	"x-codex-window-id",
	codexOfficialResponsesLiteHeader,
	"thread-id",
	"x-client-request-id",
	"x-codex-turn-metadata",
}

var uuidFormRegexp = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isUUIDForm(s string) bool {
	return uuidFormRegexp.MatchString(strings.TrimSpace(s))
}

// codexOfficialUserAgent 返回与官方 Codex CLI 抓包同格式的 "伪装" UA：
// <app>/<version> (<os>; <arch>) unknown (<app>; <version>)。
func codexOfficialUserAgent(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		version = codexCLIVersion
	}
	app := "codex_cli_rs"
	return app + "/" + version + " (Mac OS 26.5.0; arm64) unknown (" + app + "; " + version + ")"
}

// normalizeCodexPromptCacheKeyForOfficial 把非 UUID 形式的 prompt_cache_key
// 归一化为确定性 UUID，避免 compat_cs_/compat_cc_ 等内容派生前缀暴露非官方客户端特征。
func normalizeCodexPromptCacheKeyForOfficial(apiKeyID int64, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if isUUIDForm(trimmed) {
		return trimmed
	}
	return isolateOpenAISessionID(apiKeyID, trimmed)
}

// ensureCodexOAuthOfficialHeaders 在 OAuth 出站 HTTP 请求上补齐官方 Codex CLI
// 指纹头，并保持 session-id/thread-id/x-client-request-id/x-codex-window-id 与
// 网关隔离后的会话 UUID 一致。
func ensureCodexOAuthOfficialHeaders(header map[string][]string, sessionUUID, _ string) {
	if len(header) == 0 {
		return
	}
	setIfEmpty := func(key, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		for k := range header {
			if strings.EqualFold(k, key) && strings.TrimSpace(headerValueFirst(header[k])) != "" {
				return
			}
		}
		canonical := http.CanonicalHeaderKey(key)
		header[canonical] = []string{value}
	}
	setIfEmpty("x-codex-beta-features", codexOfficialBetaFeatures)
	setIfEmpty("x-codex-exclude", codexOfficialExcludeHeaders)
	setIfEmpty("x-codex-exclude-stream-fields", codexOfficialExcludeStreamFields)
	setIfEmpty(codexOfficialResponsesLiteHeader, "true")
	if sessionUUID != "" {
		setIfEmpty("thread-id", sessionUUID)
		setIfEmpty("x-client-request-id", sessionUUID)
		setIfEmpty("x-codex-window-id", sessionUUID+":0")
	}
}

func headerValueFirst(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// codexOfficialInstallationID 返回同一 API Key（客户端安装）稳定的安装标识，
// 对齐官方安装级 installation id 跨会话不变的统计特征。
func codexOfficialInstallationID(apiKeyID int64) string {
	return generateSessionUUID("codex-installation:k" + strconv.FormatInt(apiKeyID, 10))
}

// codexOfficialTurnMetadata 按官方 Codex CLI 0.180.0 抓包结构生成每轮
// x-codex-turn-metadata 的 JSON 字符串。
func codexOfficialTurnMetadata(sessionUUID, installationID, originator, model, effort string) string {
	if strings.TrimSpace(sessionUUID) == "" {
		return ""
	}
	if strings.TrimSpace(installationID) == "" {
		installationID = codexOfficialInstallationID(0)
	}
	turnID := generateSessionUUID("codex-root-turn:" + sessionUUID)
	windowID := sessionUUID + ":0"
	contextWindowID := generateSessionUUID("codex-context-window:" + sessionUUID)
	meta := struct {
		InstallationID        string `json:"installation_id"`
		SessionID             string `json:"session_id"`
		ThreadID              string `json:"thread_id"`
		AgentName             string `json:"agent_name"`
		TurnID                string `json:"turn_id"`
		WindowID              string `json:"window_id"`
		WindowNumber          int    `json:"window_number"`
		ContextWindowID       string `json:"context_window_id"`
		RequestKind           string `json:"request_kind"`
		HistoryInitialization string `json:"history_initialization"`
		RootTurnID            string `json:"root_turn_id"`
		ThreadSource          string `json:"thread_source"`
		TurnTrigger           string `json:"turn_trigger"`
		Sandbox               string `json:"sandbox"`
		SandboxMode           string `json:"sandbox_mode"`
		AutoReviewEnabled     bool   `json:"auto_review_enabled"`
		NodeReplAutoReviewReq bool   `json:"node_repl_auto_review_required"`
		NodeReplDisabled      bool   `json:"node_repl_disabled"`
		TurnStartedAtUnixMs   int64  `json:"turn_started_at_unix_ms"`
		AnalyticsEnabled      bool   `json:"analytics_enabled"`
		Model                 string `json:"model"`
		ReasoningEffort       string `json:"reasoning_effort"`
	}{
		InstallationID:        installationID,
		SessionID:             sessionUUID,
		ThreadID:              sessionUUID,
		AgentName:             "/root",
		TurnID:                turnID,
		WindowID:              windowID,
		WindowNumber:          0,
		ContextWindowID:       contextWindowID,
		RequestKind:           "turn",
		HistoryInitialization: "new",
		RootTurnID:            turnID,
		ThreadSource:          "user",
		TurnTrigger:           "exec",
		Sandbox:               "seatbelt",
		SandboxMode:           "read-only",
		AutoReviewEnabled:     false,
		NodeReplAutoReviewReq: true,
		NodeReplDisabled:      false,
		TurnStartedAtUnixMs:   time.Now().UnixMilli(),
		AnalyticsEnabled:      true,
		Model:                 strings.TrimSpace(model),
		ReasoningEffort:       strings.TrimSpace(effort),
	}
	if strings.TrimSpace(meta.Model) == "" {
		meta.Model = "gpt-5.1-codex"
	}
	if strings.TrimSpace(meta.ReasoningEffort) == "" {
		meta.ReasoningEffort = "medium"
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return ""
	}
	_ = originator
	return string(raw)
}

// ensureCodexOAuthTurnMetadataHeader 在 OAuth 出站请求缺少 x-codex-turn-metadata 时
// 按官方结构补齐，已有客户端值不覆盖。
func ensureCodexOAuthTurnMetadataHeader(header map[string][]string, sessionUUID, installationID, originator, model, effort string, rawBody []byte) {
	if len(header) == 0 || strings.TrimSpace(sessionUUID) == "" {
		return
	}
	for k := range header {
		if strings.EqualFold(k, "x-codex-turn-metadata") && strings.TrimSpace(headerValueFirst(header[k])) != "" {
			return
		}
	}
	// 官方请求头与 body.client_metadata 中的 turn-metadata 内容完全一致；
	// body 已生成时直接复用，避免两处分别生成导致时间戳等字段出现差异。
	value := ""
	if len(rawBody) > 0 {
		value = strings.TrimSpace(gjson.GetBytes(rawBody, "client_metadata.x-codex-turn-metadata").String())
	}
	if value == "" {
		value = codexOfficialTurnMetadata(sessionUUID, installationID, originator, model, effort)
	}
	if value == "" {
		return
	}
	header[http.CanonicalHeaderKey("x-codex-turn-metadata")] = []string{value}
}

// codexOfficialFallbackSessionUUID 在客户端未提供 prompt_cache_key/session 标识时，
// 从会话信号或请求内容派生稳定的会话 UUID，用于补齐 session 与 turn-metadata。
func codexOfficialFallbackSessionUUID(c *gin.Context, apiKeyID int64, rawBody []byte) string {
	if c != nil && c.Request != nil {
		for _, key := range []string{"session_id", "session-id", "conversation_id"} {
			if v := strings.TrimSpace(c.Request.Header.Get(key)); v != "" {
				return isolateOpenAISessionID(apiKeyID, v)
			}
		}
	}
	if len(rawBody) > 0 {
		if v := strings.TrimSpace(gjson.GetBytes(rawBody, "client_metadata.session_id").String()); v != "" {
			return isolateOpenAISessionID(apiKeyID, v)
		}
		seed := strings.TrimSpace(deriveOpenAIContentSessionSeed(rawBody))
		if seed != "" {
			return normalizeCodexPromptCacheKeyForOfficial(apiKeyID, seed)
		}
	}
	return ""
}

// applyCodexOfficialClientMetadata 按官方 Codex CLI 抓包结构补齐
// client_metadata 对象（仅在缺失字段时补齐，不覆盖客户端显式值）。
func applyCodexOfficialClientMetadata(reqBody map[string]any, sessionUUID, originator string, apiKeyID int64) bool {
	if reqBody == nil || strings.TrimSpace(sessionUUID) == "" {
		return false
	}
	metadata, ok := reqBody["client_metadata"].(map[string]any)
	if !ok {
		if existing, isMap := reqBody["client_metadata"].(map[string]string); isMap {
			metadata = make(map[string]any, len(existing)+4)
			for k, v := range existing {
				metadata[k] = v
			}
		} else {
			metadata = map[string]any{}
		}
	}
	modified := false
	setIfMissing := func(key string, value any) {
		if _, exists := metadata[key]; exists {
			return
		}
		metadata[key] = value
		modified = true
	}
	installationID := codexOfficialInstallationID(apiKeyID)
	setIfMissing("x-codex-installation-id", installationID)
	// session_id 以网关隔离后的会话为准，保证与请求头及 turn-metadata 一致。
	if existing, _ := metadata["session_id"].(string); strings.TrimSpace(existing) != sessionUUID {
		metadata["session_id"] = sessionUUID
		modified = true
	}
	setIfMissing("x-codex-window-id", sessionUUID+":0")
	setIfMissing("root_turn_id", generateSessionUUID("codex-root-turn:"+sessionUUID))
	if strings.TrimSpace(originator) != "" {
		setIfMissing("originator", originator)
	}
	model, _ := reqBody["model"].(string)
	effort := ""
	if reasoning, ok := reqBody["reasoning"].(map[string]any); ok {
		effort, _ = reasoning["effort"].(string)
	}
	setIfMissing("x-codex-turn-metadata", codexOfficialTurnMetadata(sessionUUID, installationID, originator, model, effort))
	if !modified {
		return false
	}
	reqBody["client_metadata"] = metadata
	return true
}
