package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type AntigravityOAuthService struct {
	sessionStore *antigravity.SessionStore
	proxyRepo    ProxyRepository
	proxyPool    *SystemProxyPool
}

func NewAntigravityOAuthService(proxyRepo ProxyRepository) *AntigravityOAuthService {
	return &AntigravityOAuthService{
		sessionStore: antigravity.NewSessionStore(),
		proxyRepo:    proxyRepo,
		proxyPool:    NewSystemProxyPool(proxyRepo, nil),
	}
}

// AntigravityAuthURLResult is the result of generating an authorization URL
type AntigravityAuthURLResult struct {
	AuthURL   string `json:"auth_url"`
	SessionID string `json:"session_id"`
	State     string `json:"state"`
	ProxyID   *int64 `json:"proxy_id,omitempty"`
}

// GenerateAuthURL 生成 Google OAuth 授权链接
func (s *AntigravityOAuthService) GenerateAuthURL(ctx context.Context, proxyID *int64) (*AntigravityAuthURLResult, error) {
	state, err := antigravity.GenerateState()
	if err != nil {
		return nil, fmt.Errorf("生成 state 失败: %w", err)
	}

	codeVerifier, err := antigravity.GenerateCodeVerifier()
	if err != nil {
		return nil, fmt.Errorf("生成 code_verifier 失败: %w", err)
	}

	sessionID, err := antigravity.GenerateSessionID()
	if err != nil {
		return nil, fmt.Errorf("生成 session_id 失败: %w", err)
	}

	var proxyURL string
	var resolvedProxyID *int64
	if proxyID != nil {
		proxy, err := s.proxyPool.resolveOAuthProxy(ctx, PlatformAntigravity, proxyID)
		if err != nil {
			return nil, err
		}
		if proxy != nil {
			proxyURL = proxy.URL()
			if *proxyID == ProxyIDAuto {
				pid := proxy.ID
				resolvedProxyID = &pid
			}
		}
	}

	session := &antigravity.OAuthSession{
		State:        state,
		CodeVerifier: codeVerifier,
		ProxyURL:     proxyURL,
		CreatedAt:    time.Now(),
	}
	s.sessionStore.Set(sessionID, session)

	codeChallenge := antigravity.GenerateCodeChallenge(codeVerifier)
	authURL := antigravity.BuildAuthorizationURL(state, codeChallenge)

	return &AntigravityAuthURLResult{
		AuthURL:   authURL,
		SessionID: sessionID,
		State:     state,
		ProxyID:   resolvedProxyID,
	}, nil
}

// AntigravityExchangeCodeInput 交换 code 的输入
type AntigravityExchangeCodeInput struct {
	SessionID string
	State     string
	Code      string
	ProxyID   *int64
}

// AntigravityTokenInfo token 信息
type AntigravityTokenInfo struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int64  `json:"expires_in"`
	ExpiresAt        int64  `json:"expires_at"`
	TokenType        string `json:"token_type"`
	Email            string `json:"email,omitempty"`
	ProjectID        string `json:"project_id,omitempty"`
	ProjectIDMissing bool   `json:"-"`
	PlanType         string `json:"-"`
	PrivacyMode      string `json:"-"`
	ProxyID          *int64 `json:"proxy_id,omitempty"`
	// FingerprintSeed carries the stable account fingerprint seed across the
	// authorization flow. It is internal and never returned to clients.
	FingerprintSeed int64 `json:"-"`
}

// ExchangeCode 用 authorization code 交换 token
func (s *AntigravityOAuthService) ExchangeCode(ctx context.Context, input *AntigravityExchangeCodeInput) (*AntigravityTokenInfo, error) {
	session, ok := s.sessionStore.Get(input.SessionID)
	if !ok {
		return nil, fmt.Errorf("session 不存在或已过期")
	}

	if strings.TrimSpace(input.State) == "" || input.State != session.State {
		return nil, fmt.Errorf("state 无效")
	}

	// 确定代理 URL
	proxyURL := session.ProxyURL
	if input.ProxyID != nil && *input.ProxyID != ProxyIDAuto {
		proxy, err := s.proxyPool.resolveOAuthProxy(ctx, PlatformAntigravity, input.ProxyID)
		if err != nil {
			return nil, err
		}
		if proxy != nil {
			proxyURL = proxy.URL()
		} else if *input.ProxyID == ProxyIDClear {
			proxyURL = ""
		}
	}

	info, err := s.exchangeCodeViaProxy(ctx, input.Code, session.CodeVerifier, proxyURL)
	if err == nil {
		s.sessionStore.Delete(input.SessionID)
	}
	return info, err
}

