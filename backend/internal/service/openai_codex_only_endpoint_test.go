package service

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRejectCodexOnlyNonResponsesEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)

	codexOnly := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{"codex_cli_only": true}}
	err := rejectCodexOnlyNonResponsesEndpoint(c, codexOnly)
	require.Error(t, err)
	assert.Equal(t, 403, rec.Code)

	// 非 codex_cli_only 或 APIKey 账号不拦截
	assert.NoError(t, rejectCodexOnlyNonResponsesEndpoint(c, &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}))
	assert.NoError(t, rejectCodexOnlyNonResponsesEndpoint(c, &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{"codex_cli_only": true}}))
	assert.NoError(t, rejectCodexOnlyNonResponsesEndpoint(c, nil))
}

func TestIsOpenAIResponseModelMismatch(t *testing.T) {
	assert.False(t, isOpenAIResponseModelMismatch("gpt-5.1-codex", "gpt-5.1-codex"))
	assert.False(t, isOpenAIResponseModelMismatch("gpt-5.1-codex", "gpt-5.1-codex-2026-09-15"))
	assert.False(t, isOpenAIResponseModelMismatch("", "gpt-5.1-codex"))
	assert.False(t, isOpenAIResponseModelMismatch("gpt-5.1-codex", ""))
	assert.True(t, isOpenAIResponseModelMismatch("gpt-5.1-codex", "gpt-5.1-mini"))
}
