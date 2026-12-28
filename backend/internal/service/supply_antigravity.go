package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// supplyAntigravityBaseURL identifies the catalog and sealed Google grant.
// Gemini 4 generation uses Google's public Antigravity Hub endpoint.
const supplyAntigravityBaseURL = "https://cloudcode-pa.googleapis.com"

var (
	errSupplyAntigravityRateLimited = infraerrors.TooManyRequests("SUPPLY_ANTIGRAVITY_RATE_LIMITED", "Antigravity 授权成功，但 Google 限流或可用额度不足（429）。请稍后重试，或选择其他已勾选的模型检测")
	errSupplyAntigravityForbidden   = infraerrors.BadRequest("SUPPLY_ANTIGRAVITY_MODEL_FORBIDDEN", "Antigravity 授权成功，但上游拒绝模型检测（403），请检查账号和模型访问权限")
	supplyAntigravityRefreshToken   = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{8,}$`)
	errSupplyAntigravityNotReady    = infraerrors.ServiceUnavailable("SUPPLY_ANTIGRAVITY_UNAVAILABLE", "本站暂未启用 Antigravity 授权，请联系管理员")
	errSupplyAntigravityCode        = infraerrors.BadRequest("SUPPLY_ANTIGRAVITY_AUTH_CODE", "这看起来是 Google 一次性授权码，请在原授权页面完成授权或填写 Antigravity 的 Refresh Token")
	errSupplyAntigravityInvalid     = infraerrors.BadRequest("SUPPLY_ANTIGRAVITY_FAILED", "Refresh Token 无效或已失效，请重新获取后重试")
)

// OAuth and manual imports share encrypted, owner-bound grants. Only a
// single-use reference goes to the browser, never the exchanged tokens.
type supplyAntigravity struct {
	store    SupplyOAuthStore
	vault    *SupplyVault
	exchange func(ctx context.Context, code, verifier, proxyURL string) (*AntigravityTokenInfo, error)
	validate func(ctx context.Context, refreshToken, proxyURL string) (*AntigravityTokenInfo, error)
}

func newSupplyAntigravity(oauth *AntigravityOAuthService, store SupplyOAuthStore, vault *SupplyVault) *supplyAntigravity {
	if oauth == nil || store == nil || vault == nil || vault.Encryptor == nil || !antigravity.Configured() {
		return nil
	}
	return &supplyAntigravity{
		store: store, vault: vault,
		exchange: oauth.exchangeCodeViaProxy,
		validate: func(ctx context.Context, refreshToken, proxyURL string) (*AntigravityTokenInfo, error) {
			return oauth.validateRefreshTokenViaProxy(ctx, refreshToken, proxyURL, nil, true)
		},
	}
}

type supplyAntigravityGrant struct {
	GrantID   string    `json:"grant_id"`
	Project   string    `json:"project_id,omitempty"`
	Email     string    `json:"email,omitempty"`
	PlanType  string    `json:"plan_type,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (a *supplyAntigravity) ticketKey(userID int64, stage, id string) string {
	return fmt.Sprintf("supply:antigravity:v1:%d:%s:%x", userID, stage, sha256.Sum256([]byte("antigravity\n"+id)))
}

func (a *supplyAntigravity) save(ctx context.Context, userID int64, stage, id string, t supplyOAuthTicket, ttl time.Duration) (time.Time, error) {
	t.Binding = a.ticketKey(userID, stage, id)
	t.ExpiresAt = time.Now().Add(ttl)
	data, err := json.Marshal(t)
	if err != nil {
		return time.Time{}, errSupplyOAuthStore
	}
	encrypted, err := a.vault.Encryptor.Encrypt(string(data))
	if err != nil {
		return time.Time{}, errSupplyOAuthStore
	}
	if ok, err := a.store.CreateTicket(ctx, t.Binding, encrypted, ttl); err != nil || !ok {
		return time.Time{}, errSupplyOAuthStore
	}
	return t.ExpiresAt, nil
}