// Both flows exchange a PKCE code only after checking their own session store.
func (s *AntigravityOAuthService) exchangeCodeViaProxy(ctx context.Context, code, verifier, proxyURL string) (*AntigravityTokenInfo, error) {
	seed := antigravitySeedFromAuthCode(code)
	client, err := newAntigravityClient(proxyURL, seed)
	if err != nil {
		return nil, fmt.Errorf("create antigravity client failed: %w", err)
	}

	tokenResp, err := client.ExchangeCode(ctx, code, verifier)
	if err != nil {
		return nil, fmt.Errorf("token 交换失败: %w", err)
	}

	// Once the refresh token is known, switch to its stable seed so later
	// requests match the identity the saved account will use.
	if rt := strings.TrimSpace(tokenResp.RefreshToken); rt != "" {
		if rtSeed := antigravitySeedFromRefreshToken(rt); rtSeed != 0 {
			seed = rtSeed
			if nextClient, clientErr := newAntigravityClient(proxyURL, seed); clientErr == nil {
				client = nextClient
			}
		}
	}

	// 计算过期时间（减去 5 分钟安全窗口）
	expiresAt := time.Now().Unix() + tokenResp.ExpiresIn - 300

	result := &AntigravityTokenInfo{
		AccessToken:     tokenResp.AccessToken,
		RefreshToken:    tokenResp.RefreshToken,
		ExpiresIn:       tokenResp.ExpiresIn,
		ExpiresAt:       expiresAt,
		TokenType:       tokenResp.TokenType,
		FingerprintSeed: seed,
	}

	// 获取用户信息
	userInfo, err := client.GetUserInfo(ctx, tokenResp.AccessToken)
	if err != nil {
		fmt.Println("[AntigravityOAuth] 警告: 获取用户信息失败")
	} else {
		result.Email = userInfo.Email
	}

	// 获取 project_id + plan_type（部分账户类型可能没有），失败时重试
	loadResult, loadErr := s.loadProjectIDWithRetry(ctx, tokenResp.AccessToken, proxyURL, 3, seed)
	if loadErr != nil {
		fmt.Println("[AntigravityOAuth] 警告: 获取 project_id 失败（重试后）")
		result.ProjectIDMissing = true
	}
	if loadResult != nil {
		result.ProjectID = loadResult.ProjectID
		if loadResult.Subscription != nil {
			result.PlanType = loadResult.Subscription.PlanType
		}
	}

	return result, nil
}

// RefreshToken 刷新 token
func (s *AntigravityOAuthService) RefreshToken(ctx context.Context, refreshToken, proxyURL string) (*AntigravityTokenInfo, error) {
	return s.refreshTokenWithSeed(ctx, refreshToken, proxyURL, antigravitySeedFromRefreshToken(refreshToken))
}

func (s *AntigravityOAuthService) refreshTokenWithSeed(ctx context.Context, refreshToken, proxyURL string, seed int64) (*AntigravityTokenInfo, error) {
	var lastErr error

	for attempt := 0; attempt <= 3; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			time.Sleep(backoff)
		}

		client, err := newAntigravityClient(proxyURL, seed)
		if err != nil {
			return nil, fmt.Errorf("create antigravity client failed: %w", err)
		}
		tokenResp, err := client.RefreshToken(ctx, refreshToken)
		if err == nil {
			if strings.TrimSpace(tokenResp.AccessToken) == "" {
				return nil, fmt.Errorf("missing access token in refresh response")
			}
			now := time.Now()
			expiresAt := now.Unix() + tokenResp.ExpiresIn - 300
			fmt.Printf("[AntigravityOAuth] Token refreshed: expires_in=%d, expires_at=%d (%s)\n",
				tokenResp.ExpiresIn, expiresAt, time.Unix(expiresAt, 0).Format("2006-01-02 15:04:05"))
			return &AntigravityTokenInfo{
				AccessToken:     tokenResp.AccessToken,
				RefreshToken:    tokenResp.RefreshToken,
				ExpiresIn:       tokenResp.ExpiresIn,
				ExpiresAt:       expiresAt,
				TokenType:       tokenResp.TokenType,
				FingerprintSeed: seed,
			}, nil
		}

		if isNonRetryableAntigravityOAuthError(err) || infraerrors.IsBadRequest(err) {
			return nil, err
		}
		// 代理连接错误（TCP 超时、连接拒绝、DNS 失败）不重试，立即返回
		if antigravity.IsConnectionError(err) {
			return nil, fmt.Errorf("proxy unavailable: %w", err)
		}
		lastErr = err
	}

	return nil, fmt.Errorf("token 刷新失败 (重试后): %w", lastErr)
}

