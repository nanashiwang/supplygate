package service

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

// SupplyEndpoint is an operator-approved destination. A contributor chooses an
// exact destination (or a strictly validated official dynamic template such as
// Azure OpenAI / Azure AI Foundry), never an arbitrary URL or auth scheme.
type SupplyEndpoint struct {
	Platform     string   `json:"platform"`
	BaseURL      string   `json:"base_url"`
	Official     bool     `json:"official"`
	Dynamic      bool     `json:"dynamic,omitempty"`
	Provider     string   `json:"provider,omitempty"`
	AllowedHosts []string `json:"allowed_hosts,omitempty"`
}

func SupplyEndpoints() []SupplyEndpoint {
	out := []SupplyEndpoint{
		{Platform: PlatformOpenAI, BaseURL: "https://api.openai.com/v1", Official: true},
		{
			Platform:     PlatformOpenAI,
			BaseURL:      AzureOpenAIEndpointTemplate,
			Official:     true,
			Dynamic:      true,
			Provider:     "azure",
			AllowedHosts: []string{"*.openai.azure.com", "*.services.ai.azure.com", "*.cognitiveservices.azure.com"},
		},
		{Platform: PlatformAnthropic, BaseURL: "https://api.anthropic.com", Official: true},
		{
			Platform:     PlatformAnthropic,
			BaseURL:      AzureAnthropicEndpointTemplate,
			Official:     true,
			Dynamic:      true,
			Provider:     "azure",
			AllowedHosts: []string{"*.services.ai.azure.com"},
		},
		{Platform: PlatformGemini, BaseURL: "https://generativelanguage.googleapis.com", Official: true},
	}
	for _, item := range strings.Split(os.Getenv("SUPPLYGATE_API_ENDPOINTS"), ",") {
		platform, raw, ok := strings.Cut(strings.TrimSpace(item), "=")
		if !ok || (platform != PlatformOpenAI && platform != PlatformAnthropic && platform != PlatformGemini) {
			continue
		}
		normalized, err := urlvalidator.ValidateHTTPSURL(raw, urlvalidator.ValidationOptions{})
		if err != nil {
			continue
		}
		u, err := url.Parse(normalized)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
			continue
		}
		if platform == PlatformOpenAI && !strings.HasSuffix(normalized, "/v1") {
			normalized += "/v1"
		}
		out = append(out, SupplyEndpoint{Platform: platform, BaseURL: normalized, Official: false})
	}
	return out
}

func resolveSupplyEndpoint(platform, rawBaseURL string) (*SupplyEndpoint, string, bool) {
	trimmed := strings.TrimSpace(rawBaseURL)
	if trimmed == "" {
		return nil, "", false
	}
	endpoints := SupplyEndpoints()
	for i := range endpoints {
		ep := endpoints[i]
		if ep.Platform == platform && !ep.Dynamic && ep.BaseURL == trimmed {
			return &ep, ep.BaseURL, true
		}
	}
	for i := range endpoints {
		ep := endpoints[i]
		if ep.Platform == platform && ep.Dynamic && ep.Provider == "azure" {
			if canonical, ok := normalizeAzureSupplyBaseURL(platform, trimmed); ok {
				return &ep, canonical, true
			}
		}
	}
	return nil, "", false
}

var supplyModelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

// prepareSupplyConnection validates the API key path, including legacy
// service_account submissions. A browser can never submit OAuth tokens here.
func prepareSupplyConnection(input *SupplierAccountInput) error {
	if !input.Authorized {
		return supplierAccountInvalid("请确认你有权授权平台调用该服务")
	}
	if input.OAuthGrantID != "" || input.Type != AccountTypeAPIKey || (input.ConnectionKind != "service_account" && input.ConnectionKind != "api") {
		return supplierAccountInvalid("请使用服务账号专用密钥或自有 API 授权")
	}
	if len(input.Credentials) != 2 {
		return supplierAccountInvalid("仅支持专用 API Key 和已核准的接口地址")
	}
	key, valid := input.Credentials["api_key"].(string)
	if !valid || len(key) < 8 || len(key) > 1024 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return supplierAccountInvalid("请填写有效的专用 API Key")
	}
	base, _ := input.Credentials["base_url"].(string)
	selected, canonicalBaseURL, ok := resolveSupplyEndpoint(input.Platform, base)
	if !ok || selected == nil || (input.ConnectionKind == "service_account" && !selected.Official) {
		return supplierAccountInvalid("请选择平台已核准的接口地址")
	}
	input.Credentials = map[string]any{"api_key": key, "base_url": canonicalBaseURL}
	if err := prepareSupplyParameters(input, key); err != nil {
		return err
	}
	return prepareSupplierProxy(context.Background(), input, false)
}

