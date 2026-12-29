package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var (
	geminiSystemInstructionKeyOrder = []string{"role", "parts"}
	geminiContentKeyOrder           = []string{"role", "parts"}
	geminiPartKeyOrder              = []string{
		"text", "thought", "thoughtSignature", "functionCall", "functionResponse",
		"inlineData", "fileData", "executableCode", "codeExecutionResult", "videoMetadata",
	}
	geminiGenerationConfigKeyOrder = []string{
		"maxOutputTokens", "temperature", "topP", "topK", "thinkingConfig",
		"stopSequences", "imageConfig",
	}
)

// ensureGeminiRequestShape 对齐官方客户端：systemInstruction 始终为 role=user 的单个对象，
// 用户文本包在 <USER_REQUEST> 中并附加本地时间元数据。
func ensureGeminiRequestShape(body []byte) ([]byte, error) {
	return ensureGeminiRequestShapeWithLocation(body, nil)
}

// ensureGeminiRequestShapeWithLocation 同 ensureGeminiRequestShape，并指定
// <ADDITIONAL_METADATA> 本地时间使用的时区（为空时使用进程本地时区）。
func ensureGeminiRequestShapeWithLocation(body []byte, loc *time.Location) ([]byte, error) {
	updated, err := ensureGeminiSystemInstruction(body)
	if err != nil {
		return nil, err
	}
	return wrapGeminiUserContents(updated, loc)
}

// ensureGeminiSystemInstruction 确保 systemInstruction 带有 role=user，并在缺少身份提示词时注入。
func ensureGeminiSystemInstruction(body []byte) ([]byte, error) {
	if !gjson.ValidBytes(body) {
		return nil, fmt.Errorf("解析 Gemini 请求失败: invalid json")
	}

	sys := gjson.GetBytes(body, "systemInstruction")
	var existingParts []json.RawMessage
	hasIdentity := false
	if sys.Exists() && sys.IsObject() {
		parts := gjson.GetBytes(body, "systemInstruction.parts")
		if parts.IsArray() {
			for _, part := range parts.Array() {
				existingParts = append(existingParts, json.RawMessage(part.Raw))
				if part.IsObject() && strings.Contains(gjson.Get(part.Raw, "text").String(), "You are Antigravity") {
					hasIdentity = true
				}
			}
		}
	}

	parts := existingParts
	if !hasIdentity {
		identityPart, err := antigravity.MarshalJSONNoEscape(map[string]string{
			"text": antigravity.GetDefaultIdentityPatch(),
		})
		if err != nil {
			return nil, err
		}
		parts = append([]json.RawMessage{identityPart}, existingParts...)
	}

	partsRaw, err := marshalRawJSONArray(parts)
	if err != nil {
		return nil, err
	}
	systemInstruction := map[string]json.RawMessage{
		"role":  json.RawMessage(`"user"`),
		"parts": partsRaw,
	}
	if sys.Exists() && sys.IsObject() {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(sys.Raw), &fields); err != nil {
			return nil, err
		}
		if role, ok := fields["role"]; ok && strings.TrimSpace(gjson.ParseBytes(role).String()) != "" {
			systemInstruction["role"] = role
		}
		for key, value := range fields {
			if key != "role" && key != "parts" {
				systemInstruction[key] = value
			}
		}
	}

	ordered, err := marshalOrderedJSON(systemInstruction, geminiSystemInstructionKeyOrder)
	if err != nil {
		return nil, err
	}
	return sjson.SetRawBytes(body, "systemInstruction", ordered)
}