// ValidateRefreshToken 用 refresh token 验证并获取完整的 token 信息（含 email 和 project_id）
func (s *AntigravityOAuthService) ValidateRefreshToken(ctx context.Context, refreshToken string, proxyID *int64) (*AntigravityTokenInfo, error) {
	return s.validateRefreshToken(ctx, refreshToken, proxyID, true)
}

// ValidateRefreshTokenForImport defers setting privacy until the account is saved.
func (s *AntigravityOAuthService) ValidateRefreshTokenForImport(ctx context.Context, refreshToken string, proxyID *int64) (*AntigravityTokenInfo, error) {
	return s.validateRefreshToken(ctx, refreshToken, proxyID, false)
}

func (s *AntigravityOAuthService) validateRefreshToken(ctx context.Context, refreshToken string, proxyID *int64, applyPrivacy bool) (*AntigravityTokenInfo, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return nil, infraerrors.BadRequest("ANTIGRAVITY_INVALID_RT", "请填写 Refresh Token")
	}
	var resolvedProxyID *int64
	var proxyURL string
	if proxyID != nil {
		proxy, err := s.proxyPool.resolveOAuthProxy(ctx, PlatformAntigravity, proxyID)
		if err != nil {
			return nil, err
		}
		if proxy != nil {
			proxyURL = proxy.URL()
			if *proxyID == ProxyIDAuto {
				resolvedProxyID = &proxy.ID
			}
		}
	}

	return s.validateRefreshTokenViaProxy(ctx, refreshToken, proxyURL, resolvedProxyID, applyPrivacy)
}

func (s *AntigravityOAuthService) validateRefreshTokenViaProxy(ctx context.Context, refreshToken, proxyURL string, resolvedProxyID *int64, applyPrivacy bool) (*AntigravityTokenInfo, error) {
	seed := antigravitySeedFromRefreshToken(refreshToken)
	tokenInfo, err := s.refreshTokenWithSeed(ctx, refreshToken, proxyURL, seed)
	if err != nil {
		return nil, antigravityValidationError(err)
	}
	tokenInfo.ProxyID = resolvedProxyID
	tokenInfo.FingerprintSeed = seed

	// 获取用户信息（email）
	client, err := newAntigravityClient(proxyURL, seed)
	if err != nil {
		return nil, fmt.Errorf("create antigravity client failed: %w", err)
	}
	userInfo, err := client.GetUserInfo(ctx, tokenInfo.AccessToken)
	if err != nil {
		fmt.Println("[AntigravityOAuth] 警告: 获取用户信息失败")
	} else {
		tokenInfo.Email = userInfo.Email
	}

	// 获取 project_id + plan_type（容错，失败不阻塞）
	loadResult, loadErr := s.loadProjectIDWithRetry(ctx, tokenInfo.AccessToken, proxyURL, 3, seed)
	if loadErr != nil {
		fmt.Println("[AntigravityOAuth] 警告: 获取 project_id 失败（重试后）")
		tokenInfo.ProjectIDMissing = true
	}
	if loadResult != nil {
		tokenInfo.ProjectID = loadResult.ProjectID
		if loadResult.Subscription != nil {
			tokenInfo.PlanType = loadResult.Subscription.PlanType
		}
	}

	if applyPrivacy {
		tokenInfo.PrivacyMode = setAntigravityPrivacy(ctx, tokenInfo.AccessToken, tokenInfo.ProjectID, proxyURL, seed)
	}
	return tokenInfo, nil
}

// Return only actionable, safe messages. Upstream bodies may contain private data.
func antigravityValidationError(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "invalid_grant"), strings.Contains(msg, "access_denied"):
		return infraerrors.BadRequest("ANTIGRAVITY_INVALID_RT", "Refresh Token 无效、已过期或已被撤销，请重新授权")
	case strings.Contains(msg, "invalid_client"), strings.Contains(msg, "unauthorized_client"), infraerrors.Reason(err) == "ANTIGRAVITY_OAUTH_CLIENT_SECRET_MISSING":
		return infraerrors.BadRequest("ANTIGRAVITY_OAUTH_CONFIG", "请检查 Antigravity OAuth 客户端配置")
	case antigravity.IsConnectionError(err):
		return infraerrors.ServiceUnavailable("ANTIGRAVITY_CONNECTION_FAILED", "无法连接授权服务，请检查代理或网络")
	default:
		return infraerrors.ServiceUnavailable("ANTIGRAVITY_UPSTREAM_ERROR", "上游授权服务暂时不可用，请稍后重试")
	}
}

