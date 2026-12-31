package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenAITokenRefreshJitter(t *testing.T) {
	expiresAt := time.Now().Add(time.Hour)
	account := &Account{ID: 99, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"expires_at": expiresAt.Format(time.RFC3339)}}

	jitter := openAITokenRefreshJitter(account)
	require.GreaterOrEqual(t, jitter, time.Duration(0))
	require.Less(t, jitter, openAITokenRefreshJitterMax)
	// 同账号同过期时间结果稳定
	assert.Equal(t, jitter, openAITokenRefreshJitter(account))
	// 不同账号抖动不同（统计上应至少有一个不同）
	seenDifferent := false
	for id := int64(100); id < 120; id++ {
		other := &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"expires_at": expiresAt.Format(time.RFC3339)}}
		if openAITokenRefreshJitter(other) != jitter {
			seenDifferent = true
			break
		}
	}
	assert.True(t, seenDifferent)
	assert.Equal(t, openAITokenRefreshSkew+jitter, openAITokenRefreshSkewForAccount(account))
	assert.Equal(t, time.Duration(0), openAITokenRefreshJitter(nil))
}

func TestOpenAITokenRefreshBackoff(t *testing.T) {
	p := &OpenAITokenProvider{}
	require.False(t, p.inRefreshBackoff(99))
	p.markRefreshFailure(99)
	require.True(t, p.inRefreshBackoff(99))
	p.clearRefreshBackoff(99)
	require.False(t, p.inRefreshBackoff(99))

	// 连续失败退避时间递增
	p.markRefreshFailure(100)
	first, _ := p.refreshBackoff.Load(int64(100))
	p.markRefreshFailure(100)
	second, _ := p.refreshBackoff.Load(int64(100))
	assert.Greater(t, second.(openAITokenRefreshBackoffEntry).until.Sub(first.(openAITokenRefreshBackoffEntry).until), time.Duration(0))
}
