package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveOpenAITLSProfileUsesCodexProfileWhenEnabled(t *testing.T) {
	account := &Account{
		ID:       99,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Extra:    map[string]any{"enable_tls_fingerprint": true},
	}
	profile := (&OpenAIGatewayService{}).resolveOpenAITLSProfile(account)
	require.NotNil(t, profile)
	assert.Equal(t, "Codex CLI (rustls)", profile.Name)
	assert.Contains(t, profile.ALPNProtocols, "h2")

	disabled := &Account{ID: 100, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	assert.Nil(t, (&OpenAIGatewayService{}).resolveOpenAITLSProfile(disabled))
}