func isNonRetryableAntigravityOAuthError(err error) bool {
	msg := err.Error()
	nonRetryable := []string{
		"invalid_grant",
		"invalid_client",
		"unauthorized_client",
		"access_denied",
	}
	for _, needle := range nonRetryable {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// RefreshAccountToken 刷新账户的 token
func (s *AntigravityOAuthService) RefreshAccountToken(ctx context.Context, account *Account) (*AntigravityTokenInfo, error) {
	if account.Platform != PlatformAntigravity || account.Type != AccountTypeOAuth {
		return nil, fmt.Errorf("非 Antigravity OAuth 账户")
	}

	refreshToken := account.GetCredential("refresh_token")
	if strings.TrimSpace(refreshToken) == "" {
		return nil, fmt.Errorf("无可用的 refresh_token")
	}

	var proxyURL string
	if account.ProxyID != nil {
		proxy, err := s.proxyRepo.GetByID(ctx, *account.ProxyID)
		if err == nil && proxy != nil {
			proxyURL = proxy.URL()
		}
	}

	seed := account.AntigravityFingerprintSeed()
	tokenInfo, err := s.refreshTokenWithSeed(ctx, refreshToken, proxyURL, seed)
	if err != nil {
		return nil, err
	}
	tokenInfo.FingerprintSeed = seed

	// 保留原有的 email
	existingEmail := strings.TrimSpace(account.GetCredential("email"))
	if existingEmail != "" {
		tokenInfo.Email = existingEmail
	}

	// 每次刷新都调用 LoadCodeAssist 获取 project_id + plan_type，失败时重试
	existingProjectID := strings.TrimSpace(account.GetCredential("project_id"))
	loadResult, loadErr := s.loadProjectIDWithRetry(ctx, tokenInfo.AccessToken, proxyURL, 3, seed)

	if loadErr != nil {
		tokenInfo.ProjectID = existingProjectID
		if existingProjectID == "" {
			tokenInfo.ProjectIDMissing = true
		}
	}
	if loadResult != nil {
		if loadResult.ProjectID != "" {
			tokenInfo.ProjectID = loadResult.ProjectID
		}
		if loadResult.Subscription != nil {
			tokenInfo.PlanType = loadResult.Subscription.PlanType
		}
	}

	return tokenInfo, nil
}

// loadCodeAssistResult 封装 loadProjectIDWithRetry 的返回结果，
// 同时携带从 LoadCodeAssist 响应中提取的 plan_type 信息。
type loadCodeAssistResult struct {
	ProjectID    string
	Subscription *AntigravitySubscriptionResult
}

// loadProjectIDWithRetry 带重试机制获取 project_id，同时从响应中提取 plan_type。
func (s *AntigravityOAuthService) loadProjectIDWithRetry(ctx context.Context, accessToken, proxyURL string, maxRetries int, seed int64) (*loadCodeAssistResult, error) {
	var lastErr error
	var lastSubscription *AntigravitySubscriptionResult

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second
			if backoff > 8*time.Second {
				backoff = 8 * time.Second
			}
			time.Sleep(backoff)
		}

		client, err := newAntigravityClient(proxyURL, seed)
		if err != nil {
			return nil, fmt.Errorf("create antigravity client failed: %w", err)
		}
		loadResp, loadRaw, err := client.LoadCodeAssist(ctx, accessToken)

		if loadResp != nil {
			sub := NormalizeAntigravitySubscription(loadResp)
			lastSubscription = &sub
		}

		if err == nil && loadResp != nil && loadResp.CloudAICompanionProject != "" {
			return &loadCodeAssistResult{
				ProjectID:    loadResp.CloudAICompanionProject,
				Subscription: lastSubscription,
			}, nil
		}

		if err == nil {
			if projectID, onboardErr := tryOnboardProjectID(ctx, client, accessToken, loadRaw); onboardErr == nil && projectID != "" {
				return &loadCodeAssistResult{
					ProjectID:    projectID,
					Subscription: lastSubscription,
				}, nil
			} else if onboardErr != nil {
				lastErr = onboardErr
				continue
			}
		}

		if err != nil {
			lastErr = err
		} else if loadResp == nil {
			lastErr = fmt.Errorf("LoadCodeAssist 返回空响应")
		} else {
			lastErr = fmt.Errorf("LoadCodeAssist 返回空 project_id")
		}
	}

	if lastSubscription != nil {
		return &loadCodeAssistResult{Subscription: lastSubscription}, fmt.Errorf("获取 project_id 失败 (重试 %d 次后): %w", maxRetries, lastErr)
	}
	return nil, fmt.Errorf("获取 project_id 失败 (重试 %d 次后): %w", maxRetries, lastErr)
}