func (s *SupplierService) prepareSupplyGrant(ctx context.Context, userID int64, input *SupplierAccountInput) error {
	if input.ConnectionKind != "oauth" {
		if err := prepareSupplyConnection(input); err != nil {
			return err
		}
		if input.resolvedProxy != nil {
			if _, err := validateSupplierProxyHost(ctx, input.resolvedProxy.Host, true); err != nil {
				return err
			}
		}
		return nil
	}
	if !input.Authorized || input.Type != AccountTypeOAuth ||
		len(input.Credentials) != 0 || len(input.Extra) != 0 || input.ProxyID != nil ||
		(input.Platform != PlatformAntigravity && (input.CustomProxy != nil ||
			(strings.TrimSpace(input.ProxyMode) != "" && !strings.EqualFold(strings.TrimSpace(input.ProxyMode), SupplyProxyModeSystem)))) {
		return supplierAccountInvalid("请通过对应的订阅授权入口提交账号")
	}
	switch input.Platform {
	case PlatformGemini:
		t, err := s.readGeminiGrant(ctx, userID, input.OAuthGrantID, false)
		if err != nil {
			return err
		}
		if t.Channel != input.SupplyChannel {
			return errSupplyOAuthExpired
		}
		input.oauthGrant = &t.Tokens
		if isGeminiSubscription(t.Tokens.OAuthType) {
			input.Credentials = map[string]any{"base_url": geminicli.GeminiCliBaseURL, "oauth_type": t.Tokens.OAuthType, "project_id": t.Tokens.Project, "tier_id": t.Tokens.PlanType, "oauth_grant_id": input.OAuthGrantID}
			return prepareSupplyParameters(input, input.OAuthGrantID)
		}
		input.Credentials = map[string]any{
			"base_url": geminicli.AIStudioBaseURL, "oauth_type": "ai_studio",
			"supply_quota_project": t.Tokens.Project, "oauth_grant_id": input.OAuthGrantID,
		}
		return prepareSupplyParameters(input, input.OAuthGrantID)
	case PlatformAntigravity:
		a := s.antigravity
		if a == nil {
			return errSupplyAntigravityNotReady
		}
		t, err := a.read(ctx, userID, "grant", input.OAuthGrantID, false)
		if err != nil {
			return err
		}
		if t.Channel != input.SupplyChannel || t.Tokens.OAuthType != "antigravity" {
			return errSupplyOAuthExpired
		}
		input.oauthGrant = &t.Tokens
		creds := map[string]any{"base_url": supplyAntigravityBaseURL, "oauth_grant_id": input.OAuthGrantID}
		if t.Tokens.Project != "" {
			creds["project_id"] = t.Tokens.Project
		}
		if t.Tokens.Email != "" {
			creds["email"] = t.Tokens.Email
		}
		if t.Tokens.PlanType != "" {
			creds["plan_type"] = t.Tokens.PlanType
		}
		input.Credentials = creds
		if err := prepareSupplyParameters(input, input.OAuthGrantID); err != nil {
			return err
		}
		if err := s.prepareAntigravityProxy(ctx, input, t.AntigravityProxy); err != nil {
			return err
		}
		input.Extra["mixed_scheduling"] = true
		if t.Tokens.PrivacyMode != "" {
			input.Extra["privacy_mode"] = t.Tokens.PrivacyMode
		}
		seed := parseAntigravityFingerprintSeed(t.Tokens.FingerprintSeed)
		if seed == 0 {
			seed = antigravitySeedFromRefreshToken(t.Tokens.Refresh)
		}
		if input.existingAccount != nil {
			// Renewals keep the identity the account has always used, event if
			// the supplier pasted a rotated refresh token.
			if existingSeed := input.existingAccount.AntigravityFingerprintSeed(); existingSeed != 0 {
				seed = existingSeed
			}
		}
		input.Extra = setAntigravityFingerprintSeed(input.Extra, seed)
		return nil
	default:
		return supplierAccountInvalid("请通过对应的订阅授权入口提交账号")
	}
}

// Only consume after ownership, test receipt, pricing and expiry checks pass.
// GETDEL makes the final submission single-use even across multiple replicas.
func (s *SupplierService) protectSubmission(ctx context.Context, userID int64, input SupplierAccountInput, account *Account) error {
	if input.oauthGrant == nil {
		return s.vault.protect(account)
	}
	var (
		t   *supplyOAuthTicket
		err error
	)
	if input.Platform == PlatformAntigravity {
		if s.antigravity == nil {
			return errSupplyOAuthExpired
		}
		t, err = s.antigravity.read(ctx, userID, "grant", input.OAuthGrantID, true)
	} else {
		t, err = s.readGeminiGrant(ctx, userID, input.OAuthGrantID, true)
	}
	if err != nil {
		return err
	}
	if t.Tokens != *input.oauthGrant {
		return errSupplyOAuthExpired
	}
	return s.vault.protectOAuth(account, &t.Tokens)
}

func prepareSupplyParameters(input *SupplierAccountInput, key string) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 80 || strings.Contains(input.Name, key) {
		return supplierAccountInvalid("请填写 1 至 80 字的资源名称，请勿包含密钥")
	}
	models, err := validateAndNormalizeSupplierModels(input.SupportedModels)
	if err != nil {
		return err
	}
	input.SupportedModels = models
	for _, model := range input.SupportedModels {
		if IsRetiredGeminiModel(input.Platform, model) {
			return ErrSupplyQuoteUnavailable
		}
		if !supplyModelName.MatchString(model) || strings.Contains(model, key) {
			return supplierAccountInvalid("请填写具体的模型标识")
		}
	}
	if input.ExpiresAt != nil && *input.ExpiresAt <= time.Now().Unix() {
		return supplierAccountInvalid("授权到期时间必须晚于当前时间")
	}
	input.AutoPauseOnExpired = nil
	input.SubmitNote = ""
	input.Notes = nil
	input.Extra = map[string]any{"supply_kind": input.ConnectionKind, "supply_authorized_at": time.Now().UTC().Format(time.RFC3339)}
	return nil
}
