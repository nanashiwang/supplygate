package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
)

// The generic OAuth refresh path writes plain credentials and caches by
// account ID. Neither behavior is safe for supplier grants or ID=0 preflights.
type supplyOAuthAccounts interface {
	LoadSupplyOAuth(context.Context, int64) (*Account, error)
	RenewSupplyOAuth(context.Context, int64, int64, string, map[string]any) error
}

var errSupplyOAuthInactive = errors.New("gemini project authorization unavailable")

func (p *GeminiTokenProvider) supplyAccessToken(ctx context.Context, a *Account) (string, error) {
	if a.SupplierID == nil || *a.SupplierID < 1 || a.ProxyID != nil || a.Proxy != nil {
		return "", errSupplyOAuthInactive
	}
	kind := a.GeminiOAuthType()
	subscription := isGeminiSubscription(kind)
	project := a.GetCredential("supply_quota_project")
	if subscription {
		if project != "" || a.GetCredential("base_url") != geminicli.GeminiCliBaseURL || a.SupplyMode() != SupplyModeSubscription || a.SupplyChannel() == "" {
			return "", errSupplyOAuthInactive
		}
		project = a.GetCredential("project_id")
	} else if kind != "ai_studio" || a.GetGeminiBaseURL(geminicli.AIStudioBaseURL) != geminicli.AIStudioBaseURL || a.GetCredential("project_id") != "" {
		return "", errSupplyOAuthInactive
	}
	if !supplyProjectID.MatchString(project) {
		return "", errSupplyOAuthInactive
	}
	if a.ID == 0 {
		g := a.supplyPreflight
		if g == nil || (subscription && (g.OAuthType != kind || g.ClientID != geminicli.GeminiCLIOAuthClientID)) || g.Project != project || g.ExpiresAt <= time.Now().Unix() || g.Access == "" {
			return "", errSupplyOAuthInactive
		}
		return g.Access, nil
	}
	accounts, ok := p.accountRepo.(supplyOAuthAccounts)
	if !ok || p.geminiOAuthService == nil || p.geminiOAuthService.cfg == nil || (!subscription && !p.geminiOAuthService.GetOAuthConfig().AIStudioOAuthEnabled) {
		return "", errSupplyOAuthInactive
	}
	// Recheck revocation on the primary row even for a cached scheduler snapshot.
	current, err := accounts.LoadSupplyOAuth(ctx, a.ID)
	if err != nil || current == nil || !current.IsSchedulable() || current.SupplierID == nil ||
		*current.SupplierID != *a.SupplierID || !slices.Equal(current.SupportedModels, a.SupportedModels) {
		return "", errSupplyOAuthInactive
	}
	grant := current.openSupplyOAuth()
	expectedClient := strings.TrimSpace(p.geminiOAuthService.cfg.Gemini.OAuth.ClientID)
	if subscription {
		expectedClient = geminicli.GeminiCLIOAuthClientID
	}
	if grant == nil || grant.Project != project || grant.ClientID != expectedClient || current.GeminiOAuthType() != kind ||
		current.SupplyMode() != a.SupplyMode() || current.SupplyChannel() != a.SupplyChannel() {
		return "", errSupplyOAuthInactive
	}
	if grant.ExpiresAt > time.Now().Add(time.Minute).Unix() {
		return grant.Access, nil
	}

	// Never reuse the ordinary token cache or use the built-in OAuth client
	// as a fallback. A concurrent withdrawal must win over a slow refresh.
	sealed := current.GetCredential(sealedSupplyKey)
	value, err, _ := p.supplyRefresh.Do(fmt.Sprintf("%d:%s", a.ID, sealed), func() (any, error) {
		resp, err := p.geminiOAuthService.oauthClient.RefreshToken(ctx, kind, grant.Refresh, "")
		if err != nil || resp == nil {
			return "", errSupplyOAuthInactive
		}
		if subscription {
			if strings.TrimSpace(resp.AccessToken) == "" || resp.ExpiresIn <= 60 || resp.ExpiresIn > 86400 {
				return "", errSupplyOAuthInactive
			}
			grant.Access = resp.AccessToken
			if strings.TrimSpace(resp.RefreshToken) != "" {
				grant.Refresh = resp.RefreshToken
			}
			grant.ExpiresAt = time.Now().Unix() + resp.ExpiresIn
		} else if grant.apply(resp) != nil {
			return "", errSupplyOAuthInactive
		}
		if err := current.supplyVault.protectOAuth(current, grant); err != nil {
			return "", errSupplyOAuthInactive
		}
		if err := accounts.RenewSupplyOAuth(ctx, current.ID, *current.SupplierID, sealed, current.Credentials); err != nil {
			return "", errSupplyOAuthInactive
		}
		return grant.Access, nil
	})
	if err != nil {
		return "", err
	}
	token, ok := value.(string)
	if !ok || token == "" {
		return "", errSupplyOAuthInactive
	}
	return token, nil
}

func setGeminiOAuthHeaders(r *http.Request, a *Account, token string) {
	r.Header.Set("Authorization", "Bearer "+token)
	if a.OwnerType == AccountOwnerTypeSupplier {
		if project := strings.TrimSpace(a.GetCredential("supply_quota_project")); project != "" {
			r.Header.Set("X-Goog-User-Project", project)
		}
	}
}
