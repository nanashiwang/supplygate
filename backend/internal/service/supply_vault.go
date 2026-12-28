package service

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

// SupplyVault uses a separate key from other application secrets. Only sealed
// credentials travel through the account repositories and the scheduler.
type SupplyVault struct {
	Encryptor SecretEncryptor
}

const sealedSupplyKey = "supply_authorization_v1"

type supplyAuthorization struct {
	ProxyID    int64  `json:",omitempty"`
	Mode       string `json:",omitempty"`
	Channel    string `json:",omitempty"`
	SupplierID int64
	Platform   string
	BaseURL    string
	Models     []string
	ExpiresAt  int64
	Key        string
	OAuth      *supplyOAuthTokens `json:",omitempty"`
}

func (a *Account) supplyScope() supplyAuthorization {
	scope := supplyAuthorization{Mode: a.SupplyMode(), Channel: a.SupplyChannel(), Platform: a.Platform, Models: a.SupportedModels}
	scope.BaseURL, _ = a.Credentials["base_url"].(string)
	if a.Platform == PlatformAntigravity && a.ProxyID != nil {
		scope.ProxyID = *a.ProxyID
	}
	if a.IsAntigravitySubscriptionFallback() {
		scope.Mode = AntigravityFallbackKey
	}
	if a.SupplierID != nil {
		scope.SupplierID = *a.SupplierID
	}
	if a.ExpiresAt != nil {
		scope.ExpiresAt = a.ExpiresAt.Unix()
	}
	return scope
}

func (v *SupplyVault) protect(a *Account) error {
	if v == nil || v.Encryptor == nil {
		return infraerrors.ServiceUnavailable("SUPPLY_VAULT_UNAVAILABLE", "请管理员先配置持久化加密密钥")
	}
	scope := a.supplyScope()
	scope.Key, _ = a.Credentials["api_key"].(string)
	if a.OwnerType != AccountOwnerTypeSupplier || a.Type != AccountTypeAPIKey || scope.SupplierID < 1 || scope.Key == "" || scope.BaseURL == "" || len(scope.Models) == 0 {
		return ErrSupplierAccountInvalid
	}
	return v.seal(a, scope)
}

var fallbackModelName = regexp.MustCompile(`^gemini-[a-zA-Z0-9_.-]+$`)

// ProtectAntigravityFallback seals a platform-owned credential before it can
// be persisted or cached. Bind the destination and model list to the secret.
func (v *SupplyVault) ProtectAntigravityFallback(a *Account) error {
	if v == nil || v.Encryptor == nil {
		return infraerrors.ServiceUnavailable("SUPPLY_VAULT_UNAVAILABLE", "请管理员先配置持久化加密密钥")
	}
	if !a.IsAntigravitySubscriptionFallback() || a.ProxyID != nil || len(a.SupportedModels) == 0 {
		return ErrSupplierAccountInvalid
	}
	scope := a.supplyScope()
	scope.Key, _ = a.Credentials["api_key"].(string)
	if _, err := urlvalidator.ValidateURLFormat(scope.BaseURL, false); err != nil || strings.TrimSpace(scope.Key) == "" || strings.ContainsAny(scope.BaseURL, "@?#") {
		return ErrSupplierAccountInvalid
	}
	for _, model := range scope.Models {
		if !fallbackModelName.MatchString(model) || IsRetiredGeminiModel(a.Platform, model) {
			return ErrSupplierAccountInvalid
		}
	}
	return v.seal(a, scope)
}

func (v *SupplyVault) protectOAuth(a *Account, tokens *supplyOAuthTokens) error {
	scope := a.supplyScope()
	if v == nil || v.Encryptor == nil || tokens == nil || tokens.Access == "" || tokens.Refresh == "" ||
		a.OwnerType != AccountOwnerTypeSupplier || scope.SupplierID < 1 || a.Type != AccountTypeOAuth || len(scope.Models) == 0 {
		return ErrSupplierAccountInvalid
	}
	switch tokens.OAuthType {
	case "", "ai_studio":
		if tokens.ClientID == "" || !supplyProjectID.MatchString(tokens.Project) || a.Platform != PlatformGemini ||
			scope.BaseURL != geminicli.AIStudioBaseURL {
			return ErrSupplierAccountInvalid
		}
	case "google_one", "code_assist":
		if tokens.ClientID != geminicli.GeminiCLIOAuthClientID || !supplyProjectID.MatchString(tokens.Project) || a.Platform != PlatformGemini ||
			scope.Mode != SupplyModeSubscription || scope.Channel == "" || scope.BaseURL != geminicli.GeminiCliBaseURL {
			return ErrSupplierAccountInvalid
		}
	case "antigravity":
		if a.Platform != PlatformAntigravity || scope.BaseURL != supplyAntigravityBaseURL {
			return ErrSupplierAccountInvalid
		}
	default:
		return ErrSupplierAccountInvalid
	}
	scope.OAuth = tokens
	return v.seal(a, scope)
}

