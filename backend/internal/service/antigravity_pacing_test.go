package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// --- stub: AntigravityPacingCache ---

type stubAntigravityPacingCache struct {
	mu sync.Mutex

	reserveFn     func(ctx context.Context, accountID int64, now time.Time, dayKey string, limits AntigravityPacingLimits) (AntigravityPacingReservation, error)
	reserveCalls  int
	reserveLimits []AntigravityPacingLimits
	reserveDays   []string

	anomalyCount int64
	anomalyCalls []int64
	resetCalls   []int64
}

func (s *stubAntigravityPacingCache) ReserveAntigravityRequest(ctx context.Context, accountID int64, now time.Time, dayKey string, limits AntigravityPacingLimits) (AntigravityPacingReservation, error) {
	s.mu.Lock()
	s.reserveCalls++
	s.reserveLimits = append(s.reserveLimits, limits)
	s.reserveDays = append(s.reserveDays, dayKey)
	fn := s.reserveFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, accountID, now, dayKey, limits)
	}
	return AntigravityPacingReservation{Allowed: true}, nil
}

func (s *stubAntigravityPacingCache) IncrementAntigravityAnomaly(_ context.Context, accountID int64) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.anomalyCalls = append(s.anomalyCalls, accountID)
	s.anomalyCount++
	return s.anomalyCount, nil
}

func (s *stubAntigravityPacingCache) ResetAntigravityAnomaly(_ context.Context, accountID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetCalls = append(s.resetCalls, accountID)
	return nil
}

// --- stub: AccountRepository（仅记录临时不可调度调用） ---

type pacingTempUnschedCall struct {
	accountID int64
	until     time.Time
	reason    string
}

type pacingAccountRepoStub struct {
	AccountRepository
	tempUnschedCalls []pacingTempUnschedCall
}

func (r *pacingAccountRepoStub) SetTempUnschedulable(_ context.Context, id int64, until time.Time, reason string) error {
	r.tempUnschedCalls = append(r.tempUnschedCalls, pacingTempUnschedCall{accountID: id, until: until, reason: reason})
	return nil
}

func newPacingTestService(cfg config.AntigravityPacingConfig, cache AntigravityPacingCache, repo AccountRepository) *AntigravityGatewayService {
	return &AntigravityGatewayService{
		settingService: &SettingService{cfg: &config.Config{Gateway: config.GatewayConfig{AntigravityPacing: cfg}}},
		pacingCache:    cache,
		accountRepo:    repo,
	}
}

func TestAntigravityPacingSettings_GlobalAndExtraOverrides(t *testing.T) {
	svc := newPacingTestService(config.AntigravityPacingConfig{
		Enabled:          true,
		MinIntervalMs:    900,
		JitterPercent:    40,
		MaxConcurrent:    3,
		MaxRPM:           30,
		MaxDailyRequests: 1500,
		MaxWaitMs:        10000,
	}, nil, nil)

	settings := svc.antigravityPacingSettings(&Account{ID: 1})
	require.True(t, settings.Enabled)
	require.Equal(t, 900*time.Millisecond, settings.MinInterval)
	require.Equal(t, 40, settings.JitterPercent)
	require.Equal(t, 3, settings.MaxConcurrent)
	require.Equal(t, 30, settings.MaxRPM)
	require.Equal(t, 1500, settings.MaxDaily)
	require.Equal(t, 10*time.Second, settings.MaxWait)

	account := &Account{ID: 2, Extra: map[string]any{
		"antigravity_pacing_enabled":     true,
		"antigravity_min_interval_ms":    float64(1200),
		"antigravity_jitter_percent":     float64(120),
		"antigravity_max_concurrent":     float64(1),
		"antigravity_max_rpm":            float64(10),
		"antigravity_max_daily_requests": float64(50),
		"antigravity_max_wait_ms":        float64(2000),
	}}
	settings = svc.antigravityPacingSettings(account)
	require.True(t, settings.Enabled)
	require.Equal(t, 1200*time.Millisecond, settings.MinInterval)
	require.Equal(t, antigravityPacingMaxJitterPercent, settings.JitterPercent)
	require.Equal(t, 1, settings.MaxConcurrent)
	require.Equal(t, 10, settings.MaxRPM)
	require.Equal(t, 50, settings.MaxDaily)
	require.Equal(t, 2*time.Second, settings.MaxWait)

	disabled := &Account{ID: 3, Extra: map[string]any{"antigravity_pacing_enabled": false}}
	require.False(t, svc.antigravityPacingSettings(disabled).Enabled)
}

