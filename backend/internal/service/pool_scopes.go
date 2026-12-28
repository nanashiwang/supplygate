package service

import (
	"context"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	PoolScopeAnthropicSubscription   = "anthropic:subscription"
	PoolScopeOpenAISubscription      = "openai:subscription"
	PoolScopeGeminiSubscription      = "gemini:subscription"
	PoolScopeAntigravitySubscription = "antigravity:subscription"
	PoolScopeAnthropicAPI            = "anthropic:api"
	PoolScopeOpenAIAPI               = "openai:api"
	PoolScopeGeminiAPI               = "gemini:api"

	PoolScopeFilterAll = "all"
)

var (
	ErrInvalidPoolScope       = infraerrors.BadRequest("INVALID_POOL_SCOPE", "invalid pool scope")
	ErrPoolScopeGroupConflict = infraerrors.BadRequest("POOL_SCOPE_GROUP_CONFLICT", "cannot set both pool_scopes and group_id")
)

var canonicalPoolScopes = []string{
	PoolScopeAnthropicSubscription,
	PoolScopeOpenAISubscription,
	PoolScopeGeminiSubscription,
	PoolScopeAntigravitySubscription,
	PoolScopeAnthropicAPI,
	PoolScopeOpenAIAPI,
	PoolScopeGeminiAPI,
}

// IsValidPoolScope reports whether raw is a supported canonical pool scope.
func IsValidPoolScope(raw string) bool {
	return slices.Contains(canonicalPoolScopes, strings.ToLower(strings.TrimSpace(raw)))
}

// NormalizeAndValidatePoolScopes validates, deduplicates, and sorts pool scopes in canonical order.
// An empty slice returns nil, nil (meaning all active pools).
func NormalizeAndValidatePoolScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		normalized := strings.ToLower(strings.TrimSpace(item))
		if normalized == "" || !IsValidPoolScope(normalized) {
			return nil, ErrInvalidPoolScope
		}
		seen[normalized] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for _, scope := range canonicalPoolScopes {
		if _, ok := seen[scope]; ok {
			out = append(out, scope)
		}
	}
	return out, nil
}

// WithPoolScopes attaches allowed pool scopes to the request context.
func WithPoolScopes(ctx context.Context, scopes []string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(scopes) == 0 {
		return ctx
	}
	normalized := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if v := strings.ToLower(strings.TrimSpace(s)); v != "" {
			normalized = append(normalized, v)
		}
	}
	if len(normalized) == 0 {
		return ctx
	}
	return context.WithValue(ctx, ctxkey.PoolScopes, normalized)
}

// PoolScopesFromContext returns the allowed pool scopes bound to the current API key.
// An empty slice means unrestricted (all pools).
func PoolScopesFromContext(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(ctxkey.PoolScopes).([]string)
	return v
}

// EffectiveAccountPoolScope returns the canonical "<platform>:<supply_mode>" scope of an account.
// For legacy/admin accounts without explicit extra.supply_mode, OAuth/SetupToken accounts map
// to subscription and APIKey/Upstream/Bedrock/ServiceAccount accounts map to api.
func EffectiveAccountPoolScope(account *Account) string {
	if account == nil {
		return ""
	}
	if account.IsAntigravitySubscriptionFallback() {
		return PoolScopeAntigravitySubscription
	}
	platform := strings.ToLower(strings.TrimSpace(account.Platform))
	if platform == "" {
		return ""
	}
	mode := strings.ToLower(strings.TrimSpace(account.SupplyMode()))
	if mode != SupplyModeSubscription && mode != SupplyModeAPI {
		switch strings.ToLower(strings.TrimSpace(account.Type)) {
		case AccountTypeOAuth, AccountTypeSetupToken:
			mode = SupplyModeSubscription
		default:
			mode = SupplyModeAPI
		}
	}
	return platform + ":" + mode
}

// MatchesPoolScopes reports whether account is eligible under the context's bound pool scopes.
func MatchesPoolScopes(ctx context.Context, account *Account) bool {
	scopes := PoolScopesFromContext(ctx)
	if len(scopes) == 0 {
		return true
	}
	scope := EffectiveAccountPoolScope(account)
	return scope != "" && slices.Contains(scopes, scope)
}

// FilterAccountsByPoolScopes filters accounts according to the request context's pool scopes.
// When no pool scopes are set, it returns the input slice unmodified without allocation.
// When filtering is active, it returns a new slice without mutating the input.
func FilterAccountsByPoolScopes(ctx context.Context, accounts []Account) []Account {
	scopes := PoolScopesFromContext(ctx)
	if len(scopes) == 0 || len(accounts) == 0 {
		return accounts
	}
	filtered := make([]Account, 0, len(accounts))
	for i := range accounts {
		if MatchesPoolScopes(ctx, &accounts[i]) {
			filtered = append(filtered, accounts[i])
		}
	}
	return filtered
}
