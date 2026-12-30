package service

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// Antigravity 请求节奏与异常熔断
//
// 请求节奏：按账号限制两次上游请求之间的拟人化间隔（带随机抖动）、同时进行中的请求数、
// 每分钟请求数与每日请求数。超过限制时优先等待，等待超出预算或达到分钟/日上限则返回
// 切换账号信号，由上层调度器换用其他账号。
//
// 异常熔断：上游返回 403/429 且命中验证码、异常流量、HTML 挑战页等风控特征时，
// 递增账号异常计数并按阶梯时长临时停用账号（15m → 1h → 6h → 24h），成功响应后清零。

// AntigravityPacingLimits 描述一次请求节奏校验的限制参数。
type AntigravityPacingLimits struct {
	MinInterval time.Duration
	MaxRPM      int
	MaxDaily    int
}

// AntigravityPacingReservation 是 Redis 原子预占结果。
type AntigravityPacingReservation struct {
	Allowed    bool
	RetryAfter time.Duration
	Reason     string // interval / rpm / daily
}

// AntigravityPacingCache Antigravity 请求节奏与异常计数的跨实例缓存。
type AntigravityPacingCache interface {
	// ReserveAntigravityRequest 原子校验节奏限制并预占一次请求。
	ReserveAntigravityRequest(ctx context.Context, accountID int64, now time.Time, dayKey string, limits AntigravityPacingLimits) (AntigravityPacingReservation, error)
	// IncrementAntigravityAnomaly 递增账号连续异常计数并返回当前值。
	IncrementAntigravityAnomaly(ctx context.Context, accountID int64) (int64, error)
	// ResetAntigravityAnomaly 清零账号异常计数（成功响应时调用）。
	ResetAntigravityAnomaly(ctx context.Context, accountID int64) error
}

const (
	antigravityPacingEnabledExtraKey     = "antigravity_pacing_enabled"
	antigravityMinIntervalExtraKey       = "antigravity_min_interval_ms"
	antigravityJitterPercentExtraKey     = "antigravity_jitter_percent"
	antigravityMaxConcurrentExtraKey     = "antigravity_max_concurrent"
	antigravityMaxRPMExtraKey            = "antigravity_max_rpm"
	antigravityMaxDailyExtraKey          = "antigravity_max_daily_requests"
	antigravityMaxWaitExtraKey           = "antigravity_max_wait_ms"
	antigravityDefaultPacingMaxWait      = 10 * time.Second
	antigravityPacingMaxJitterPercent    = 90
	antigravityPacingRetryJitterMaxMilli = 80
)

// antigravityPacingSettings 是解析后的账号级节奏配置。
type antigravityPacingSettings struct {
	Enabled       bool
	MinInterval   time.Duration
	JitterPercent int
	MaxConcurrent int
	MaxRPM        int
	MaxDaily      int
	MaxWait       time.Duration
}

