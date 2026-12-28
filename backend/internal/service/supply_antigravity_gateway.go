package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
)

// supplyAccessToken resolves a sealed Antigravity supplier grant. Like the
// Gemini project path it never writes plaintext credentials and ignores the
// ordinary token cache; withdrawal and renewal are checked against the row.
func (p *AntigravityTokenProvider) supplyAccessToken(ctx context.Context, a *Account) (string, error) {
	if a.SupplierID == nil || *a.SupplierID < 1 || a.Platform != PlatformAntigravity || a.Type != AccountTypeOAuth ||
		a.GetCredential("base_url") != supplyAntigravityBaseURL {
		return "", errSupplyOAuthInactive
	}
	proxyURL, err := a.antigravitySupplyProxyURL()
	if err != nil {
		return "", err
	}
	if a.ID == 0 {
		g := a.supplyPreflight
		if g == nil || g.OAuthType != "antigravity" || g.ExpiresAt <= time.Now().Unix() || g.Access == "" {
			return "", errSupplyOAuthInactive
		}
		return g.Access, nil
	}
	accounts, ok := p.accountRepo.(supplyOAuthAccounts)
	if !ok || p.antigravityOAuthService == nil || !antigravity.Configured() {
		return "", errSupplyOAuthInactive
	}
	current, err := accounts.LoadSupplyOAuth(ctx, a.ID)
	if err != nil || current == nil || !current.IsSchedulable() || current.SupplierID == nil ||
		*current.SupplierID != *a.SupplierID || !slices.Equal(current.SupportedModels, a.SupportedModels) {
		return "", errSupplyOAuthInactive
	}
	currentURL, err := current.antigravitySupplyProxyURL()
	if err != nil || currentURL != proxyURL || (current.ProxyID == nil) != (a.ProxyID == nil) || (a.ProxyID != nil && *a.ProxyID != *current.ProxyID) {
		return "", errSupplyOAuthInactive
	}
	grant := current.openSupplyOAuth()
	if grant == nil || grant.OAuthType != "antigravity" || grant.Project != a.GetCredential("project_id") {
		return "", errSupplyOAuthInactive
	}
	if grant.ExpiresAt > time.Now().Add(time.Minute).Unix() {
		return grant.Access, nil
	}

	sealed := current.GetCredential(sealedSupplyKey)
	value, err, _ := p.supplyRefresh.Do(fmt.Sprintf("%d:%s", a.ID, sealed), func() (any, error) {
		refresh := p.supplyRefreshToken
		if refresh == nil {
			refresh = func(ctx context.Context, refreshToken, proxyURL string) (*AntigravityTokenInfo, error) {
				return p.antigravityOAuthService.refreshTokenWithSeed(ctx, refreshToken, proxyURL, current.AntigravityFingerprintSeed())
			}
		}
		resp, err := refresh(ctx, grant.Refresh, proxyURL)
		if err != nil || resp == nil || strings.TrimSpace(resp.AccessToken) == "" {
			return "", errSupplyOAuthInactive
		}
		grant.Access = resp.AccessToken
		if strings.TrimSpace(resp.RefreshToken) != "" {
			grant.Refresh = resp.RefreshToken
		}
		if strings.TrimSpace(resp.TokenType) != "" {
			grant.TokenType = strings.TrimSpace(resp.TokenType)
		}
		expiresAt := time.Now().Unix() + resp.ExpiresIn - 300
		if expiresAt <= time.Now().Unix()+30 {
			expiresAt = time.Now().Unix() + 30
		}
		grant.ExpiresAt = expiresAt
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
