package service

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/tidwall/gjson"
)

// OpenAI 订阅账号请求节奏与异常熔断。
//
// 与 Antigravity 的节奏控制共用跨实例缓存与进程内并发闸门，但使用独立的
// 配置项与账号 Extra 覆盖键（openai_*），避免两套平台的默认值互相影响。
// 账号 ID 全局唯一，因此缓存 key 不会与 Antigravity 账号冲突。

const (
	openAIPacingEnabledExtraKey     = "openai_pacing_enabled"
	openAIPacingMinIntervalExtraKey = "openai_min_interval_ms"
	openAIPacingJitterExtraKey      = "openai_jitter_percent"
	openAIPacingMaxConcurrentKey    = "openai_max_concurrent"
	openAIPacingMaxRPMExtraKey      = "openai_max_rpm"
	openAIPacingMaxDailyExtraKey    = "openai_max_daily_requests"
	openAIPacingMaxWaitExtraKey     = "openai_max_wait_ms"
	openAIPacingActiveStartExtraKey = "openai_active_hours_start"
	openAIPacingActiveEndExtraKey   = "openai_active_hours_end"
	openAIPacingActiveTimezoneKey   = "openai_active_hours_timezone"
	openAIDefaultPacingMaxWait      = 10 * time.Second
	openAIPacingRetryJitterMaxMilli = 80
	openAIPacingConcurrencyLeaseTTL = 30 * time.Minute
	openAIPacingConcurrencyPoll     = 50 * time.Millisecond
)

// openAIPacingConcurrencyCache 是跨实例账号并发租约的可选扩展能力。
// 实现方（Redis 缓存）存在时，并发上限在多实例部署下也生效；未实现时
// 仅回退到进程内闸门。
type openAIPacingConcurrencyCache interface {
	AcquireOpenAIPacingConcurrency(ctx context.Context, accountID int64, token string, max int, ttl time.Duration) (bool, error)
	ReleaseOpenAIPacingConcurrency(ctx context.Context, accountID int64, token string) error
}

