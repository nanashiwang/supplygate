package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCodexOfficialTurnMetadataPreservesClientVariableFields(t *testing.T) {
	template := `{"agent_name":"/workspace/project","sandbox":"landlock","sandbox_mode":"workspace-write","thread_source":"subagent","turn_trigger":"user","auto_review_enabled":true,"node_repl_auto_review_required":false,"node_repl_disabled":true,"analytics_enabled":false}`
	raw := codexOfficialTurnMetadataWithHistoryAndTemplate("sess-1", "inst-1", "codex_exec", "gpt-5.1-codex", "high", "cold_resume", template)
	require.NotEmpty(t, raw)
	var meta map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &meta))
	assert.Equal(t, "/workspace/project", meta["agent_name"])
	assert.Equal(t, "landlock", meta["sandbox"])
	assert.Equal(t, "workspace-write", meta["sandbox_mode"])
	assert.Equal(t, "subagent", meta["thread_source"])
	assert.Equal(t, "user", meta["turn_trigger"])
	assert.Equal(t, true, meta["auto_review_enabled"])
	assert.Equal(t, false, meta["node_repl_auto_review_required"])
	assert.Equal(t, true, meta["node_repl_disabled"])
	assert.Equal(t, false, meta["analytics_enabled"])
	// 会话/轮次字段仍由网关重新生成
	assert.Equal(t, "sess-1", meta["session_id"])
	assert.Equal(t, "cold_resume", meta["history_initialization"])
	assert.NotEmpty(t, meta["turn_id"])
	assert.Equal(t, meta["turn_id"], meta["root_turn_id"])
}

func TestCodexOfficialTurnMetadataIgnoresInvalidClientVariableFields(t *testing.T) {
	template := `{"agent_name":"/x","sandbox":"bogus","sandbox_mode":"bogus","turn_trigger":"bogus"}`
	raw := codexOfficialTurnMetadataWithHistoryAndTemplate("sess-2", "inst-2", "codex_exec", "gpt-5.1-codex", "high", "new", template)
	var meta map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &meta))
	assert.Equal(t, "seatbelt", meta["sandbox"])
	assert.Equal(t, "read-only", meta["sandbox_mode"])
	assert.Equal(t, "exec", meta["turn_trigger"])
	assert.Equal(t, "/x", meta["agent_name"])
}
