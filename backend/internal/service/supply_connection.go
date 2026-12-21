package service

import (
	"context"
	"encoding/json"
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
// exact destination, never an arbitrary URL, proxy, or authentication scheme.
type SupplyEndpoint struct {
	Platform string `json:"platform"`
	BaseURL  string `json:"base_url"`
	Official bool   `json:"official"`
}

func SupplyEndpoints() []SupplyEndpoint {
	out := []SupplyEndpoint{
		{PlatformOpenAI, "https://api.openai.com/v1", true},
		{PlatformAnthropic, "https://api.anthropic.com", true},
		{PlatformGemini, "https://generativelanguage.googleapis.com", true},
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
		out = append(out, SupplyEndpoint{platform, normalized, false})
	}
	return out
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
	var selected *SupplyEndpoint
	for _, endpoint := range SupplyEndpoints() {
		if endpoint.Platform == input.Platform && endpoint.BaseURL == base {
			selected = &endpoint
			break
		}
	}
	if selected == nil || (input.ConnectionKind == "service_account" && !selected.Official) {
		return supplierAccountInvalid("请选择平台已核准的接口地址")
	}
	input.Credentials = map[string]any{"api_key": key, "base_url": selected.BaseURL}
	return prepareSupplyParameters(input, key)
}

func (s *SupplierService) prepareSupplyInput(ctx context.Context, userID int64, input *SupplierAccountInput) error {
	if input.ConnectionKind != "oauth" {
		return prepareSupplyConnection(input)
	}
	if !input.Authorized {
		return supplierAccountInvalid("请确认你有权授权平台调用该服务")
	}
	if input.OAuthGrantID != "" {
		if input.Platform != PlatformGemini || input.Type != AccountTypeOAuth ||
			len(input.Credentials) != 0 || len(input.Extra) != 0 || input.ProxyID != nil {
			return supplierAccountInvalid("请通过星池的官方授权入口连接 Gemini 项目")
		}
		t, err := s.oauth.read(ctx, userID, "grant", input.OAuthGrantID, false)
		if err != nil {
			return err
		}
		input.oauthGrant = &t.Tokens
		input.Credentials = map[string]any{
			"base_url": geminicli.AIStudioBaseURL, "oauth_type": "ai_studio",
			"supply_quota_project": t.Tokens.Project, "oauth_grant_id": input.OAuthGrantID,
		}
		return prepareSupplyParameters(input, input.OAuthGrantID)
	}
	return prepareSupplyOAuthConnection(input)
}

func prepareSupplyOAuthConnection(input *SupplierAccountInput) error {
	if input.ProxyID != nil {
		input.ProxyID = nil
	}
	var allowedKeys map[string]bool
	var allowedExtra map[string]bool
	switch input.Platform {
	case PlatformOpenAI:
		if input.Type != AccountTypeOAuth {
			return supplierAccountInvalid("OpenAI 账号授权仅支持 OAuth 类型")
		}
		allowedKeys = map[string]bool{
			"access_token": true, "refresh_token": true, "id_token": true,
			"expires_at": true, "token_type": true, "scope": true,
			"client_id": true, "email": true, "chatgpt_account_id": true,
			"chatgpt_user_id": true, "organization_id": true, "plan_type": true,
		}
		allowedExtra = map[string]bool{"email": true, "name": true, "privacy_mode": true}
	case PlatformAnthropic:
		if input.Type != AccountTypeOAuth && input.Type != AccountTypeSetupToken {
			return supplierAccountInvalid("Claude 账号授权仅支持 OAuth 或 Setup Token 类型")
		}
		allowedKeys = map[string]bool{
			"access_token": true, "refresh_token": true, "expires_at": true,
			"token_type": true, "scope": true, "org_uuid": true,
			"account_uuid": true, "email_address": true,
		}
		allowedExtra = map[string]bool{"org_uuid": true, "account_uuid": true, "email_address": true}
	case PlatformGemini:
		if input.Type != AccountTypeOAuth {
			return supplierAccountInvalid("Gemini 账号授权仅支持 OAuth 类型")
		}
		allowedKeys = map[string]bool{
			"access_token": true, "refresh_token": true, "expires_at": true,
			"token_type": true, "scope": true, "project_id": true,
			"oauth_type": true, "tier_id": true, "base_url": true,
		}
		allowedExtra = map[string]bool{"email": true, "name": true}
	default:
		return supplierAccountInvalid("不支持此平台的 OAuth 授权")
	}

	if len(input.Credentials) == 0 {
		return supplierAccountInvalid("请先完成 OAuth 授权后再提交")
	}
	accessToken := strings.TrimSpace(credentialString(input.Credentials, "access_token"))
	if len(accessToken) < 8 || len(accessToken) > 16384 || strings.IndexFunc(accessToken, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return supplierAccountInvalid("OAuth 授权令牌无效，请重新授权")
	}
	cleanCreds := make(map[string]any, len(input.Credentials))
	for k, v := range input.Credentials {
		if !allowedKeys[k] || v == nil {
			continue
		}
		switch val := v.(type) {
		case string:
			trimmed := strings.TrimSpace(val)
			if trimmed == "" {
				continue
			}
			if k == "base_url" && trimmed != geminicli.AIStudioBaseURL {
				return supplierAccountInvalid("仅支持官方接口地址")
			}
			cleanCreds[k] = trimmed
		case float64, int64, int, json.Number:
			if k == "expires_at" {
				cleanCreds[k] = val
			}
		}
	}
	cleanCreds["access_token"] = accessToken
	if input.Platform == PlatformGemini {
		if oauthType := credentialString(cleanCreds, "oauth_type"); oauthType != "" &&
			oauthType != "code_assist" && oauthType != "google_one" && oauthType != "ai_studio" {
			return supplierAccountInvalid("无效的 Gemini OAuth 类型")
		}
	}
	input.Credentials = cleanCreds

	preservedExtra := make(map[string]any)
	for k, v := range input.Extra {
		if !allowedExtra[k] {
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" && len(s) <= 256 {
			preservedExtra[k] = strings.TrimSpace(s)
		}
	}
	if err := prepareSupplyParameters(input, accessToken); err != nil {
		return err
	}
	for k, v := range preservedExtra {
		input.Extra[k] = v
	}
	return nil
}

// Only consume after ownership, test receipt, pricing and expiry checks pass.
// GETDEL makes the final submission single-use even across multiple replicas.
func (s *SupplierService) protectSubmission(ctx context.Context, userID int64, input SupplierAccountInput, account *Account) error {
	if input.oauthGrant != nil {
		t, err := s.oauth.read(ctx, userID, "grant", input.OAuthGrantID, true)
		if err != nil {
			return err
		}
		if t.Tokens != *input.oauthGrant {
			return errSupplyOAuthExpired
		}
		return s.vault.protectOAuth(account, &t.Tokens)
	}
	if account.Type == AccountTypeOAuth || account.Type == AccountTypeSetupToken {
		return nil
	}
	return s.vault.protect(account)
}

func prepareSupplyParameters(input *SupplierAccountInput, key string) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 80 || strings.Contains(input.Name, key) {
		return supplierAccountInvalid("请填写 1 至 80 字的资源名称，请勿包含密钥")
	}
	if input.Concurrency < 1 || input.Concurrency > 100 {
		return supplierAccountInvalid("并发数应为 1 至 100")
	}
	if len(input.SupportedModels) == 0 || len(input.SupportedModels) > 10 {
		return supplierAccountInvalid("请选择 1 至 10 个可用模型")
	}
	for _, model := range input.SupportedModels {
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