func TestAcquireAntigravityPacing_DisabledByZeroConfig(t *testing.T) {
	cache := &stubAntigravityPacingCache{}
	svc := newPacingTestService(config.AntigravityPacingConfig{}, cache, nil)
	release, err := svc.acquireAntigravityPacing(context.Background(), &Account{ID: 1})
	require.NoError(t, err)
	require.NotNil(t, release)
	release()
	require.Equal(t, 0, cache.reserveCalls)
}

func TestAcquireAntigravityPacing_DailyLimitTempUnschedulesUntilNextLocalDay(t *testing.T) {
	repo := &pacingAccountRepoStub{}
	cache := &stubAntigravityPacingCache{
		reserveFn: func(context.Context, int64, time.Time, string, AntigravityPacingLimits) (AntigravityPacingReservation, error) {
			return AntigravityPacingReservation{Allowed: false, Reason: "daily"}, nil
		},
	}
	svc := newPacingTestService(config.AntigravityPacingConfig{
		Enabled:          true,
		MaxDailyRequests: 20,
		MaxWaitMs:        1000,
	}, cache, repo)
	account := &Account{ID: 7, Extra: map[string]any{"antigravity_timezone": "Asia/Tokyo"}}

	_, err := svc.acquireAntigravityPacing(context.Background(), account)
	require.Error(t, err)
	var limitErr *antigravityPacingLimitError
	require.ErrorAs(t, err, &limitErr)
	require.Equal(t, "daily", limitErr.reason)

	require.Len(t, repo.tempUnschedCalls, 1)
	call := repo.tempUnschedCalls[0]
	require.Equal(t, int64(7), call.accountID)
	require.Contains(t, call.reason, "daily request limit")
	loc, loadErr := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, loadErr)
	now := time.Now().In(loc)
	expected := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
	require.True(t, call.until.Equal(expected), "until=%s expected=%s", call.until, expected)
	require.Len(t, cache.reserveDays, 1)
	require.Equal(t, now.Format("2006-01-02"), cache.reserveDays[0])
}

func TestAcquireAntigravityPacing_RPMLimitReturnsError(t *testing.T) {
	cache := &stubAntigravityPacingCache{
		reserveFn: func(context.Context, int64, time.Time, string, AntigravityPacingLimits) (AntigravityPacingReservation, error) {
			return AntigravityPacingReservation{Allowed: false, Reason: "rpm", RetryAfter: time.Second}, nil
		},
	}
	svc := newPacingTestService(config.AntigravityPacingConfig{Enabled: true, MaxRPM: 5, MaxWaitMs: 1000}, cache, nil)
	_, err := svc.acquireAntigravityPacing(context.Background(), &Account{ID: 1})
	var limitErr *antigravityPacingLimitError
	require.ErrorAs(t, err, &limitErr)
	require.Equal(t, "rpm", limitErr.reason)
}

func TestAcquireAntigravityPacing_IntervalWaitsThenAllows(t *testing.T) {
	var calls int
	cache := &stubAntigravityPacingCache{
		reserveFn: func(context.Context, int64, time.Time, string, AntigravityPacingLimits) (AntigravityPacingReservation, error) {
			calls++
			if calls == 1 {
				return AntigravityPacingReservation{Allowed: false, Reason: "interval", RetryAfter: 5 * time.Millisecond}, nil
			}
			return AntigravityPacingReservation{Allowed: true}, nil
		},
	}
	svc := newPacingTestService(config.AntigravityPacingConfig{
		Enabled:       true,
		MinIntervalMs: 10,
		MaxWaitMs:     500,
	}, cache, nil)
	start := time.Now()
	release, err := svc.acquireAntigravityPacing(context.Background(), &Account{ID: 1})
	require.NoError(t, err)
	release()
	require.Equal(t, 2, calls)
	require.GreaterOrEqual(t, time.Since(start), 5*time.Millisecond)
}

func TestAcquireAntigravityPacing_IntervalExceedsWaitBudget(t *testing.T) {
	cache := &stubAntigravityPacingCache{
		reserveFn: func(context.Context, int64, time.Time, string, AntigravityPacingLimits) (AntigravityPacingReservation, error) {
			return AntigravityPacingReservation{Allowed: false, Reason: "interval", RetryAfter: time.Second}, nil
		},
	}
	svc := newPacingTestService(config.AntigravityPacingConfig{
		Enabled:       true,
		MinIntervalMs: 1000,
		MaxWaitMs:     20,
	}, cache, nil)
	_, err := svc.acquireAntigravityPacing(context.Background(), &Account{ID: 1})
	var limitErr *antigravityPacingLimitError
	require.ErrorAs(t, err, &limitErr)
	require.Equal(t, "interval", limitErr.reason)
}