func newOpenAIPacingLeaseToken() string {
	buf := make([]byte, 16)
	if _, err := cryptorand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

type openAIPacingSettings struct {
	Enabled       bool
	MinInterval   time.Duration
	JitterPercent int
	MaxConcurrent int
	MaxRPM        int
	MaxDaily      int
	MaxWait       time.Duration
}

func (s *OpenAIGatewayService) openAIPacingSettings(account *Account) openAIPacingSettings {
	var cfg config.OpenAIPacingConfig
	if s != nil && s.settingService != nil && s.settingService.cfg != nil {
		cfg = s.settingService.cfg.Gateway.OpenAIPacing
	}
	settings := openAIPacingSettings{
		Enabled:       cfg.Enabled,
		MinInterval:   time.Duration(cfg.MinIntervalMs) * time.Millisecond,
		JitterPercent: cfg.JitterPercent,
		MaxConcurrent: cfg.MaxConcurrent,
		MaxRPM:        cfg.MaxRPM,
		MaxDaily:      cfg.MaxDailyRequests,
		MaxWait:       time.Duration(cfg.MaxWaitMs) * time.Millisecond,
	}
	if account != nil && account.Extra != nil {
		if v, ok := account.Extra[openAIPacingEnabledExtraKey].(bool); ok {
			settings.Enabled = v
		}
		if v, ok := antigravityExtraInt(account, openAIPacingMinIntervalExtraKey); ok {
			settings.MinInterval = time.Duration(v) * time.Millisecond
		}
		if v, ok := antigravityExtraInt(account, openAIPacingJitterExtraKey); ok {
			settings.JitterPercent = v
		}
		if v, ok := antigravityExtraInt(account, openAIPacingMaxConcurrentKey); ok {
			settings.MaxConcurrent = v
		}
		if v, ok := antigravityExtraInt(account, openAIPacingMaxRPMExtraKey); ok {
			settings.MaxRPM = v
		}
		if v, ok := antigravityExtraInt(account, openAIPacingMaxDailyExtraKey); ok {
			settings.MaxDaily = v
		}
		if v, ok := antigravityExtraInt(account, openAIPacingMaxWaitExtraKey); ok {
			settings.MaxWait = time.Duration(v) * time.Millisecond
		}
	}
	if settings.MaxWait <= 0 {
		settings.MaxWait = openAIDefaultPacingMaxWait
	}
	if settings.JitterPercent < 0 {
		settings.JitterPercent = 0
	}
	if settings.JitterPercent > antigravityPacingMaxJitterPercent {
		settings.JitterPercent = antigravityPacingMaxJitterPercent
	}
	if settings.MinInterval < 0 {
		settings.MinInterval = 0
	}
	return settings
}

func (s openAIPacingSettings) minIntervalWithJitter() time.Duration {
	if s.MinInterval <= 0 {
		return 0
	}
	if s.JitterPercent <= 0 {
		return s.MinInterval
	}
	factor := 1 + (rand.Float64()*2-1)*float64(s.JitterPercent)/100
	interval := time.Duration(float64(s.MinInterval) * factor)
	if interval < 0 {
		return 0
	}
	return interval
}

type openAIPacingLimitError struct {
	reason string
}

func (e *openAIPacingLimitError) Error() string {
	switch e.reason {
	case "daily":
		return "openai account daily request limit reached"
	case "rpm":
		return "openai account per-minute request limit reached"
	case "interval":
		return "openai account request pacing interval exceeded wait budget"
	case "concurrency":
		return "openai account concurrency limit reached"
	case "active_hours":
		return "openai account is outside configured active hours"
	default:
		return "openai account request pacing limit reached"
	}
}

// acquireOpenAIPacing 为一次上游请求获取节奏名额；返回的 release 必须在请求结束时调用。
func (s *OpenAIGatewayService) acquireOpenAIPacing(ctx context.Context, account *Account) (func(), error) {
	if account == nil || account.Type != AccountTypeOAuth {
		return func() {}, nil
	}
	settings := s.openAIPacingSettings(account)
	if !settings.Enabled {
		return func() {}, nil
	}
	if !openAIActiveHoursAllows(account, time.Now()) {
		return nil, &openAIPacingLimitError{reason: "active_hours"}
	}

	release := func() {}
	if settings.MaxConcurrent > 0 {
		gateRelease, ok := s.pacingGate.acquire(ctx, account.ID, settings.MaxConcurrent, settings.MaxWait)
		if !ok {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &openAIPacingLimitError{reason: "concurrency"}
		}
		release = gateRelease
		// 跨实例并发租约：Redis 缓存实现了可选接口时，同时限制多实例总并发。
		if concurrencyCache, ok := s.pacingCache.(openAIPacingConcurrencyCache); ok && concurrencyCache != nil {
			token := newOpenAIPacingLeaseToken()
			deadline := time.Now().Add(settings.MaxWait)
			for {
				acquired, err := concurrencyCache.AcquireOpenAIPacingConcurrency(ctx, account.ID, token, settings.MaxConcurrent, openAIPacingConcurrencyLeaseTTL)
				if err != nil {
					logger.LegacyPrintf("service.openai_gateway", "[openai-pacing] concurrency_lease_failed account=%d error=%v", account.ID, err)
					break
				}
				if acquired {
					prevRelease := release
					release = func() {
						relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
						_ = concurrencyCache.ReleaseOpenAIPacingConcurrency(relCtx, account.ID, token)
						cancel()
						prevRelease()
					}
					break
				}
				if time.Now().After(deadline) {
					release()
					return nil, &openAIPacingLimitError{reason: "concurrency"}
				}
				timer := time.NewTimer(openAIPacingConcurrencyPoll)
				select {
				case <-ctx.Done():
					timer.Stop()
					release()
					return nil, ctx.Err()
				case <-timer.C:
				}
			}
		}
	}

	if s.pacingCache == nil || (settings.MinInterval <= 0 && settings.MaxRPM <= 0 && settings.MaxDaily <= 0) {
		return release, nil
	}

	deadline := time.Now().Add(settings.MaxWait)
	for {
		now := time.Now()
		interval := settings.minIntervalWithJitter()
		reservation, err := s.pacingCache.ReserveAntigravityRequest(ctx, account.ID, now, now.UTC().Format("2006-01-02"), AntigravityPacingLimits{
			MinInterval: interval,
			MaxRPM:      settings.MaxRPM,
			MaxDaily:    settings.MaxDaily,
		})
		if err != nil {
			// 缓存不可用时 fail-open，避免 Redis 故障阻断正常转发
			logger.LegacyPrintf("service.openai_gateway", "[openai-pacing] reserve_failed account=%d error=%v", account.ID, err)
			return release, nil
		}
		if reservation.Allowed {
			return release, nil
		}
		switch reservation.Reason {
		case "interval":
			wait := reservation.RetryAfter
			if wait <= 0 {
				wait = interval
			}
			wait += time.Duration(rand.IntN(openAIPacingRetryJitterMaxMilli+1)) * time.Millisecond
			if time.Now().Add(wait).After(deadline) {
				release()
				return nil, &openAIPacingLimitError{reason: "interval"}
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				release()
				return nil, ctx.Err()
			case <-timer.C:
			}
		case "rpm":
			release()
			return nil, &openAIPacingLimitError{reason: "rpm"}
		case "daily":
			release()
			return nil, &openAIPacingLimitError{reason: "daily"}
		default:
			release()
			return nil, &openAIPacingLimitError{reason: reservation.Reason}
		}
	}
}

var openAIAnomalyKeywords = []string{
	"captcha",
	"recaptcha",
	"unusual traffic",
	"verify you are human",
	"verify you're human",
	"human verification",
	"suspicious activity",
	"automated requests",
	"automated queries",
	"challenge required",
	"challenge_required",
	"risk control",
	"account_deactivated",
	"account deactivated",
	"account_suspended",
	"account suspended",
	"account_disabled",
	"account has been disabled",
	"account has been deactivated",
	"account has been suspended",
	"usage_limit_reached",
}

var openAIAnomalyCodes = map[string]bool{
	"account_deactivated":        true,
	"account_suspended":          true,
	"account_disabled":           true,
	"deactivated":                true,
	"usage_limit_reached":        true,
	"billing_hard_limit_reached": true,
}

func detectOpenAIAnomaly(statusCode int, header http.Header, body []byte) (bool, string) {
	if statusCode != http.StatusForbidden && statusCode != http.StatusTooManyRequests {
		return false, ""
	}
	if header != nil && strings.Contains(strings.ToLower(header.Get("Content-Type")), "text/html") {
		return true, "html_challenge"
	}
	lower := strings.ToLower(strings.TrimSpace(string(body)))
	if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
		return true, "html_challenge"
	}
	if gjson.ValidBytes(body) {
		for _, path := range []string{"error.code", "error.type", "code"} {
			code := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, path).String()))
			if code != "" && openAIAnomalyCodes[code] {
				return true, code
			}
		}
	}
	for _, keyword := range openAIAnomalyKeywords {
		if strings.Contains(lower, keyword) {
			return true, keyword
		}
	}
	return false, ""
}

