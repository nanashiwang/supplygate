package service

import (
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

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

// prepareSupplyConnection is applied to both the preflight and the durable
// submission. Only dedicated, revocable service API keys are accepted. Nothing
// from a client-provided extra map or a personal login session is persisted.
func prepareSupplyConnection(input *SupplierAccountInput) error {
	if !input.Authorized {
		return supplierAccountInvalid("请确认你有权授权平台调用该服务")
	}
	if input.Type != AccountTypeAPIKey || (input.ConnectionKind != "service_account" && input.ConnectionKind != "api") {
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
	input.Credentials = map[string]any{"api_key": key, "base_url": selected.BaseURL}
	input.Extra = map[string]any{"supply_kind": input.ConnectionKind, "supply_authorized_at": time.Now().UTC().Format(time.RFC3339)}
	return nil
}