func tryOnboardProjectID(ctx context.Context, client *antigravity.Client, accessToken string, loadRaw map[string]any) (string, error) {
	tierID := resolveDefaultTierID(loadRaw)
	if tierID == "" {
		return "", fmt.Errorf("loadCodeAssist 未返回可用的默认 tier")
	}

	projectID, err := client.OnboardUser(ctx, accessToken, tierID)
	if err != nil {
		return "", fmt.Errorf("onboardUser 失败 (tier=%s): %w", tierID, err)
	}
	return projectID, nil
}

func resolveDefaultTierID(loadRaw map[string]any) string {
	if len(loadRaw) == 0 {
		return ""
	}

	rawTiers, ok := loadRaw["allowedTiers"]
	if !ok {
		return ""
	}

	tiers, ok := rawTiers.([]any)
	if !ok {
		return ""
	}

	for _, rawTier := range tiers {
		tier, ok := rawTier.(map[string]any)
		if !ok {
			continue
		}
		if isDefault, _ := tier["isDefault"].(bool); !isDefault {
			continue
		}
		if id, ok := tier["id"].(string); ok {
			id = strings.TrimSpace(id)
			if id != "" {
				return id
			}
		}
	}

	return ""
}

// FillProjectID 仅获取 project_id，不刷新 OAuth token
func (s *AntigravityOAuthService) FillProjectID(ctx context.Context, account *Account, accessToken string) (string, error) {
	var proxyURL string
	if account.ProxyID != nil {
		proxy, err := s.proxyRepo.GetByID(ctx, *account.ProxyID)
		if err == nil && proxy != nil {
			proxyURL = proxy.URL()
		}
	}
	result, err := s.loadProjectIDWithRetry(ctx, accessToken, proxyURL, 3, account.AntigravityFingerprintSeed())
	if result != nil {
		return result.ProjectID, err
	}
	return "", err
}

// SyncMetadata 低频模拟官方客户端的元数据请求（loadCodeAssist + fetchAvailableModels）。
// 复用账号的代理、User-Agent 与 TLS 指纹，不修改账号凭证。
func (s *AntigravityOAuthService) SyncMetadata(ctx context.Context, account *Account) error {
	if account == nil || account.Platform != PlatformAntigravity || account.Type != AccountTypeOAuth {
		return fmt.Errorf("非 Antigravity OAuth 账户")
	}
	accessToken := strings.TrimSpace(account.GetCredential("access_token"))
	if accessToken == "" {
		return fmt.Errorf("access_token not found in credentials")
	}

	var proxyURL string
	if account.ProxyID != nil && s.proxyRepo != nil {
		proxy, err := s.proxyRepo.GetByID(ctx, *account.ProxyID)
		if err == nil && proxy != nil {
			proxyURL = proxy.URL()
		}
	}

	client, err := newAntigravityClient(proxyURL, account.AntigravityFingerprintSeed())
	if err != nil {
		return fmt.Errorf("create antigravity client failed: %w", err)
	}
	if _, _, err := client.LoadCodeAssist(ctx, accessToken); err != nil {
		return err
	}
	if projectID := strings.TrimSpace(account.GetCredential("project_id")); projectID != "" {
		if _, _, err := client.FetchAvailableModels(ctx, accessToken, projectID); err != nil {
			return err
		}
	}
	return nil
}

// BuildAccountCredentials 构建账户凭证
func (s *AntigravityOAuthService) BuildAccountCredentials(tokenInfo *AntigravityTokenInfo) map[string]any {
	creds := map[string]any{
		"access_token": tokenInfo.AccessToken,
		"expires_at":   strconv.FormatInt(tokenInfo.ExpiresAt, 10),
	}
	if tokenInfo.RefreshToken != "" {
		creds["refresh_token"] = tokenInfo.RefreshToken
	}
	if tokenInfo.TokenType != "" {
		creds["token_type"] = tokenInfo.TokenType
	}
	if tokenInfo.Email != "" {
		creds["email"] = tokenInfo.Email
	}
	if tokenInfo.ProjectID != "" {
		creds["project_id"] = tokenInfo.ProjectID
	}
	if tokenInfo.PlanType != "" {
		creds["plan_type"] = tokenInfo.PlanType
	}
	return creds
}

// Stop 停止服务
func (s *AntigravityOAuthService) Stop() {
	s.sessionStore.Stop()
}
