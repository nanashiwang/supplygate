package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/stretchr/testify/require"
)

type metadataRecordingTransport struct {
	mu    sync.Mutex
	paths []string
	uas   []string
}

func (t *metadataRecordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.mu.Lock()
	t.paths = append(t.paths, r.URL.Path)
	t.uas = append(t.uas, r.Header.Get("User-Agent"))
	t.mu.Unlock()

	body := "{}"
	if strings.HasSuffix(r.URL.Path, "/v1internal:loadCodeAssist") {
		body = `{"cloudaicompanionProject":"project-demo"}`
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}, nil
}

func TestAntigravityOAuthService_SyncMetadataUsesAccountIdentityAndTLSSeed(t *testing.T) {
	oldFactory := antigravityClientFactory
	defer func() { antigravityClientFactory = oldFactory }()

	transport := &metadataRecordingTransport{}
	var factorySeed int64
	factoryCalls := 0
	antigravityClientFactory = func(_ string, seed int64) (*antigravity.Client, error) {
		factoryCalls++
		factorySeed = seed
		return antigravity.NewClientWithHTTPClient(
			&http.Client{Transport: transport},
			antigravity.ClientIdentityForSeed(seed),
		), nil
	}

	account := &Account{
		ID:       501,
		Platform: PlatformAntigravity,
		Type:     AccountTypeOAuth,
		Extra:    map[string]any{antigravityFingerprintSeedExtraKey: "123456789012345"},
		Credentials: map[string]any{
			"access_token": "access-token",
			"project_id":   "project-demo",
		},
	}
	svc := &AntigravityOAuthService{}
	err := svc.SyncMetadata(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, 1, factoryCalls)
	require.Equal(t, account.AntigravityFingerprintSeed(), factorySeed)
	require.Len(t, transport.paths, 2)
	require.True(t, strings.HasSuffix(transport.paths[0], "/v1internal:loadCodeAssist"))
	require.True(t, strings.HasSuffix(transport.paths[1], "/v1internal:fetchAvailableModels"))
	for _, ua := range transport.uas {
		require.Equal(t, account.AntigravityClientIdentity().UserAgent(), ua)
	}
}

func TestTokenRefreshService_SyncAntigravityMetadataSchedulesLowFrequency(t *testing.T) {
	oldFactory := antigravityClientFactory
	defer func() { antigravityClientFactory = oldFactory }()

	transport := &metadataRecordingTransport{}
	factoryCalls := 0
	antigravityClientFactory = func(_ string, seed int64) (*antigravity.Client, error) {
		factoryCalls++
		return antigravity.NewClientWithHTTPClient(
			&http.Client{Transport: transport},
			antigravity.ClientIdentityForSeed(seed),
		), nil
	}

	account := Account{
		ID:       502,
		Platform: PlatformAntigravity,
		Type:     AccountTypeOAuth,
		Extra:    map[string]any{antigravityFingerprintSeedExtraKey: "777"},
		Credentials: map[string]any{
			"access_token": "access-token",
			"project_id":   "project-demo",
		},
	}
	svc := &TokenRefreshService{antigravityOAuthService: &AntigravityOAuthService{}}
	accounts := []Account{account}

	// 首次只排期，不立即请求，避免启动时集中发往上游。
	svc.syncAntigravityMetadata(context.Background(), accounts)
	require.Equal(t, 0, factoryCalls)
	next, ok := svc.antigravityMetadataNext.Load(account.ID)
	require.True(t, ok)
	require.True(t, next.(time.Time).After(time.Now()))

	// 到期后执行一次元数据同步，并重新排到下一个周期。
	svc.antigravityMetadataNext.Store(account.ID, time.Now().Add(-time.Second))
	svc.syncAntigravityMetadata(context.Background(), accounts)
	require.Equal(t, 1, factoryCalls)
	require.Len(t, transport.paths, 2)
	next, _ = svc.antigravityMetadataNext.Load(account.ID)
	require.True(t, next.(time.Time).After(time.Now().Add(5*time.Hour)))
}

func TestAntigravityTokenRefresher_NeedsRefreshWithoutExpiresAt(t *testing.T) {
	refresher := NewAntigravityTokenRefresher(nil)
	account := &Account{
		Platform:    PlatformAntigravity,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "token"},
	}
	require.True(t, refresher.NeedsRefresh(account, time.Hour))
}
