package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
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
	return codexOfficialUserAgentForOriginator("codex_cli_rs", version)
}

// codexOfficialUserAgentForOriginator 按最终 originator 生成同家族的 UA，
// 避免出现 originator=codex_exec 但 UA=codex_cli_rs 的混合指纹。
func codexOfficialUserAgentForOriginator(originator, version string) string {
	app := "codex_cli_rs"
	switch strings.ToLower(strings.TrimSpace(originator)) {
	case "codex_exec":
		app = "codex_exec"
	}
	version = strings.TrimSpace(version)
	if version == "" {
		version = codexCLIVersion
	}
	return app + "/" + version + " (Mac OS 26.5.0; arm64) unknown (" + app + "; " + version + ")"
}

// normalizeCodexPromptCacheKeyForOfficial 把非 UUID 形式的 prompt_cache_key
// 归一化为确定性 UUID，避免 compat_cs_/compat_cc_ 等内容派生前缀暴露非官方客户端特征。
func normalizeCodexPromptCacheKeyForOfficial(apiKeyID int64, raw string) string {
	return normalizeCodexPromptCacheKeyForOfficialForAccount(apiKeyID, 0, raw)
}

// isolateOpenAISessionIDForAccount 在 API Key 隔离之外再混入上游账号 ID，
// 使同一客户端会话在换号重试落到另一个账号时得到不同的上游会话标识，
// 避免上游看到同一 session 同时出现在多个账号上。
func isolateOpenAISessionIDForAccount(apiKeyID, accountID int64, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if accountID <= 0 {
		return isolateOpenAISessionID(apiKeyID, raw)
	}
	return generateSessionUUID(fmt.Sprintf("k%d:a%d:%s", apiKeyID, accountID, raw))
}

// normalizeCodexPromptCacheKeyForOfficialForAccount 按账号作用域归一化
// prompt_cache_key；accountID<=0 时保持旧行为（UUID 原样返回）。
func normalizeCodexPromptCacheKeyForOfficialForAccount(apiKeyID, accountID int64, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if accountID <= 0 && isUUIDForm(trimmed) {
		return trimmed
	}
	return isolateOpenAISessionIDForAccount(apiKeyID, accountID, trimmed)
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
		setIfEmpty("session-id", sessionUUID)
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

// codexOfficialInstallationID 返回同一账号稳定的安装标识，
// 使同一订阅账号下所有 API Key/会话共享一个 installation_id，避免上游看到
// 单个 ChatGPT 账号对应大量不同安装标识的共享特征。
func codexOfficialInstallationID(accountID int64) string {
	return generateSessionUUID("codex-installation:a" + strconv.FormatInt(accountID, 10))
}

func codexOfficialTurnMetadataModelAndEffort(model, effort string) (string, string) {
	model = strings.TrimSpace(model)
	effort = strings.TrimSpace(effort)
	if model == "" {
		model = "gpt-5.1-codex"
	}
	if effort == "" {
		effort = "medium"
	}
	return model, effort
}

// isValidCodexTurnMetadata 校验已有的 x-codex-turn-metadata 是否为官方结构，
// 且与当前会话/安装标识/model/effort 一致；不一致时由网关重新生成覆盖。
func isValidCodexTurnMetadata(raw, sessionUUID, installationID, model, effort string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return false
	}
	model, effort = codexOfficialTurnMetadataModelAndEffort(model, effort)
	str := func(key string) string {
		v, _ := meta[key].(string)
		return strings.TrimSpace(v)
	}
	if str("installation_id") != installationID ||
		str("session_id") != sessionUUID ||
		str("thread_id") != sessionUUID ||
		str("window_id") != sessionUUID+":0" ||
		str("request_kind") != "turn" ||
		str("model") != model ||
		str("reasoning_effort") != effort {
		return false
	}
	// 官方实测（codex_exec 0.180.0 连续两轮）：每轮 root_turn_id 与 turn_id 相同。
	turnID := str("turn_id")
	if turnID == "" || str("root_turn_id") != turnID {
		return false
	}
	if ts, ok := meta["turn_started_at_unix_ms"].(float64); !ok || ts <= 0 {
		return false
	}
	return true
}