// detectOpenAIAnomalyFromMessage 供 WebSocket error 事件等没有 HTTP 状态码的路径使用。
func detectOpenAIAnomalyFromMessage(code, errType, message string) (bool, string) {
	for _, candidate := range []string{code, errType} {
		lower := strings.ToLower(strings.TrimSpace(candidate))
		if lower != "" && openAIAnomalyCodes[lower] {
			return true, lower
		}
	}
	lower := strings.ToLower(strings.TrimSpace(message))
	if lower == "" {
		return false, ""
	}
	if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
		return true, "html_challenge"
	}
	for _, keyword := range openAIAnomalyKeywords {
		if strings.Contains(lower, keyword) {
			return true, keyword
		}
	}
	return false, ""
}

// parseOpenAIRetryAfter 解析 Retry-After（秒数或 HTTP 日期），无效时返回 0。
func parseOpenAIRetryAfter(header http.Header) time.Duration {
	if header == nil {
		return 0
	}
	raw := strings.TrimSpace(header.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(raw); err == nil {
		if seconds > 0 {
			return time.Duration(seconds) * time.Second
		}
		return 0
	}
	if t, err := http.ParseTime(raw); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

func (s *OpenAIGatewayService) handleOpenAIAnomaly(ctx context.Context, account *Account, statusCode int, reason string) {
	s.handleOpenAIAnomalyWithRetryAfter(ctx, account, statusCode, reason, 0)
}

func (s *OpenAIGatewayService) handleOpenAIAnomalyWithRetryAfter(ctx context.Context, account *Account, statusCode int, reason string, retryAfter time.Duration) {
	if account == nil || account.Type != AccountTypeOAuth {
		return
	}
	count := int64(1)
	if s.pacingCache != nil {
		if c, err := s.pacingCache.IncrementAntigravityAnomaly(ctx, account.ID); err != nil {
			logger.LegacyPrintf("service.openai_gateway", "[openai-pacing] anomaly_counter_failed account=%d error=%v", account.ID, err)
		} else if c > 0 {
			count = c
		}
	}
	cooldown := antigravityAnomalyCooldown(count)
	if retryAfter > cooldown {
		cooldown = retryAfter
	}
	if maxCooldown := 24 * time.Hour; cooldown > maxCooldown {
		cooldown = maxCooldown
	}
	until := time.Now().Add(cooldown)
	msg := fmt.Sprintf("openai anomaly (%s, status=%d) x%d (auto pause %v)", reason, statusCode, count, cooldown)
	if s.accountRepo != nil {
		if err := s.accountRepo.SetTempUnschedulable(ctx, account.ID, until, msg); err != nil {
			logger.LegacyPrintf("service.openai_gateway", "[openai-pacing] anomaly_temp_unschedule_failed account=%d error=%v", account.ID, err)
		}
	}
	logger.LegacyPrintf("service.openai_gateway", "[openai-pacing] anomaly_detected account=%d status=%d reason=%s count=%d pause=%v retry_after=%v", account.ID, statusCode, reason, count, cooldown, retryAfter)
}

func (s *OpenAIGatewayService) resetOpenAIAnomaly(ctx context.Context, accountID int64) {
	if s.pacingCache == nil {
		return
	}
	if err := s.pacingCache.ResetAntigravityAnomaly(ctx, accountID); err != nil {
		logger.LegacyPrintf("service.openai_gateway", "[openai-pacing] anomaly_counter_reset_failed account=%d error=%v", accountID, err)
	}
}

// openAIActiveHoursAllows 检查账号 extra 中可选的活跃时段
// （openai_active_hours_start / openai_active_hours_end，HH:MM；
// openai_active_hours_timezone 默认使用进程本地时区）。未配置时始终允许；
// 支持跨午夜时段（如 22:00-06:00）。
func openAIActiveHoursAllows(account *Account, now time.Time) bool {
	if account == nil || account.Extra == nil {
		return true
	}
	startRaw, _ := account.Extra[openAIPacingActiveStartExtraKey].(string)
	endRaw, _ := account.Extra[openAIPacingActiveEndExtraKey].(string)
	startRaw = strings.TrimSpace(startRaw)
	endRaw = strings.TrimSpace(endRaw)
	if startRaw == "" || endRaw == "" {
		return true
	}
	startMin, ok := parseOpenAIHHMM(startRaw)
	if !ok {
		return true
	}
	endMin, ok := parseOpenAIHHMM(endRaw)
	if !ok {
		return true
	}
	loc := time.Local
	if tz, _ := account.Extra[openAIPacingActiveTimezoneKey].(string); strings.TrimSpace(tz) != "" {
		if parsed, err := time.LoadLocation(strings.TrimSpace(tz)); err == nil {
			loc = parsed
		}
	}
	local := now.In(loc)
	current := local.Hour()*60 + local.Minute()
	if startMin <= endMin {
		return current >= startMin && current < endMin
	}
	return current >= startMin || current < endMin
}

func parseOpenAIHHMM(raw string) (int, bool) {
	parts := strings.SplitN(strings.TrimSpace(raw), ":", 2)
	if len(parts) != 2 {
		return 0, false
	}
	hour, err := strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 24 {
		return 0, false
	}
	minute, err := strconv.Atoi(parts[1])
	if err != nil || minute < 0 || minute > 59 {
		return 0, false
	}
	if hour == 24 && minute != 0 {
		return 0, false
	}
	return hour*60 + minute, true
}
