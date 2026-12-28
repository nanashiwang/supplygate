//go:build unit

package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/stretchr/testify/require"
)

func TestAntigravityValidationError(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   int
		reason string
	}{
		{errors.New("invalid_grant secret"), 400, "ANTIGRAVITY_INVALID_RT"},
		{errors.New("access_denied secret"), 400, "ANTIGRAVITY_INVALID_RT"},
		{errors.New("invalid_client secret"), 400, "ANTIGRAVITY_OAUTH_CONFIG"},
		{infraerrors.BadRequest("ANTIGRAVITY_OAUTH_CLIENT_SECRET_MISSING", "secret"), 400, "ANTIGRAVITY_OAUTH_CONFIG"},
		{&url.Error{Op: "POST", URL: "https://example.invalid", Err: errors.New("secret")}, 503, "ANTIGRAVITY_CONNECTION_FAILED"},
		{errors.New("HTTP 502 secret"), 503, "ANTIGRAVITY_UPSTREAM_ERROR"},
	} {
		code, status := infraerrors.ToHTTP(antigravityValidationError(tc.err))
		require.Equal(t, tc.code, code)
		require.Equal(t, tc.reason, status.Reason)
		require.NotContains(t, status.Message, "secret")
	}
}

func TestGoogleOAuthVerifiedProxy(t *testing.T) {
	t.Setenv(geminicli.GeminiCLIOAuthClientSecretEnv, "dummy")
	repo := &stubSystemProxyRepo{proxies: []ProxyWithAccountCount{
		{Proxy: Proxy{ID: 1, Name: "failed", Status: StatusActive}},
		{Proxy: Proxy{ID: 2, Name: "healthy", Status: StatusActive, Protocol: "http", Host: "proxy.invalid", Port: 80, Username: "example", Password: "test-password"}},
	}}
	cache := &stubProxyLatencyCache{data: map[int64]*ProxyLatencyInfo{1: {Success: false}, 2: {Success: true}}}
	pool := NewSystemProxyPool(repo, cache)
	ag := ProvideAntigravityOAuthService(pool)
	t.Cleanup(ag.Stop)
	ctx := t.Context()
	auto := int64Ptr(ProxyIDAuto)
	link, err := ag.GenerateAuthURL(ctx, auto)
	require.NoError(t, err)
	require.Equal(t, int64(2), *link.ProxyID)

	client := &mockGeminiOAuthClient{exchangeCodeFunc: func(_ context.Context, _, _, _, _, proxy string) (*geminicli.TokenResponse, error) {
		require.Equal(t, repo.proxies[1].URL(), proxy)
		return &geminicli.TokenResponse{AccessToken: "test", RefreshToken: "mock", ExpiresIn: 3600}, nil
	}}
	gemini := ProvideGeminiOAuthService(pool, client, nil, &mockDriveClient{}, &config.Config{})
	t.Cleanup(gemini.Stop)
	_, err = gemini.GenerateAuthURL(ctx, auto, "", "manual-project", "google_one", "")
	require.Equal(t, "NO_AVAILABLE_SYSTEM_PROXY", infraerrors.Reason(err), "Antigravity reserved the Google slot")
	pool.nowFn = func() time.Time { return time.Now().Add(time.Minute) }
	auth, err := gemini.GenerateAuthURL(ctx, auto, "", "manual-project", "google_one", "")
	require.NoError(t, err)
	require.Equal(t, *link.ProxyID, *auth.ProxyID)
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(old)
	info, err := gemini.ExchangeCode(ctx, &GeminiExchangeCodeInput{SessionID: auth.SessionID, Code: "test", State: auth.State, ProxyID: auto})
	require.NoError(t, err)
	require.Equal(t, "manual-project", info.ProjectID)
	require.NotContains(t, out.String(), "test-password")
	require.NotContains(t, out.String(), auth.SessionID)

	accounts := &recordingAccountRepoForProxyAuto{}
	svc := &adminServiceImpl{accountRepo: accounts, proxyRepo: repo, proxyLatencyCache: cache}
	input := &CreateAccountInput{Name: "test", Platform: PlatformAntigravity, Type: AccountTypeOAuth, ProxyID: link.ProxyID, ProxyAutoSelected: true, SkipDefaultGroupBind: true}
	account, err := svc.CreateAccount(ctx, input)
	require.NoError(t, err)
	require.Equal(t, *link.ProxyID, *account.ProxyID)
	cache.data[2].Success = false
	_, err = svc.CreateAccount(ctx, input)
	require.Equal(t, "NO_AVAILABLE_SYSTEM_PROXY", infraerrors.Reason(err))
	_, err = ag.ValidateRefreshTokenForImport(ctx, "example", auto)
	require.Equal(t, "NO_AVAILABLE_SYSTEM_PROXY", infraerrors.Reason(err))
	cache.data[2].Success = true
	repo.proxies[1].UsedAccountCount = MaxSystemProxyLifetimeUses
	_, err = svc.CreateAccount(ctx, input)
	require.Equal(t, "NO_AVAILABLE_SYSTEM_PROXY", infraerrors.Reason(err))
	require.Len(t, accounts.createdAccounts, 1)
	input.ProxyAutoSelected = false
	_, err = svc.CreateAccount(ctx, input)
	require.Equal(t, "NO_AVAILABLE_SYSTEM_PROXY", infraerrors.Reason(err))
}

type privacyTestRepo struct {
	recordingAccountRepoForProxyAuto
	writes atomic.Int32
}

func (r *privacyTestRepo) UpdateExtra(context.Context, int64, map[string]any) error {
	r.writes.Add(1)
	return nil
}

type privacyTestTransport struct{}

func (privacyTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
}

func TestAntigravityCreateSinglePrivacyWrite(t *testing.T) {
	oldFactory := antigravityClientFactory
	antigravityClientFactory = func(_ string, seed int64) (*antigravity.Client, error) {
		return antigravity.NewClientWithHTTPClient(
			&http.Client{Transport: privacyTestTransport{}},
			antigravity.ClientIdentityForSeed(seed),
		), nil
	}
	defer func() { antigravityClientFactory = oldFactory }()
	synctest.Test(t, func(t *testing.T) {
		repo := &privacyTestRepo{}
		svc := &adminServiceImpl{accountRepo: repo}
		account, err := svc.CreateAccount(t.Context(), &CreateAccountInput{
			Name: "test", Platform: PlatformAntigravity, Type: AccountTypeOAuth, ProxyID: int64Ptr(ProxyIDClear),
			Credentials: map[string]any{"access_token": "example", "project_id": "demo"}, SkipDefaultGroupBind: true,
		})
		require.NoError(t, err)
		// The admin handler performs this write before serializing the response.
		svc.ForceAntigravityPrivacy(t.Context(), account)
		synctest.Wait()
		require.Equal(t, int32(1), repo.writes.Load())
		require.Equal(t, AntigravityPrivacySet, account.Extra["privacy_mode"])
	})
}