// codexOfficialHistoryInitializationRaw 按官方行为判断 history_initialization：
// 首轮为 new，携带历史上下文的续轮为 cold_resume。
func codexOfficialHistoryInitializationRaw(rawBody []byte) string {
	if len(rawBody) > 0 {
		for _, item := range gjson.GetBytes(rawBody, "input").Array() {
			if strings.EqualFold(strings.TrimSpace(item.Get("role").String()), "assistant") {
				return "cold_resume"
			}
		}
	}
	return "new"
}

func codexOfficialHistoryInitializationMap(reqBody map[string]any) string {
	if reqBody != nil {
		if items, ok := reqBody["input"].([]any); ok {
			for _, raw := range items {
				if item, ok := raw.(map[string]any); ok {
					if role, _ := item["role"].(string); strings.EqualFold(strings.TrimSpace(role), "assistant") {
						return "cold_resume"
					}
				}
			}
		}
	}
	return "new"
}

// codexOfficialTurnMetadata 按官方 Codex CLI 0.180.0 抓包结构生成每轮
// x-codex-turn-metadata 的 JSON 字符串（首轮 history_initialization=new）。
func codexOfficialTurnMetadata(sessionUUID, installationID, originator, model, effort string) string {
	return codexOfficialTurnMetadataWithHistory(sessionUUID, installationID, originator, model, effort, "new")
}

func codexOfficialTurnMetadataWithHistory(sessionUUID, installationID, originator, model, effort, historyInit string) string {
	return codexOfficialTurnMetadataWithHistoryAndTemplate(sessionUUID, installationID, originator, model, effort, historyInit, "")
}

// codexOfficialTurnMetadataWithHistoryAndTemplate 生成 turn-metadata，并在模板
// （客户端已有的 turn-metadata）中携带可变字段时保留这些字段，避免把真实客户端的
// sandbox/agent_name/turn_trigger 等一律覆盖成固定默认值。
func codexOfficialTurnMetadataWithHistoryAndTemplate(sessionUUID, installationID, originator, model, effort, historyInit, templateJSON string) string {
	if strings.TrimSpace(sessionUUID) == "" {
		return ""
	}
	if strings.TrimSpace(installationID) == "" {
		installationID = codexOfficialInstallationID(0)
	}
	model, effort = codexOfficialTurnMetadataModelAndEffort(model, effort)
	// 官方每轮生成新的 turn_id，且 root_turn_id 与该轮 turn_id 相同。
	turnID := generateSessionUUID("codex-turn:" + sessionUUID + ":" + strconv.FormatInt(time.Now().UnixNano(), 10))
	rootTurnID := turnID
	if strings.TrimSpace(historyInit) == "" {
		historyInit = "new"
	}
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
		HistoryInitialization: historyInit,
		RootTurnID:            rootTurnID,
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
	raw, err := json.Marshal(meta)
	if err != nil {
		return ""
	}
	_ = originator
	if strings.TrimSpace(templateJSON) == "" {
		return string(raw)
	}
	var existing map[string]any
	if err := json.Unmarshal([]byte(templateJSON), &existing); err != nil || existing == nil {
		return string(raw)
	}
	var merged map[string]any
	if err := json.Unmarshal(raw, &merged); err != nil || merged == nil {
		return string(raw)
	}
	if v, ok := existing["agent_name"].(string); ok && strings.TrimSpace(v) != "" {
		merged["agent_name"] = strings.TrimSpace(v)
	}
	if v, ok := existing["sandbox"].(string); ok {
		switch strings.TrimSpace(v) {
		case "seatbelt", "landlock", "none":
			merged["sandbox"] = strings.TrimSpace(v)
		}
	}
	if v, ok := existing["sandbox_mode"].(string); ok {
		switch strings.TrimSpace(v) {
		case "read-only", "workspace-write", "danger-full-access":
			merged["sandbox_mode"] = strings.TrimSpace(v)
		}
	}
	if v, ok := existing["thread_source"].(string); ok && strings.TrimSpace(v) != "" {
		merged["thread_source"] = strings.TrimSpace(v)
	}
	if v, ok := existing["turn_trigger"].(string); ok {
		switch strings.TrimSpace(v) {
		case "user", "exec":
			merged["turn_trigger"] = strings.TrimSpace(v)
		}
	}
	for _, key := range []string{"auto_review_enabled", "node_repl_auto_review_required", "node_repl_disabled", "analytics_enabled"} {
		if v, ok := existing[key].(bool); ok {
			merged[key] = v
		}
	}
	out, err := json.Marshal(merged)
	if err != nil {
		return string(raw)
	}
	return string(out)
}

