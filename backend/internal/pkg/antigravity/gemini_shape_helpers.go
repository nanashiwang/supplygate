package antigravity

import (
	"encoding/json"
	"strings"
)

// UsesThinkingLevel 返回模型是否使用官方 thinkingLevel 档位（而非 thinkingBudget）。
func UsesThinkingLevel(model string) bool {
	return usesThinkingLevel(model)
}

// ThinkingLevelForModelName 由模型名推断官方 thinkingLevel（HIGH/MEDIUM/LOW）。
func ThinkingLevelForModelName(model string) string {
	return thinkingLevelForModelName(model)
}

// SessionIDForSeed 由会话种子生成官方客户端格式的 sessionId（有符号 int64 十进制字符串）。
// 同一会话内所有请求保持一致；seed 为空时返回随机值。
func SessionIDForSeed(seed string) string {
	return generateStableSessionID(seed)
}

// FirstUserTextFromRawContents 从原始 contents JSON 中提取首条用户文本，
// 并去掉官方 <USER_REQUEST> 包裹与 <ADDITIONAL_METADATA> 元数据，便于得到稳定的会话种子。
func FirstUserTextFromRawContents(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var contents []GeminiContent
	if err := json.Unmarshal(raw, &contents); err != nil {
		return ""
	}
	text := strings.TrimSpace(firstUserMessageText(contents))
	if text == "" {
		return ""
	}
	if strings.HasPrefix(text, "<USER_REQUEST>") {
		text = strings.TrimPrefix(text, "<USER_REQUEST>")
		if idx := strings.Index(text, "</USER_REQUEST>"); idx >= 0 {
			text = text[:idx]
		}
		text = strings.TrimSpace(text)
	}
	if idx := strings.Index(text, "<ADDITIONAL_METADATA>"); idx >= 0 {
		text = strings.TrimSpace(text[:idx])
	}
	return text
}
