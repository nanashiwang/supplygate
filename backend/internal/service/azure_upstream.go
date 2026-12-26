package service

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

const (
	AzureOpenAIEndpointTemplate    = "https://{resource}.openai.azure.com/openai/v1"
	AzureAnthropicEndpointTemplate = "https://{resource}.services.ai.azure.com/anthropic"
)

var (
	azureResourceLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	azureOpenAIHostSuffixes   = []string{
		".openai.azure.com",
		".services.ai.azure.com",
		".cognitiveservices.azure.com",
	}
	azureAnthropicHostSuffixes = []string{
		".services.ai.azure.com",
	}
)

func hasSingleLabelAzureSuffix(host string, suffixes []string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || strings.HasSuffix(lower, ".") {
		return false
	}
	for _, suffix := range suffixes {
		if !strings.HasSuffix(lower, suffix) {
			continue
		}
		label := strings.TrimSuffix(lower, suffix)
		if azureResourceLabelPattern.MatchString(label) {
			return true
		}
	}
	return false
}

func isAzureOpenAIHost(host string) bool {
	return hasSingleLabelAzureSuffix(host, azureOpenAIHostSuffixes)
}

func isAzureAnthropicHost(host string) bool {
	return hasSingleLabelAzureSuffix(host, azureAnthropicHostSuffixes)
}

func parseUpstreamHost(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(parsed.Hostname()))
}

func isAzureOpenAIUpstreamURL(rawURL string) bool {
	return isAzureOpenAIHost(parseUpstreamHost(rawURL))
}

func isAzureAnthropicUpstreamURL(rawURL string) bool {
	return isAzureAnthropicHost(parseUpstreamHost(rawURL))
}

func isDynamicSupplyEndpointTemplate(platform, baseURL string) bool {
	switch platform {
	case PlatformOpenAI:
		return baseURL == AzureOpenAIEndpointTemplate
	case PlatformAnthropic:
		return baseURL == AzureAnthropicEndpointTemplate
	default:
		return false
	}
}

// normalizeAzureSupplyBaseURL validates a contributor-supplied Azure resource
// endpoint and canonicalizes it to the official v1/Anthropic base URL.
// Only single-label official Azure subdomains over HTTPS (port 443) with clean
// known paths are accepted.
func normalizeAzureSupplyBaseURL(platform, raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 512 || strings.ContainsAny(trimmed, " \t\r\n\x00\\") {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" {
		return "", false
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", false
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return "", false
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	path := strings.TrimRight(strings.ToLower(strings.TrimSpace(parsed.Path)), "/")
	if strings.Contains(path, "..") {
		return "", false
	}

	var canonical string
	switch platform {
	case PlatformOpenAI:
		if !isAzureOpenAIHost(host) {
			return "", false
		}
		switch path {
		case "", "/openai", "/openai/v1", "/openai/v1/responses", "/openai/v1/chat/completions",
			"/openai/v1/images/generations", "/openai/v1/images/edits", "/v1":
			canonical = "https://" + host + "/openai/v1"
		default:
			return "", false
		}
	case PlatformAnthropic:
		if !isAzureAnthropicHost(host) {
			return "", false
		}
		switch path {
		case "", "/anthropic", "/anthropic/v1", "/anthropic/v1/messages", "/anthropic/v1/messages/count_tokens":
			canonical = "https://" + host + "/anthropic"
		default:
			return "", false
		}
	default:
		return "", false
	}

	validated, err := urlvalidator.ValidateHTTPSURL(canonical, urlvalidator.ValidationOptions{AllowPrivate: false})
	if err != nil {
		return "", false
	}
	return validated, true
}

// setOpenAIAPIKeyAuthHeader injects the upstream API key header for OpenAI
// APIKey accounts. Azure OpenAI / Azure AI Foundry static API keys use the
// `api-key` header (Azure rejects static keys sent via Authorization: Bearer).
func setOpenAIAPIKeyAuthHeader(headers http.Header, targetURL, apiKey string) {
	if headers == nil {
		return
	}
	headers.Del("Authorization")
	headers.Del("authorization")
	headers.Del("api-key")
	headers.Del("Api-Key")
	headers.Del("x-api-key")
	headers.Del("x-goog-api-key")
	if isAzureOpenAIUpstreamURL(targetURL) {
		headers.Set("api-key", apiKey)
		return
	}
	headers.Set("Authorization", "Bearer "+apiKey)
}

func setAnthropicAPIKeyAuthHeader(headers http.Header, targetURL, apiKey string) {
	if headers == nil {
		return
	}
	headers.Del("Authorization")
	headers.Del("authorization")
	headers.Del("api-key")
	headers.Del("Api-Key")
	headers.Del("x-api-key")
	headers.Del("x-goog-api-key")
	headers.Set("x-api-key", apiKey)
	if isAzureAnthropicUpstreamURL(targetURL) {
		headers.Set("api-key", apiKey)
	}
}

func setAnthropicAPIKeyAuthHeaderRaw(headers http.Header, targetURL, apiKey string) {
	if headers == nil {
		return
	}
	headers.Del("Authorization")
	headers.Del("authorization")
	headers.Del("api-key")
	headers.Del("Api-Key")
	headers.Del("x-api-key")
	headers.Del("x-goog-api-key")
	setHeaderRaw(headers, "x-api-key", apiKey)
	if isAzureAnthropicUpstreamURL(targetURL) {
		setHeaderRaw(headers, "api-key", apiKey)
	}
}

// buildAnthropicAPIKeyURL constructs the upstream Messages / count_tokens URL
// for Anthropic APIKey accounts. Azure AI Foundry exposes native Anthropic
// routes without the `?beta=true` query parameter.
func buildAnthropicAPIKeyURL(validatedBaseURL, suffix string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(validatedBaseURL), "/")
	if isAzureAnthropicUpstreamURL(trimmed) {
		return trimmed + suffix
	}
	return trimmed + suffix + "?beta=true"
}