// wrapGeminiUserContents 对齐官方客户端：用户文本包在 <USER_REQUEST> 中，
// 最后一条用户文本附加本地时间元数据；同时把 contents 的键序修正为 role, parts。
func wrapGeminiUserContents(body []byte, loc *time.Location) ([]byte, error) {
	contents := gjson.GetBytes(body, "contents")
	if !contents.Exists() || !contents.IsArray() {
		return body, nil
	}

	type parsedContent struct {
		fields   map[string]json.RawMessage
		parts    []json.RawMessage
		hasParts bool
		role     string
	}

	array := contents.Array()
	parsed := make([]parsedContent, len(array))
	lastContent, lastPart := -1, -1
	nowTime := time.Now()
	if loc != nil {
		nowTime = nowTime.In(loc)
	}
	now := nowTime.Format(time.RFC3339)

	for i, content := range array {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(content.Raw), &fields); err != nil {
			return body, nil
		}
		var role string
		if raw, ok := fields["role"]; ok {
			_ = json.Unmarshal(raw, &role)
		}
		var parts []json.RawMessage
		hasParts := false
		if raw, ok := fields["parts"]; ok {
			if err := json.Unmarshal(raw, &parts); err == nil {
				hasParts = true
			}
		}
		parsed[i] = parsedContent{fields: fields, parts: parts, hasParts: hasParts, role: role}

		if role != "user" {
			continue
		}
		for j, part := range parts {
			var partFields map[string]json.RawMessage
			if err := json.Unmarshal(part, &partFields); err != nil {
				continue
			}
			if !geminiPartAcceptsUserWrapper(partFields) {
				continue
			}
			var text string
			if err := json.Unmarshal(partFields["text"], &text); err != nil {
				continue
			}
			if !strings.HasPrefix(strings.TrimSpace(text), "<USER_REQUEST>") {
				text = "<USER_REQUEST>\n" + text + "\n</USER_REQUEST>"
				encoded, err := antigravity.MarshalJSONNoEscape(text)
				if err != nil {
					return nil, err
				}
				partFields["text"] = encoded
			}
			ordered, err := marshalOrderedJSON(partFields, geminiPartKeyOrder)
			if err != nil {
				return nil, err
			}
			parts[j] = ordered
			lastContent, lastPart = i, j
		}
		parsed[i].parts = parts
	}

	if lastContent >= 0 && lastPart >= 0 {
		var partFields map[string]json.RawMessage
		if err := json.Unmarshal(parsed[lastContent].parts[lastPart], &partFields); err == nil {
			var text string
			if err := json.Unmarshal(partFields["text"], &text); err == nil {
				text += "\n<ADDITIONAL_METADATA>\nThe current local time is: " + now + ".\n</ADDITIONAL_METADATA>"
				encoded, err := antigravity.MarshalJSONNoEscape(text)
				if err != nil {
					return nil, err
				}
				partFields["text"] = encoded
				ordered, err := marshalOrderedJSON(partFields, geminiPartKeyOrder)
				if err != nil {
					return nil, err
				}
				parsed[lastContent].parts[lastPart] = ordered
			}
		}
	}

	rebuilt := make([]json.RawMessage, len(parsed))
	for i, item := range parsed {
		if item.hasParts {
			partsRaw, err := marshalRawJSONArray(item.parts)
			if err != nil {
				return nil, err
			}
			item.fields["parts"] = partsRaw
		}
		ordered, err := marshalOrderedJSON(item.fields, geminiContentKeyOrder)
		if err != nil {
			return nil, err
		}
		rebuilt[i] = ordered
	}
	contentsRaw, err := marshalRawJSONArray(rebuilt)
	if err != nil {
		return nil, err
	}
	return sjson.SetRawBytes(body, "contents", contentsRaw)
}

// marshalRawJSONArray 原样拼接 JSON 数组，避免 json.Marshal([]json.RawMessage) 对 <、>、& 重新转义。
func marshalRawJSONArray(items []json.RawMessage) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			buf.WriteByte(',')
		}
		if !json.Valid(item) {
			return nil, fmt.Errorf("invalid JSON array element at index %d", i)
		}
		buf.Write(item)
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// geminiPartAcceptsUserWrapper 判断 part 是否为可包裹的用户文本，跳过思考、函数调用/响应与内联数据。
func geminiPartAcceptsUserWrapper(fields map[string]json.RawMessage) bool {
	if len(fields) == 0 {
		return false
	}
	for _, key := range []string{"functionCall", "functionResponse", "inlineData", "fileData", "executableCode", "codeExecutionResult"} {
		if _, ok := fields[key]; ok {
			return false
		}
	}
	if raw, ok := fields["thought"]; ok && gjson.ParseBytes(raw).Bool() {
		return false
	}
	text, ok := fields["text"]
	if !ok {
		return false
	}
	var value string
	if err := json.Unmarshal(text, &value); err != nil {
		return false
	}
	return value != ""
}

// applyGeminiGenerationDefaults 对齐官方客户端：带 thinkingLevel 的模型始终携带 thinkingConfig。
func applyGeminiGenerationDefaults(inner map[string]json.RawMessage, model string) error {
	if !antigravity.UsesThinkingLevel(model) {
		return nil
	}
	var config map[string]json.RawMessage
	if raw, ok := inner["generationConfig"]; ok && len(raw) > 0 {
		if err := json.Unmarshal(raw, &config); err != nil {
			return nil
		}
	}
	if config == nil {
		config = make(map[string]json.RawMessage)
	}
	if _, ok := config["thinkingConfig"]; ok {
		return nil
	}
	thinkingConfig, err := antigravity.MarshalJSONNoEscape(map[string]any{
		"includeThoughts": true,
		"thinkingLevel":   antigravity.ThinkingLevelForModelName(model),
	})
	if err != nil {
		return err
	}
	config["thinkingConfig"] = thinkingConfig
	ordered, err := marshalOrderedJSON(config, geminiGenerationConfigKeyOrder)
	if err != nil {
		return err
	}
	inner["generationConfig"] = ordered
	return nil
}