func TestAcquireAntigravityPacing_ConcurrencyLimit(t *testing.T) {
	svc := newPacingTestService(config.AntigravityPacingConfig{
		Enabled:       true,
		MaxConcurrent: 1,
		MaxWaitMs:     30,
	}, nil, nil)
	account := &Account{ID: 9}

	release1, err := svc.acquireAntigravityPacing(context.Background(), account)
	require.NoError(t, err)

	_, err = svc.acquireAntigravityPacing(context.Background(), account)
	var limitErr *antigravityPacingLimitError
	require.ErrorAs(t, err, &limitErr)
	require.Equal(t, "concurrency", limitErr.reason)

	release1()

	release2, err := svc.acquireAntigravityPacing(context.Background(), account)
	require.NoError(t, err)
	release2()
}

func TestDetectAntigravityAnomaly(t *testing.T) {
	htmlHeader := http.Header{"Content-Type": []string{"text/html; charset=utf-8"}}
	jsonHeader := http.Header{"Content-Type": []string{"application/json"}}

	cases := []struct {
		name     string
		status   int
		header   http.Header
		body     string
		want     bool
		wantText string
	}{
		{name: "403 html challenge", status: 403, header: htmlHeader, body: "<html>Sorry</html>", want: true, wantText: "html_challenge"},
		{name: "403 captcha keyword", status: 403, header: jsonHeader, body: `{"error":{"message":"please complete the CAPTCHA"}}`, want: true, wantText: "captcha"},
		{name: "429 unusual traffic", status: 429, header: jsonHeader, body: `{"error":{"message":"unusual traffic detected"}}`, want: true, wantText: "unusual traffic"},
		{name: "403 html body without content-type", status: 403, header: jsonHeader, body: "<!DOCTYPE html><html></html>", want: true, wantText: "html_challenge"},
		{name: "403 generic json", status: 403, header: jsonHeader, body: `{"error":{"message":"permission denied"}}`, want: false},
		{name: "403 credits", status: 403, header: jsonHeader, body: `{"error":{"message":"Insufficient GOOGLE_ONE_AI credits"}}`, want: false},
		{name: "400 captcha not anomaly", status: 400, header: jsonHeader, body: `{"error":{"message":"captcha"}}`, want: false},
		{name: "200 html not anomaly via detect", status: 200, header: htmlHeader, body: "<html></html>", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := detectAntigravityAnomaly(tc.status, tc.header, []byte(tc.body))
			require.Equal(t, tc.want, got)
			if tc.want {
				require.Equal(t, tc.wantText, reason)
			}
		})
	}
	require.True(t, isAntigravityHTMLChallenge(htmlHeader))
	require.False(t, isAntigravityHTMLChallenge(jsonHeader))
}

func TestHandleAntigravityAnomaly_CooldownTiers(t *testing.T) {
	repo := &pacingAccountRepoStub{}
	cache := &stubAntigravityPacingCache{}
	svc := newPacingTestService(config.AntigravityPacingConfig{Enabled: true}, cache, repo)

	expected := []time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour, 24 * time.Hour}
	for i, want := range expected {
		before := time.Now()
		svc.handleAntigravityAnomaly(context.Background(), "[test]", &Account{ID: 5}, http.StatusForbidden, "captcha")
		require.Len(t, repo.tempUnschedCalls, i+1)
		call := repo.tempUnschedCalls[i]
		require.Equal(t, int64(5), call.accountID)
		require.Contains(t, call.reason, "captcha")
		require.Contains(t, call.reason, "status=403")
		require.WithinDuration(t, before.Add(want), call.until, time.Second)
	}
	require.Equal(t, []int64{5, 5, 5, 5, 5}, cache.anomalyCalls)
}

func TestAntigravityRetryLoop_AnomalyPausesAccountAndSwitches(t *testing.T) {
	oldBaseURLs := append([]string(nil), antigravity.BaseURLs...)
	oldAvailability := antigravity.DefaultURLAvailability
	defer func() {
		antigravity.BaseURLs = oldBaseURLs
		antigravity.DefaultURLAvailability = oldAvailability
	}()
	antigravity.BaseURLs = []string{"https://ag-1.test"}
	antigravity.DefaultURLAvailability = antigravity.NewURLAvailability(time.Minute)

	repo := &pacingAccountRepoStub{}
	cache := &stubAntigravityPacingCache{}
	upstream := &queuedHTTPUpstreamStub{
		responses: []*http.Response{
			{
				StatusCode: http.StatusForbidden,
				Header:     http.Header{"Content-Type": []string{"text/html"}},
				Body:       io.NopCloser(strings.NewReader("<html>unusual traffic</html>")),
			},
		},
		errors: []error{nil},
	}
	svc := &AntigravityGatewayService{accountRepo: repo, pacingCache: cache}
	account := &Account{
		ID:          105,
		Name:        "acc-105",
		Type:        AccountTypeOAuth,
		Platform:    PlatformAntigravity,
		Status:      StatusActive,
		Schedulable: true,
	}

	_, err := svc.antigravityRetryLoop(antigravityRetryLoopParams{
		ctx:            context.Background(),
		prefix:         "[test]",
		account:        account,
		accessToken:    "token",
		action:         "generateContent",
		body:           []byte(`{"model":"claude-sonnet-4-5","request":{}}`),
		httpUpstream:   upstream,
		accountRepo:    repo,
		requestedModel: "claude-sonnet-4-5",
		handleError: func(context.Context, string, *Account, int, http.Header, []byte, string, int64, string, bool) *handleModelRateLimitResult {
			return nil
		},
	})
	var switchErr *AntigravityAccountSwitchError
	require.ErrorAs(t, err, &switchErr)
	require.Equal(t, int64(105), switchErr.OriginalAccountID)
	require.Len(t, repo.tempUnschedCalls, 1)
	require.Contains(t, repo.tempUnschedCalls[0].reason, "anomaly")
	require.Equal(t, []int64{105}, cache.anomalyCalls)
}

