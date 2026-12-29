package antigravity

import (
	"bytes"
	"encoding/json"
)

// MarshalJSONNoEscape 序列化 JSON 且关闭 HTML 转义，
// 与官方客户端请求体的原始文本一致（<USER_REQUEST>、& 等保持字面量，而非 \u003c）。
func MarshalJSONNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
