package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsolateOpenAISessionID(t *testing.T) {
	t.Run("empty_raw_returns_empty", func(t *testing.T) {
		assert.Equal(t, "", isolateOpenAISessionID(1, ""))
		assert.Equal(t, "", isolateOpenAISessionID(1, "   "))
	})

	t.Run("deterministic", func(t *testing.T) {
		a := isolateOpenAISessionID(42, "sess_abc123")
		b := isolateOpenAISessionID(42, "sess_abc123")
		assert.Equal(t, a, b)
	})

	t.Run("different_apiKeyID_different_result", func(t *testing.T) {
		a := isolateOpenAISessionID(1, "same_session")
		b := isolateOpenAISessionID(2, "same_session")
		require.NotEqual(t, a, b, "不同 API Key 使用相同 session_id 应产生不同隔离值")
	})

	t.Run("different_raw_different_result", func(t *testing.T) {
		a := isolateOpenAISessionID(1, "session_a")
		b := isolateOpenAISessionID(1, "session_b")
		require.NotEqual(t, a, b)
	})

	t.Run("format_is_uuid", func(t *testing.T) {
		result := isolateOpenAISessionID(99, "test_session")
		assert.Len(t, result, 36, "应为标准 UUID 字符串")
		assert.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, result)
	})

	t.Run("zero_apiKeyID_still_works", func(t *testing.T) {
		result := isolateOpenAISessionID(0, "session")
		assert.NotEmpty(t, result)
		// apiKeyID=0 与 apiKeyID=1 应产生不同结果
		other := isolateOpenAISessionID(1, "session")
		assert.NotEqual(t, result, other)
	})
}

func TestIsolateOpenAISessionIDForAccount(t *testing.T) {
	t.Run("empty_raw_returns_empty", func(t *testing.T) {
		assert.Equal(t, "", isolateOpenAISessionIDForAccount(1, 99, ""))
		assert.Equal(t, "", isolateOpenAISessionIDForAccount(1, 99, "   "))
	})

	t.Run("same_account_stable", func(t *testing.T) {
		a := isolateOpenAISessionIDForAccount(42, 99, "sess_abc123")
		b := isolateOpenAISessionIDForAccount(42, 99, "sess_abc123")
		assert.Equal(t, a, b)
	})

	t.Run("different_account_different_result", func(t *testing.T) {
		a := isolateOpenAISessionIDForAccount(42, 99, "sess_abc123")
		b := isolateOpenAISessionIDForAccount(42, 100, "sess_abc123")
		require.NotEqual(t, a, b, "换号重试落到不同账号时应生成不同上游会话标识")
		assert.Len(t, a, 36)
		assert.Len(t, b, 36)
	})

	t.Run("zero_account_falls_back_to_legacy", func(t *testing.T) {
		assert.Equal(t, isolateOpenAISessionID(42, "sess_abc123"), isolateOpenAISessionIDForAccount(42, 0, "sess_abc123"))
	})
}