func TestAntigravityRetryLoop_GenericForbiddenIsNotAnomaly(t *testing.T) {
	oldBaseURLs := append([]string(nil), antigravity.BaseURLs...)
	oldAvailability := antigravity.DefaultURLAvailability
	defer func() {
		antigravity.BaseURLs = oldBaseURLs
		antigravity.DefaultURLAvailability = oldAvailability
	}()
	antigravity.BaseURLs = []string{"https://ag-1.test"}
	antigravity.DefaultURLAvailability = antigravity.NewURLAvailability(time.Minute)

	repo := &pacingAccountRepoStub{}
	cache := &stubAntigravityPacingCache{}
	upstream := &queuedHTTPUpstreamStub{
		responses: []*http.Response{
			{
				StatusCode: http.StatusForbidden,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"permission denied"}}`)),
			},
		},
		errors: []error{nil},
	}
	svc := &AntigravityGatewayService{accountRepo: repo, pacingCache: cache}
	account := &Account{ID: 106, Name: "acc-106", Type: AccountTypeOAuth, Platform: PlatformAntigravity, Status: StatusActive, Schedulable: true}

	result, err := svc.antigravityRetryLoop(antigravityRetryLoopParams{
		ctx:            context.Background(),
		prefix:         "[test]",
		account:        account,
		accessToken:    "token",
		action:         "generateContent",
		body:           []byte(`{"model":"claude-sonnet-4-5","request":{}}`),
		httpUpstream:   upstream,
		accountRepo:    repo,
		requestedModel: "claude-sonnet-4-5",
		handleError: func(context.Context, string, *Account, int, http.Header, []byte, string, int64, string, bool) *handleModelRateLimitResult {
			return nil
		},
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, http.StatusForbidden, result.resp.StatusCode)
	require.Empty(t, repo.tempUnschedCalls)
	require.Empty(t, cache.anomalyCalls)
}

func TestForward_PacingLimitReturnsFailover(t *testing.T) {
	gin.SetMode(gin.TestMode)
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	body, err := json.Marshal(map[string]any{
		"model":      "claude-opus-4-6",
		"messages":   []map[string]any{{"role": "user", "content": "hi"}},
		"max_tokens": 1,
		"stream":     false,
	})
	require.NoError(t, err)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body))

	repo := &pacingAccountRepoStub{}
	cache := &stubAntigravityPacingCache{
		reserveFn: func(context.Context, int64, time.Time, string, AntigravityPacingLimits) (AntigravityPacingReservation, error) {
			return AntigravityPacingReservation{Allowed: false, Reason: "rpm"}, nil
		},
	}
	svc := &AntigravityGatewayService{
		settingService: NewSettingService(&antigravitySettingRepoStub{}, &config.Config{Gateway: config.GatewayConfig{
			AntigravityPacing: config.AntigravityPacingConfig{Enabled: true, MaxRPM: 1, MaxWaitMs: 1000},
		}}),
		tokenProvider: &AntigravityTokenProvider{},
		httpUpstream:  &httpUpstreamStub{},
		pacingCache:   cache,
		accountRepo:   repo,
	}
	account := &Account{
		ID:          1,
		Name:        "acc-1",
		Platform:    PlatformAntigravity,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Credentials: map[string]any{"access_token": "token"},
	}

	_, err = svc.Forward(context.Background(), c, account, body, false)
	var failoverErr *UpstreamFailoverError
	require.ErrorAs(t, err, &failoverErr)
	require.Equal(t, http.StatusTooManyRequests, failoverErr.StatusCode)
	require.Equal(t, 1, cache.reserveCalls)
}
