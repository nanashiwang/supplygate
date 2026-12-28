package service

import (
	"context"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
)

const supplyGeminiGrantPrefix = "gemini."

func isGeminiSubscription(kind string) bool {
	return kind == "google_one" || kind == "code_assist"
}

func newSupplyGemini(gemini *GeminiOAuthService, store SupplyOAuthStore, vault *SupplyVault) *supplyOAuth {
	if gemini == nil || gemini.oauthClient == nil || store == nil || vault == nil || vault.Encryptor == nil {
		return nil
	}
	if _, err := geminicli.EffectiveOAuthConfig(geminicli.OAuthConfig{}, "google_one"); err != nil {
		return nil
	}
	return &supplyOAuth{gemini: gemini, store: store, vault: vault, redirect: geminicli.GeminiCLIRedirectURI, subscription: true}
}

// Subscription authorization uses an encrypted, owner-bound PKCE ticket. It
// never accepts an admin OAuth session, an identity login or an AI Studio grant.
func (s *SupplierService) StartSupplyGemini(ctx context.Context, userID int64, channel, kind, project string, consent bool) (*SupplyOAuthStart, error) {
	o := s.geminiSubscription
	if o == nil {
		return nil, errSupplyOAuthNotReady
	}
	project = strings.TrimSpace(project)
	if userID < 1 || !consent || !isGeminiSubscription(kind) || (project != "" && !supplyProjectID.MatchString(project)) {
		return nil, supplierAccountInvalid("请检查授权方式、项目 ID 和授权范围")
	}
	market, err := s.SupplyMarket(ctx)
	if err != nil {
		return nil, err
	}
	for _, q := range market.Offers {
		if q.Auth != "gemini_oauth" || q.Channel != channel || q.Platform != PlatformGemini || q.Mode != SupplyModeSubscription {
			continue
		}
		state, err := geminicli.GenerateState()
		if err != nil {
			return nil, errSupplyOAuthStore
		}
		verifier, err := geminicli.GenerateCodeVerifier()
		if err != nil {
			return nil, errSupplyOAuthStore
		}
		raw, err := geminicli.BuildAuthorizationURL(geminicli.OAuthConfig{}, state, geminicli.GenerateCodeChallenge(verifier), o.redirect, project, kind)
		if err != nil {
			return nil, errSupplyOAuthNotReady
		}
		ticket := supplyOAuthTicket{Verifier: verifier, Channel: channel, Tokens: supplyOAuthTokens{ClientID: o.clientID(), OAuthType: kind, Project: project}}
		if _, err = o.save(ctx, userID, "state", state, ticket, supplyOAuthStateTTL); err != nil {
			return nil, err
		}
		return &SupplyOAuthStart{URL: raw, State: state}, nil
	}
	return nil, ErrSupplyQuoteUnavailable
}

func (s *SupplierService) CompleteSupplyGemini(ctx context.Context, userID int64, state, code string) (*SupplyOAuthResult, error) {
	o := s.geminiSubscription
	code = strings.TrimSpace(code)
	if code == "" || len(code) > 4096 || strings.ContainsAny(code, " \t\r\n") {
		return nil, errSupplyOAuthExchange
	}
	t, err := o.read(ctx, userID, "state", state, true)
	if err != nil {
		return nil, err
	}
	session := &geminicli.OAuthSession{State: state, CodeVerifier: t.Verifier, RedirectURI: o.redirect, ProjectID: t.Tokens.Project, OAuthType: t.Tokens.OAuthType}
	info, err := o.gemini.exchangeSession(ctx, &GeminiExchangeCodeInput{Code: code, State: state}, session)
	if err != nil {
		if strings.Contains(err.Error(), "missing project_id") || strings.Contains(err.Error(), "require a project_id") {
			return nil, infraerrors.BadRequest("SUPPLY_GEMINI_PROJECT_REQUIRED", "未识别到 Google 项目，请填写项目 ID 后重新授权")
		}
		return nil, errSupplyOAuthExchange
	}
	if info == nil || info.OAuthType != t.Tokens.OAuthType || !supplyProjectID.MatchString(info.ProjectID) || strings.TrimSpace(info.AccessToken) == "" || strings.TrimSpace(info.RefreshToken) == "" {
		return nil, errSupplyOAuthExchange
	}
	id, err := geminicli.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	ttl := min(supplyOAuthGrantTTL, time.Until(time.Unix(info.ExpiresAt-60, 0)))
	if ttl <= 0 {
		return nil, errSupplyOAuthExpired
	}
	tokens := supplyOAuthTokens{ClientID: o.clientID(), Project: info.ProjectID, Access: info.AccessToken, Refresh: info.RefreshToken, ExpiresAt: info.ExpiresAt, OAuthType: info.OAuthType, PlanType: info.TierID}
	until, err := o.save(ctx, userID, "grant", id, supplyOAuthTicket{Channel: t.Channel, Tokens: tokens}, ttl)
	if err != nil {
		return nil, err
	}
	return &SupplyOAuthResult{GrantID: supplyGeminiGrantPrefix + id, Project: info.ProjectID, ExpiresAt: until}, nil
}

func (s *SupplierService) readGeminiGrant(ctx context.Context, userID int64, id string, consume bool) (*supplyOAuthTicket, error) {
	if raw, ok := strings.CutPrefix(id, supplyGeminiGrantPrefix); ok {
		return s.geminiSubscription.read(ctx, userID, "grant", raw, consume)
	}
	return s.oauth.read(ctx, userID, "grant", id, consume)
}