func (v *SupplyVault) seal(a *Account, scope supplyAuthorization) error {
	data, err := json.Marshal(scope)
	if err != nil {
		return err
	}
	sealed, err := v.Encryptor.Encrypt(string(data))
	if err != nil {
		return err
	}
	a.Credentials = map[string]any{"base_url": scope.BaseURL, sealedSupplyKey: sealed}
	if scope.OAuth != nil {
		if scope.OAuth.OAuthType == "antigravity" {
			// Antigravity OAuth credentials expose only non-secret routing metadata;
			// access and refresh tokens remain sealed.
			if scope.OAuth.Project != "" {
				a.Credentials["project_id"] = scope.OAuth.Project
			}
			if scope.OAuth.Email != "" {
				a.Credentials["email"] = scope.OAuth.Email
			}
			if scope.OAuth.PlanType != "" {
				a.Credentials["plan_type"] = scope.OAuth.PlanType
			}
		} else if isGeminiSubscription(scope.OAuth.OAuthType) {
			a.Credentials["oauth_type"] = scope.OAuth.OAuthType
			a.Credentials["project_id"] = scope.OAuth.Project
			a.Credentials["tier_id"] = scope.OAuth.PlanType
		} else {
			a.Credentials["oauth_type"] = "ai_studio"
			a.Credentials["supply_quota_project"] = scope.OAuth.Project
		}
	}
	a.AttachSupplyVault(v)
	return nil
}

// AttachSupplyVault restores the runtime-only dependency after DB/cache reads.
// The private field and the open key are never part of a serialized account.
func (a *Account) AttachSupplyVault(v *SupplyVault) {
	if a != nil && (a.OwnerType == AccountOwnerTypeSupplier || a.IsAntigravitySubscriptionFallback()) {
		a.supplyVault = v
	}
}

func (a *Account) openSupplyKey(sealed string) string {
	if a.Type != AccountTypeAPIKey {
		return ""
	}
	bound := a.openSupply(sealed)
	if bound == nil || bound.OAuth != nil {
		return ""
	}
	return bound.Key
}

func (a *Account) openSupplyOAuth() *supplyOAuthTokens {
	sealed, _ := a.Credentials[sealedSupplyKey].(string)
	if sealed == "" || a.Type != AccountTypeOAuth || (a.Platform != PlatformAntigravity && (a.ProxyID != nil || a.Proxy != nil)) {
		return nil
	}
	switch a.Platform {
	case PlatformGemini:
		if !a.IsSupplyGeminiSubscription() && (a.GetCredential("oauth_type") != "ai_studio" || a.GetCredential("project_id") != "" ||
			a.GetCredential("base_url") != geminicli.AIStudioBaseURL) {
			return nil
		}
	case PlatformAntigravity:
		if a.GetCredential("base_url") != supplyAntigravityBaseURL {
			return nil
		}
	default:
		return nil
	}
	bound := a.openSupply(sealed)
	if bound == nil || bound.OAuth == nil {
		return nil
	}
	if a.IsSupplyGeminiSubscription() {
		if bound.OAuth.Project != a.GetCredential("project_id") || bound.OAuth.OAuthType != a.GeminiOAuthType() ||
			bound.OAuth.ClientID != geminicli.GeminiCLIOAuthClientID {
			return nil
		}
	} else if a.Platform == PlatformGemini {
		if bound.OAuth.Project != a.GetCredential("supply_quota_project") ||
			(bound.OAuth.OAuthType != "" && bound.OAuth.OAuthType != "ai_studio") {
			return nil
		}
	} else {
		if bound.OAuth.OAuthType != "antigravity" ||
			(bound.OAuth.Project != "" && bound.OAuth.Project != a.GetCredential("project_id")) {
			return nil
		}
	}
	return bound.OAuth
}

func (a *Account) openSupply(sealed string) *supplyAuthorization {
	if a.supplyVault == nil || a.supplyVault.Encryptor == nil || (a.OwnerType != AccountOwnerTypeSupplier && !a.IsAntigravitySubscriptionFallback()) {
		return nil
	}
	if a.ApprovalStatus != AccountApprovalStatusApproved || (a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now())) {
		return nil
	}
	data, err := a.supplyVault.Encryptor.Decrypt(sealed)
	if err != nil {
		return nil
	}
	var bound supplyAuthorization
	if json.Unmarshal([]byte(data), &bound) != nil {
		return nil
	}
	scope := a.supplyScope()
	if bound.ProxyID != scope.ProxyID || bound.Mode != scope.Mode || bound.Channel != scope.Channel || bound.SupplierID != scope.SupplierID || bound.BaseURL != scope.BaseURL || bound.Platform != scope.Platform ||
		bound.ExpiresAt != scope.ExpiresAt || !slices.Equal(bound.Models, scope.Models) {
		return nil
	}
	return &bound
}

// revealSupplyKeyForComparison decrypts a supplier API key solely to compare
// whether an update/renewal replaces the underlying key, even if expired or returned.
func (v *SupplyVault) revealSupplyKeyForComparison(a *Account) string {
	if v == nil || v.Encryptor == nil || a == nil || a.OwnerType != AccountOwnerTypeSupplier || a.Type != AccountTypeAPIKey {
		return ""
	}
	sealed, _ := a.Credentials[sealedSupplyKey].(string)
	if sealed == "" {
		return ""
	}
	data, err := v.Encryptor.Decrypt(sealed)
	if err != nil {
		return ""
	}
	var bound supplyAuthorization
	if json.Unmarshal([]byte(data), &bound) != nil || bound.OAuth != nil {
		return ""
	}
	if a.SupplierID == nil || bound.SupplierID != *a.SupplierID || bound.Platform != a.Platform {
		return ""
	}
	return strings.TrimSpace(bound.Key)
}