func (a *supplyAntigravity) read(ctx context.Context, userID int64, stage, id string, consume bool) (*supplyOAuthTicket, error) {
	if a == nil {
		return nil, errSupplyAntigravityNotReady
	}
	if userID <= 0 || !supplyOAuthID.MatchString(id) {
		return nil, errSupplyOAuthExpired
	}
	key := a.ticketKey(userID, stage, id)
	blob, err := a.store.ReadTicket(ctx, key, consume)
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	if blob == "" {
		return nil, errSupplyOAuthExpired
	}
	plain, err := a.vault.Encryptor.Decrypt(blob)
	var t supplyOAuthTicket
	if err != nil || json.Unmarshal([]byte(plain), &t) != nil || t.Binding != key || !time.Now().Before(t.ExpiresAt) ||
		t.Tokens.OAuthType != "antigravity" {
		return nil, errSupplyOAuthExpired
	}
	return &t, nil
}

// StartAntigravityGrant validates a pasted Antigravity refresh token and stores
// the resulting tokens in an encrypted, single-use grant reference.
func (s *SupplierService) StartAntigravityGrant(ctx context.Context, userID int64, channel, refreshToken string, consent bool, option SupplyAntigravityProxy) (*supplyAntigravityGrant, error) {
	a := s.antigravity
	if a == nil {
		return nil, errSupplyAntigravityNotReady
	}
	channel = strings.TrimSpace(channel)
	if userID < 1 || !consent || channel == "" {
		return nil, supplierAccountInvalid("请确认账号授权范围")
	}
	refreshToken = strings.TrimSpace(refreshToken)
	if strings.HasPrefix(refreshToken, "4/") || strings.HasPrefix(strings.ToLower(refreshToken), "4%2f") || strings.Contains(refreshToken, "?code=") || strings.Contains(refreshToken, "&code=") {
		return nil, errSupplyAntigravityCode
	}
	if len(refreshToken) > 4096 || !supplyAntigravityRefreshToken.MatchString(refreshToken) {
		return nil, errSupplyAntigravityInvalid
	}
	if err := s.checkAntigravityOffer(ctx, channel); err != nil {
		return nil, err
	}
	binding, proxy, err := s.startAntigravityProxy(ctx, userID, option, refreshToken)
	if err != nil {
		return nil, err
	}
	tokenInfo, err := a.validate(ctx, refreshToken, proxy.URL())
	if err != nil || tokenInfo == nil || strings.TrimSpace(tokenInfo.AccessToken) == "" {
		// Preserve the safe category but never expose provider responses or proxy details.
		safe := infraerrors.ServiceUnavailable("ANTIGRAVITY_UPSTREAM_ERROR", "上游授权服务暂时不可用，请稍后重试")
		switch infraerrors.Reason(err) {
		case "ANTIGRAVITY_INVALID_RT":
			safe = errSupplyAntigravityInvalid
		case "ANTIGRAVITY_OAUTH_CONFIG":
			safe = infraerrors.ServiceUnavailable("ANTIGRAVITY_OAUTH_CONFIG", "Antigravity 授权配置不可用，请联系管理员")
		case "ANTIGRAVITY_CONNECTION_FAILED":
			safe = infraerrors.ServiceUnavailable("ANTIGRAVITY_CONNECTION_FAILED", "无法连接授权服务，请检查代理或网络")
		}
		slog.WarnContext(ctx, "Antigravity 供货授权未通过", "reason", infraerrors.Reason(safe), "proxy_mode", binding.Mode)
		return nil, safe
	}
	refresh := strings.TrimSpace(tokenInfo.RefreshToken)
	if refresh == "" {
		refresh = refreshToken
	}
	return a.issueGrant(ctx, userID, channel, binding, tokenInfo, refresh)
}

func (s *SupplierService) checkAntigravityOffer(ctx context.Context, channel string) error {
	market, err := s.SupplyMarket(ctx)
	if err != nil {
		return err
	}
	for _, q := range market.Offers {
		if q.Auth == "refresh_token" && q.Channel == channel && q.Mode == SupplyModeSubscription && q.Platform == PlatformAntigravity {
			return nil
		}
	}
	return ErrSupplyQuoteUnavailable
}

// StartSupplyAntigravity keeps the verifier on the server, isolated from admin sessions.
func (s *SupplierService) StartSupplyAntigravity(ctx context.Context, userID int64, channel string, consent bool) (*SupplyOAuthStart, error) {
	a := s.antigravity
	if a == nil || a.exchange == nil {
		return nil, errSupplyAntigravityNotReady
	}
	channel = strings.TrimSpace(channel)
	if userID < 1 || !consent || channel == "" {
		return nil, supplierAccountInvalid("请确认账号授权范围")
	}
	if err := s.checkAntigravityOffer(ctx, channel); err != nil {
		return nil, err
	}
	state, err := antigravity.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	verifier, err := antigravity.GenerateCodeVerifier()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	ticket := supplyOAuthTicket{
		Channel: channel, Verifier: verifier,
		Tokens: supplyOAuthTokens{OAuthType: PlatformAntigravity, ClientID: antigravity.ClientID},
	}
	if _, err := a.save(ctx, userID, "state", state, ticket, supplyOAuthStateTTL); err != nil {
		return nil, err
	}
	link := antigravity.BuildAuthorizationURL(state, antigravity.GenerateCodeChallenge(verifier))
	return &SupplyOAuthStart{URL: link, State: state}, nil
}

