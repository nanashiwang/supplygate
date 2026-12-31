package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenAISessionGateSerializesSameSession(t *testing.T) {
	g := newOpenAISessionGate()
	ctx := context.Background()

	release, err := g.acquire(ctx, "session-a", time.Second)
	require.NoError(t, err)

	acquired := make(chan struct{})
	go func() {
		release2, err2 := g.acquire(ctx, "session-a", time.Second)
		if err2 == nil {
			close(acquired)
			release2()
		}
	}()

	select {
	case <-acquired:
		t.Fatal("same session request should wait while previous request is in flight")
	case <-time.After(100 * time.Millisecond):
	}

	// 不同会话不应被阻塞。
	releaseOther, err := g.acquire(ctx, "session-b", 50*time.Millisecond)
	require.NoError(t, err)
	releaseOther()

	release()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("waiting request should acquire after release")
	}
}

func TestOpenAISessionGateTimesOut(t *testing.T) {
	g := newOpenAISessionGate()
	ctx := context.Background()

	release, err := g.acquire(ctx, "session-timeout", time.Second)
	require.NoError(t, err)
	defer release()

	release2, err := g.acquire(ctx, "session-timeout", 50*time.Millisecond)
	require.ErrorIs(t, err, ErrOpenAISessionBusy)
	assert.Nil(t, release2)
}

func TestOpenAISessionGateReleaseIdempotent(t *testing.T) {
	g := newOpenAISessionGate()
	release, err := g.acquire(context.Background(), "session-idem", time.Second)
	require.NoError(t, err)
	release()
	assert.NotPanics(t, release)

	release2, err := g.acquire(context.Background(), "session-idem", 50*time.Millisecond)
	require.NoError(t, err)
	release2()
}

func TestOpenAIOAuthSessionGateKey(t *testing.T) {
	assert.Equal(t, "", openAIOAuthSessionGateKey(nil))
	assert.Equal(t, "sess-1", openAIOAuthSessionGateKey([]byte(`{"client_metadata":{"session_id":"sess-1"},"prompt_cache_key":"cache-1"}`)))
	assert.Equal(t, "cache-2", openAIOAuthSessionGateKey([]byte(`{"prompt_cache_key":"cache-2"}`)))
	assert.Equal(t, "", openAIOAuthSessionGateKey([]byte(`{"model":"gpt-5.1"}`)))
}

func TestAcquireOpenAISessionGateSkipsNonOAuth(t *testing.T) {
	s := &OpenAIGatewayService{}
	release, err := s.acquireOpenAISessionGate(context.Background(), &Account{ID: 1, Type: AccountTypeAPIKey}, "session")
	require.NoError(t, err)
	release()
}
