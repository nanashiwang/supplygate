//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestRetireGeminiModelsMigration(t *testing.T) {
	tx := testTx(t)
	script, err := migrations.FS.ReadFile("151_retire_gemini_models.sql")
	require.NoError(t, err)
	const key = "supplier_quote_catalog_v1"
	const draft = `[{"platform":"gemini","model":"gemini-4-neon","discount":0.33},{"platform":"openai","model":"gemini-4"}]`
	const live = `[{"platform":"gemini","model":"gemini-4-neon","discount":0.29},{"platform":"antigravity","model":"gemini-4-hydrogen"}]`
	_, err = tx.ExecContext(t.Context(), `INSERT INTO settings(key,value,updated_at) VALUES ($1,$2,now())
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, key, `{
		"revision":7,"published_revision":5,
		"draft":[{"platform":"gemini","model":" GEMINI-4 "},{"platform":"gemini","model":"gemini-4-neon","discount":0.33},
		         {"platform":"openai","model":"gemini-4"},{"platform":"gemini","model":"gemini-4-argon"}],
		"live":[{"platform":"gemini","model":"gemini-4-neon","discount":0.29},{"platform":"antigravity","model":"gemini-4-argon"},
		        {"platform":"antigravity","model":"gemini-4-hydrogen"},{"platform":"gemini","model":"models/gemini-4"}]
	}`)
	require.NoError(t, err)
	for range 2 {
		_, err = tx.ExecContext(t.Context(), string(script))
		require.NoError(t, err)
		var gotDraft, gotLive string
		var rev, published int
		err = tx.QueryRowContext(t.Context(), `SELECT value::jsonb->'draft',value::jsonb->'live',
			value::jsonb->>'revision',value::jsonb->>'published_revision' FROM settings WHERE key=$1`, key).
			Scan(&gotDraft, &gotLive, &rev, &published)
		require.NoError(t, err)
		require.JSONEq(t, draft, gotDraft)
		require.JSONEq(t, live, gotLive)
		require.Equal(t, 8, rev)
		require.Equal(t, 8, published)
	}
}