func (s *SupplierService) CompleteSupplyAntigravity(ctx context.Context, userID int64, state, code string, option SupplyAntigravityProxy) (*supplyAntigravityGrant, error) {
	a := s.antigravity
	if a == nil || a.exchange == nil {
		return nil, errSupplyAntigravityNotReady
	}
	code = strings.TrimSpace(code)
	if code == "" || len(code) > 4096 || strings.ContainsAny(code, " \t\r\n") {
		return nil, errSupplyOAuthExchange
	}
	ticket, err := a.read(ctx, userID, "state", state, true)
	if err != nil {
		return nil, err
	}
	if ticket.Verifier == "" || ticket.Tokens.ClientID != antigravity.ClientID {
		return nil, errSupplyOAuthExpired
	}
	if err := s.checkAntigravityOffer(ctx, ticket.Channel); err != nil {
		return nil, err
	}
	// A new Google authorization has no previous RT to reuse on renewal.
	binding, proxy, err := s.startAntigravityProxy(ctx, userID, option, "")
	if err != nil {
		return nil, err
	}
	info, err := a.exchange(ctx, code, ticket.Verifier, proxy.URL())
	if err != nil {
		// Google's raw error can include credentials. A failed code is not an invalid pasted RT.
		safe := antigravityValidationError(err)
		if infraerrors.Reason(safe) == "ANTIGRAVITY_INVALID_RT" {
			return nil, errSupplyOAuthExchange
		}
		return nil, safe
	}
	if info == nil || strings.TrimSpace(info.AccessToken) == "" || strings.TrimSpace(info.RefreshToken) == "" {
		return nil, errSupplyOAuthExchange
	}
	return a.issueGrant(ctx, userID, ticket.Channel, binding, info, strings.TrimSpace(info.RefreshToken))
}

func (a *supplyAntigravity) issueGrant(ctx context.Context, userID int64, channel string, binding *antigravityProxyBinding, tokenInfo *AntigravityTokenInfo, refresh string) (*supplyAntigravityGrant, error) {
	id, err := antigravity.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	seed := tokenInfo.FingerprintSeed
	if seed <= 0 {
		seed = antigravitySeedFromRefreshToken(refresh)
	}
	tokens := supplyOAuthTokens{
		OAuthType:       "antigravity",
		Access:          tokenInfo.AccessToken,
		Refresh:         refresh,
		ExpiresAt:       tokenInfo.ExpiresAt,
		Project:         strings.TrimSpace(tokenInfo.ProjectID),
		Email:           strings.TrimSpace(tokenInfo.Email),
		PlanType:        strings.TrimSpace(tokenInfo.PlanType),
		TokenType:       strings.TrimSpace(tokenInfo.TokenType),
		PrivacyMode:     strings.TrimSpace(tokenInfo.PrivacyMode),
		FingerprintSeed: strconv.FormatInt(seed, 10),
	}
	ttl := min(supplyOAuthGrantTTL, time.Until(time.Unix(tokens.ExpiresAt-60, 0)))
	if ttl <= 0 {
		return nil, errSupplyOAuthExpired
	}
	until, err := a.save(ctx, userID, "grant", id, supplyOAuthTicket{Channel: channel, Tokens: tokens, AntigravityProxy: binding}, ttl)
	if err != nil {
		return nil, err
	}
	return &supplyAntigravityGrant{
		GrantID: id, Project: tokens.Project, Email: tokens.Email, PlanType: tokens.PlanType, ExpiresAt: until,
	}, nil
}

func (s *SupplierService) cancelAntigravityGrant(ctx context.Context, userID int64, id string) error {
	if s.antigravity == nil {
		return nil
	}
	_, err := s.antigravity.read(ctx, userID, "grant", id, true)
	if errors.Is(err, errSupplyOAuthExpired) {
		return nil
	}
	return err
}
