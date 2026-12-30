package service

import (
	"net/http"
	"regexp"
	"strings"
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

// applyCodexOfficialClientMetadata 按官方 Codex CLI 抓包结构补齐
// client_metadata 对象（仅在缺失字段时补齐，不覆盖客户端显式值）。
func applyCodexOfficialClientMetadata(reqBody map[string]any, sessionUUID, originator string) bool {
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
	setIfMissing("x-codex-installation-id", generateSessionUUID("codex-installation:"+sessionUUID))
	setIfMissing("session_id", sessionUUID)
	setIfMissing("x-codex-window-id", sessionUUID+":0")
	setIfMissing("thread_id", sessionUUID)
	setIfMissing("root_turn_id", generateSessionUUID("codex-root-turn:"+sessionUUID))
	setIfMissing("turn_id", metadata["root_turn_id"])
	if strings.TrimSpace(originator) != "" {
		setIfMissing("originator", originator)
	}
	if !modified {
		return false
	}
	reqBody["client_metadata"] = metadata
	return true
}