// antigravityPacingSettings 解析全局配置，并允许账号 Extra 覆盖。
func (s *AntigravityGatewayService) antigravityPacingSettings(account *Account) antigravityPacingSettings {
	var cfg config.AntigravityPacingConfig
	if s != nil && s.settingService != nil && s.settingService.cfg != nil {
		cfg = s.settingService.cfg.Gateway.AntigravityPacing
	}
	settings := antigravityPacingSettings{
		Enabled:       cfg.Enabled,
		MinInterval:   time.Duration(cfg.MinIntervalMs) * time.Millisecond,
		JitterPercent: cfg.JitterPercent,
		MaxConcurrent: cfg.MaxConcurrent,
		MaxRPM:        cfg.MaxRPM,
		MaxDaily:      cfg.MaxDailyRequests,
		MaxWait:       time.Duration(cfg.MaxWaitMs) * time.Millisecond,
	}
	if account != nil && account.Extra != nil {
		if v, ok := account.Extra[antigravityPacingEnabledExtraKey].(bool); ok {
			settings.Enabled = v
		}
		if v, ok := antigravityExtraInt(account, antigravityMinIntervalExtraKey); ok {
			settings.MinInterval = time.Duration(v) * time.Millisecond
		}
		if v, ok := antigravityExtraInt(account, antigravityJitterPercentExtraKey); ok {
			settings.JitterPercent = v
		}
		if v, ok := antigravityExtraInt(account, antigravityMaxConcurrentExtraKey); ok {
			settings.MaxConcurrent = v
		}
		if v, ok := antigravityExtraInt(account, antigravityMaxRPMExtraKey); ok {
			settings.MaxRPM = v
		}
		if v, ok := antigravityExtraInt(account, antigravityMaxDailyExtraKey); ok {
			settings.MaxDaily = v
		}
		if v, ok := antigravityExtraInt(account, antigravityMaxWaitExtraKey); ok {
			settings.MaxWait = time.Duration(v) * time.Millisecond
		}
	}
	if settings.MaxWait <= 0 {
		settings.MaxWait = antigravityDefaultPacingMaxWait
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

func antigravityExtraInt(account *Account, key string) (int, bool) {
	if account == nil || account.Extra == nil {
		return 0, false
	}
	v, ok := account.Extra[key]
	if !ok {
		return 0, false
	}
	return int(parseExtraFloat64(v)), true
}

// minIntervalWithJitter 返回带随机抖动的本次请求间隔。
func (s antigravityPacingSettings) minIntervalWithJitter() time.Duration {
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

// antigravityPacingGate 进程内账号并发闸门。
type antigravityPacingGate struct {
	mu       sync.Mutex
	inFlight map[int64]int
	waiters  map[int64]chan struct{}
}

// acquire 在 wait 时间内等待账号并发名额；返回的 release 必须在请求结束时调用。
func (g *antigravityPacingGate) acquire(ctx context.Context, accountID int64, max int, wait time.Duration) (func(), bool) {
	if max <= 0 {
		return func() {}, true
	}
	deadline := time.Now().Add(wait)
	for {
		g.mu.Lock()
		if g.inFlight == nil {
			g.inFlight = make(map[int64]int)
		}
		if g.inFlight[accountID] < max {
			g.inFlight[accountID]++
			g.mu.Unlock()
			return func() { g.release(accountID) }, true
		}
		if g.waiters == nil {
			g.waiters = make(map[int64]chan struct{})
		}
		ch := g.waiters[accountID]
		if ch == nil {
			ch = make(chan struct{})
			g.waiters[accountID] = ch
		}
		g.mu.Unlock()

		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, false
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, false
		case <-ch:
			timer.Stop()
		case <-timer.C:
			return nil, false
		}
	}
}

func (g *antigravityPacingGate) release(accountID int64) {
	g.mu.Lock()
	if g.inFlight[accountID] > 0 {
		g.inFlight[accountID]--
	}
	if ch := g.waiters[accountID]; ch != nil {
		close(ch)
		delete(g.waiters, accountID)
	}
	g.mu.Unlock()
}

// antigravityPacingLimitError 表示账号触发了请求节奏限制。
type antigravityPacingLimitError struct {
	reason string
}

func (e *antigravityPacingLimitError) Error() string {
	switch e.reason {
	case "daily":
		return "antigravity account daily request limit reached"
	case "rpm":
		return "antigravity account per-minute request limit reached"
	case "interval":
		return "antigravity account request pacing interval exceeded wait budget"
	case "concurrency":
		return "antigravity account concurrency limit reached"
	default:
		return "antigravity account request pacing limit reached"
	}
}

// acquireAntigravityPacing 为一次上游请求获取节奏名额；返回的 release 必须在请求结束时调用。
// 返回 *antigravityPacingLimitError 时调用方应切换账号；context 取消时返回 context 错误。
func (s *AntigravityGatewayService) acquireAntigravityPacing(ctx context.Context, account *Account) (func(), error) {
	if account == nil || account.supplyPreflight != nil {
		return func() {}, nil
	}
	settings := s.antigravityPacingSettings(account)
	if !settings.Enabled {
		return func() {}, nil
	}

	release := func() {}
	if settings.MaxConcurrent > 0 {
		gateRelease, ok := s.pacingGate.acquire(ctx, account.ID, settings.MaxConcurrent, settings.MaxWait)
		if !ok {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &antigravityPacingLimitError{reason: "concurrency"}
		}
		release = gateRelease
	}

	if s.pacingCache == nil || (settings.MinInterval <= 0 && settings.MaxRPM <= 0 && settings.MaxDaily <= 0) {
		return release, nil
	}

	loc := s.AntigravityTimezone(ctx, account)
	deadline := time.Now().Add(settings.MaxWait)
	for {
		now := time.Now()
		interval := settings.minIntervalWithJitter()
		reservation, err := s.pacingCache.ReserveAntigravityRequest(ctx, account.ID, now, now.In(loc).Format("2006-01-02"), AntigravityPacingLimits{
			MinInterval: interval,
			MaxRPM:      settings.MaxRPM,
			MaxDaily:    settings.MaxDaily,
		})
		if err != nil {
			// 缓存不可用时 fail-open，避免 Redis 故障阻断正常转发
			logger.LegacyPrintf("service.antigravity_gateway", "[antigravity-pacing] reserve_failed account=%d error=%v", account.ID, err)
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
			wait += time.Duration(rand.IntN(antigravityPacingRetryJitterMaxMilli+1)) * time.Millisecond
			if time.Now().Add(wait).After(deadline) {
				release()
				return nil, &antigravityPacingLimitError{reason: "interval"}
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
			return nil, &antigravityPacingLimitError{reason: "rpm"}
		case "daily":
			release()
			s.tempUnscheduleAntigravityDailyLimit(ctx, account, loc, settings.MaxDaily)
			return nil, &antigravityPacingLimitError{reason: "daily"}
		default:
			release()
			return nil, &antigravityPacingLimitError{reason: reservation.Reason}
		}
	}
}

// tempUnscheduleAntigravityDailyLimit 在日请求上限触发后把账号临时停用到账号时区的次日零点。
func (s *AntigravityGatewayService) tempUnscheduleAntigravityDailyLimit(ctx context.Context, account *Account, loc *time.Location, limit int) {
	if s.accountRepo == nil || account == nil {
		return
	}
	now := time.Now().In(loc)
	until := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
	reason := fmt.Sprintf("antigravity daily request limit reached (%d/day)", limit)
	if err := s.accountRepo.SetTempUnschedulable(ctx, account.ID, until, reason); err != nil {
		logger.LegacyPrintf("service.antigravity_gateway", "[antigravity-pacing] daily_limit_temp_unschedule_failed account=%d error=%v", account.ID, err)
		return
	}
	logger.LegacyPrintf("service.antigravity_gateway", "[antigravity-pacing] daily_limit_temp_unscheduled account=%d until=%s reason=%q", account.ID, until.Format(time.RFC3339), reason)
}

// antigravityAnomalyKeywords 是上游风控/验证码响应的特征关键词（小写匹配）。
var antigravityAnomalyKeywords = []string{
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
}

// antigravityAnomalyCooldowns 异常熔断的阶梯停用时长：第 1 次 15 分钟，之后依次递增，最高 24 小时。
var antigravityAnomalyCooldowns = []time.Duration{
	15 * time.Minute,
	1 * time.Hour,
	6 * time.Hour,
	24 * time.Hour,
}

// detectAntigravityAnomaly 判断上游响应是否为风控/验证码类异常响应。
func detectAntigravityAnomaly(statusCode int, header http.Header, body []byte) (bool, string) {
	if statusCode != http.StatusForbidden && statusCode != http.StatusTooManyRequests {
		return false, ""
	}
	if isAntigravityHTMLChallenge(header) {
		return true, "html_challenge"
	}
	lower := strings.ToLower(strings.TrimSpace(string(body)))
	if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
		return true, "html_challenge"
	}
	for _, keyword := range antigravityAnomalyKeywords {
		if strings.Contains(lower, keyword) {
			return true, keyword
		}
	}
	return false, ""
}

// isAntigravityHTMLChallenge 判断响应是否为 HTML 挑战页（Google 风控页通常返回 text/html）。
func isAntigravityHTMLChallenge(header http.Header) bool {
	return strings.Contains(strings.ToLower(header.Get("Content-Type")), "text/html")
}

func antigravityAnomalyCooldown(count int64) time.Duration {
	if count < 1 {
		count = 1
	}
	idx := int(count - 1)
	if idx >= len(antigravityAnomalyCooldowns) {
		idx = len(antigravityAnomalyCooldowns) - 1
	}
	return antigravityAnomalyCooldowns[idx]
}

// handleAntigravityAnomaly 记录一次风控异常并按阶梯时长临时停用账号。
func (s *AntigravityGatewayService) handleAntigravityAnomaly(ctx context.Context, prefix string, account *Account, statusCode int, reason string) {
	if account == nil {
		return
	}
	count := int64(1)
	if s.pacingCache != nil {
		if c, err := s.pacingCache.IncrementAntigravityAnomaly(ctx, account.ID); err != nil {
			logger.LegacyPrintf("service.antigravity_gateway", "%s anomaly_counter_failed account=%d error=%v", prefix, account.ID, err)
		} else if c > 0 {
			count = c
		}
	}
	cooldown := antigravityAnomalyCooldown(count)
	until := time.Now().Add(cooldown)
	msg := fmt.Sprintf("antigravity anomaly (%s, status=%d) x%d (auto pause %v)", reason, statusCode, count, cooldown)
	if s.accountRepo != nil {
		if err := s.accountRepo.SetTempUnschedulable(ctx, account.ID, until, msg); err != nil {
			logger.LegacyPrintf("service.antigravity_gateway", "%s anomaly_temp_unschedule_failed account=%d error=%v", prefix, account.ID, err)
		}
	}
	logger.LegacyPrintf("service.antigravity_gateway", "%s anomaly_detected account=%d status=%d reason=%s count=%d pause=%v", prefix, account.ID, statusCode, reason, count, cooldown)
}

// resetAntigravityAnomaly 在成功响应时清零异常计数。
func (s *AntigravityGatewayService) resetAntigravityAnomaly(ctx context.Context, prefix string, accountID int64) {
	if s.pacingCache == nil {
		return
	}
	if err := s.pacingCache.ResetAntigravityAnomaly(ctx, accountID); err != nil {
		logger.LegacyPrintf("service.antigravity_gateway", "%s anomaly_counter_reset_failed account=%d error=%v", prefix, accountID, err)
	}
}