// ensureCodexOAuthTurnMetadataHeader 在 OAuth 出站请求缺少 x-codex-turn-metadata 时
// 按官方结构补齐，已有客户端值不覆盖。
func ensureCodexOAuthTurnMetadataHeader(header map[string][]string, sessionUUID, installationID, originator, model, effort string, rawBody []byte) {
	if len(header) == 0 || strings.TrimSpace(sessionUUID) == "" {
		return
	}
	if strings.TrimSpace(installationID) == "" {
		installationID = codexOfficialInstallationID(0)
	}
	// 官方请求头与 body.client_metadata 中的 turn-metadata 内容完全一致；
	// body 已生成且通过校验时直接复用，否则重新生成并覆盖客户端自带值。
	value := ""
	if len(rawBody) > 0 {
		value = strings.TrimSpace(gjson.GetBytes(rawBody, "client_metadata.x-codex-turn-metadata").String())
	}
	if !isValidCodexTurnMetadata(value, sessionUUID, installationID, model, effort) {
		value = codexOfficialTurnMetadataWithHistoryAndTemplate(sessionUUID, installationID, originator, model, effort, codexOfficialHistoryInitializationRaw(rawBody), value)
	}
	if value == "" {
		return
	}
	header[http.CanonicalHeaderKey("x-codex-turn-metadata")] = []string{value}
}

// logCodexOfficialFingerprintDebug 记录出站官方指纹注入结果（仅调试级别，不记录敏感值）。
func logCodexOfficialFingerprintDebug(transport string, accountID int64, header http.Header, rawBody []byte) {
	if header == nil {
		return
	}
	headerValue := func(key string) string {
		return strings.TrimSpace(header.Get(key))
	}
	turnMeta := headerValue("x-codex-turn-metadata")
	bodyTurnMeta := ""
	if len(rawBody) > 0 {
		bodyTurnMeta = strings.TrimSpace(gjson.GetBytes(rawBody, "client_metadata.x-codex-turn-metadata").String())
	}
	logger.L().Debug("openai.codex_official_fingerprint",
		zap.String("transport", transport),
		zap.Int64("account_id", accountID),
		zap.Bool("has_turn_metadata", turnMeta != ""),
		zap.Bool("turn_metadata_matches_body", turnMeta != "" && turnMeta == bodyTurnMeta),
		zap.Bool("has_session_id", headerValue("session-id") != ""),
		zap.Bool("has_thread_id", headerValue("thread-id") != ""),
		zap.Bool("has_window_id", headerValue("x-codex-window-id") != ""),
		zap.Bool("has_installation_id", len(rawBody) > 0 && strings.TrimSpace(gjson.GetBytes(rawBody, "client_metadata.x-codex-installation-id").String()) != ""),
	)
}

// codexOfficialFallbackSessionUUID 在客户端未提供 prompt_cache_key/session 标识时，
// 从会话信号或请求内容派生稳定的会话 UUID，用于补齐 session 与 turn-metadata。
func codexOfficialClientHeaderSessionUUID(c *gin.Context, apiKeyID int64) string {
	return codexOfficialClientHeaderSessionUUIDForAccount(c, apiKeyID, 0)
}

func codexOfficialClientHeaderSessionUUIDForAccount(c *gin.Context, apiKeyID, accountID int64) string {
	if c == nil || c.Request == nil {
		return ""
	}
	for _, key := range []string{"session_id", "session-id", "conversation_id"} {
		if v := strings.TrimSpace(c.Request.Header.Get(key)); v != "" {
			return isolateOpenAISessionIDForAccount(apiKeyID, accountID, v)
		}
	}
	return ""
}

func codexOfficialFallbackSessionUUID(c *gin.Context, apiKeyID int64, rawBody []byte) string {
	return codexOfficialFallbackSessionUUIDForAccount(c, apiKeyID, 0, rawBody)
}

func codexOfficialFallbackSessionUUIDForAccount(c *gin.Context, apiKeyID, accountID int64, rawBody []byte) string {
	if headerSession := codexOfficialClientHeaderSessionUUIDForAccount(c, apiKeyID, accountID); headerSession != "" {
		return headerSession
	}
	if len(rawBody) > 0 {
		if v := strings.TrimSpace(gjson.GetBytes(rawBody, "client_metadata.session_id").String()); v != "" {
			return isolateOpenAISessionIDForAccount(apiKeyID, accountID, v)
		}
		seed := strings.TrimSpace(deriveOpenAIContentSessionSeed(rawBody))
		if seed != "" {
			return normalizeCodexPromptCacheKeyForOfficialForAccount(apiKeyID, accountID, seed)
		}
	}
	return ""
}

// applyCodexOfficialClientMetadata 按官方 Codex CLI 抓包结构补齐
// client_metadata 对象（仅在缺失字段时补齐，不覆盖客户端显式值）。
func applyCodexOfficialClientMetadata(reqBody map[string]any, sessionUUID, originator string, accountID int64) bool {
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
	installationID := codexOfficialInstallationID(accountID)
	setIfMissing("x-codex-installation-id", installationID)
	// session_id 以网关隔离后的会话为准，保证与请求头及 turn-metadata 一致。
	if existing, _ := metadata["session_id"].(string); strings.TrimSpace(existing) != sessionUUID {
		metadata["session_id"] = sessionUUID
		modified = true
	}
	setIfMissing("x-codex-window-id", sessionUUID+":0")
	// 官方抓包中 client_metadata 含 thread_id / turn_id / root_turn_id，
	// 其中 root_turn_id 与当轮 turn_id 一致。
	if existing, _ := metadata["thread_id"].(string); strings.TrimSpace(existing) != sessionUUID {
		metadata["thread_id"] = sessionUUID
		modified = true
	}
	if strings.TrimSpace(originator) != "" {
		setIfMissing("originator", originator)
	}
	model, _ := reqBody["model"].(string)
	effort := ""
	if reasoning, ok := reqBody["reasoning"].(map[string]any); ok {
		effort, _ = reasoning["effort"].(string)
	}
	existingTurnMeta, _ := metadata["x-codex-turn-metadata"].(string)
	if !isValidCodexTurnMetadata(existingTurnMeta, sessionUUID, installationID, model, effort) {
		existingTurnMeta = codexOfficialTurnMetadataWithHistoryAndTemplate(sessionUUID, installationID, originator, model, effort, codexOfficialHistoryInitializationMap(reqBody), existingTurnMeta)
		metadata["x-codex-turn-metadata"] = existingTurnMeta
		modified = true
	}
	if turnID := strings.TrimSpace(gjson.Get(existingTurnMeta, "turn_id").String()); turnID != "" {
		if existing, _ := metadata["turn_id"].(string); strings.TrimSpace(existing) != turnID {
			metadata["turn_id"] = turnID
			modified = true
		}
		if existing, _ := metadata["root_turn_id"].(string); strings.TrimSpace(existing) != turnID {
			metadata["root_turn_id"] = turnID
			modified = true
		}
	}
	if !modified {
		return false
	}
	reqBody["client_metadata"] = metadata
	return true
}
