package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
)

const (
	openAIResource   = "https://api.openai.com/v1"
	claudeResource   = "https://api.anthropic.com/v1"
	claudeAPIVersion = "2026-10-21"
)

// Never surface provider error bodies, which may contain sensitive fields.
func (p *webProvider) request(ctx context.Context, method, target, bearer string, data any) (*http.Response, error) {
	var body io.Reader
	var kind string
	switch v := data.(type) {
	case nil:
	case url.Values:
		body = strings.NewReader(v.Encode())
		kind = "application/x-www-form-urlencoded"
	default:
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, errPersonalProvider
		}
		body = bytes.NewReader(raw)
		kind = "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, errPersonalProvider
	}
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	} else if p.useBasic && target == openAIWebIssuer+"/api/accounts/oauth/token" {
		req.SetBasicAuth(url.QueryEscape(p.clientID), url.QueryEscape(p.secret))
	}
	if strings.HasPrefix(target, claudeResource+"/") {
		req.Header.Set("anthropic-version", claudeAPIVersion)
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, errPersonalProvider
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, errPersonalProvider
	}
	return resp, nil
}

func (p *webProvider) call(ctx context.Context, method, target, bearer string, data, out any) error {
	res, err := p.request(ctx, method, target, bearer, data)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if out == nil {
		if res.StatusCode != http.StatusOK {
			return errPersonalProvider
		}
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || len(raw) >= 1<<20 || json.Unmarshal(raw, out) != nil {
		return errPersonalProvider
	}
	return nil
}

func (p *webProvider) clientForm() url.Values {
	v := url.Values{"client_id": {p.clientID}}
	if p.secret != "" && !p.useBasic {
		v.Set("client_secret", p.secret)
	}
	return v
}

// A rotating operator credential is read only for customer registration. It
// is never used for inference and is never returned to the browser.
func (p *webProvider) createClaudeProfile(ctx context.Context, uid int64) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	f, err := os.Open(p.operatorFile)
	if err != nil {
		return "", errPersonalProvider
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(data) > 65536 || len(strings.TrimSpace(string(data))) == 0 {
		return "", errPersonalProvider
	}
	ref := fmt.Sprintf("starpool_%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%d", p.clientID, uid))))
	payload := map[string]any{"name": "StarPool " + ref[9:21], "external_user_details": map[string]string{"reference_id": ref}}
	var profile struct {
		ID string `json:"id"`
	}
	if p.call(ctx, http.MethodPost, claudeResource+"/user_profiles", strings.TrimSpace(string(data)), payload, &profile) != nil || !claudeProfileID.MatchString(profile.ID) {
		return "", errPersonalProvider
	}
	return profile.ID, nil
}

func (p *webProvider) claudeApproval(ctx context.Context, t *personalTicket, state string) (string, error) {
	data := p.clientForm()
	data.Set("response_type", "code")
	data.Set("redirect_uri", p.redirect)
	data.Set("state", state)
	data.Set("code_challenge", oauth.GenerateCodeChallenge(t.Verifier))
	data.Set("code_challenge_method", "S256")
	if p.mode == identityLink {
		data.Set("scope", "openid")
		data.Set("nonce", t.Nonce)
	} else {
		data.Set("scope", "billing:attribution offline_access")
		data.Set("connection_type", "organization_shared")
		data.Set("connection_auth_target", "platform")
		data.Set("user_profile_id", t.Profile)
	}
	var par struct {
		URI       string `json:"request_uri"`
		ExpiresIn int    `json:"expires_in"`
	}
	if p.call(ctx, http.MethodPost, claudeWebHost+"/v1/oauth/par", "", data, &par) != nil || par.ExpiresIn <= 0 || len(par.URI) > 2048 || strings.TrimSpace(par.URI) == "" {
		return "", errPersonalProvider
	}
	return claudeWebHost + "/oauth/authorize?" + (url.Values{"request_uri": {par.URI}, "client_id": {p.clientID}}).Encode(), nil
}

type webToken struct {
	ID           string `json:"id_token"`
	Access       string `json:"access_token"`
	Refresh      string `json:"refresh_token"`
	Kind         string `json:"token_type"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
	ConnectionID string `json:"connection_id"`
}

func (p *webProvider) token(ctx context.Context, v url.Values) (*webToken, error) {
	endpoint := claudeWebHost + "/v1/oauth/token"
	if p.platform == PlatformGemini {
		endpoint = "https://oauth2.googleapis.com/token"
	}
	if p.platform == PlatformOpenAI {
		endpoint = openAIWebIssuer + "/api/accounts/oauth/token"
		if p.mode == planLink {
			v.Set("resource", openAIResource)
		}
	}
	var t webToken
	if p.call(ctx, http.MethodPost, endpoint, "", v, &t) != nil {
		return nil, errSupplyOAuthExchange
	}
	return &t, nil
}

func hasPlanGrant(scope string) bool {
	fields := strings.Fields(scope)
	for _, s := range fields {
		switch s {
		case "openid", "profile", "email", "offline_access", "resource.invoke", "chatgpt.tokens.use.direct":
		default:
			return false
		}
	}
	return slices.Contains(fields, "resource.invoke") && slices.Contains(fields, "chatgpt.tokens.use.direct")
}

// A token response may omit scope when it matches the request. Google
// expands "email" into a URI. Never accept a grant for project or model use.
func (p *webProvider) identityResponse(t *webToken) bool {
	if t.Refresh != "" || t.ConnectionID != "" {
		return false
	}
	if t.Scope == "" {
		return true
	}
	fields := strings.Fields(t.Scope)
	for _, field := range fields {
		switch field {
		case "openid":
		case "email":
			if p.platform == PlatformAnthropic {
				return false
			}
		case "profile":
			if p.platform != PlatformOpenAI {
				return false
			}
		case "https://www.googleapis.com/auth/userinfo.email":
			if p.platform != PlatformGemini {
				return false
			}
		default:
			return false
		}
	}
	return slices.Contains(fields, "openid")
}

func (p *webProvider) exchange(ctx context.Context, g *personalGrant, t *personalTicket, code string) error {
	v := p.clientForm()
	v.Set("grant_type", "authorization_code")
	v.Set("code", code)
	v.Set("code_verifier", t.Verifier)
	v.Set("redirect_uri", p.redirect)
	res, err := p.token(ctx, v)
	if err != nil {
		return err
	}
	if p.platform == PlatformOpenAI || p.mode == identityLink {
		if p.verifier == nil || (p.mode == identityLink && !p.identityResponse(res)) {
			return errSupplyOAuthExchange
		}
		id, err := p.verifier.Verify(ctx, res.ID)
		if err != nil || id.Subject == "" || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) ||
			t.Nonce == "" || id.Nonce != t.Nonce || (id.AccessTokenHash != "" && id.VerifyAccessToken(res.Access) != nil) {
			return errSupplyOAuthExchange
		}
		var claims struct {
			Azp string `json:"azp"`
		}
		if id.Claims(&claims) != nil || ((len(id.Audience) > 1 || claims.Azp != "") && claims.Azp != p.clientID) {
			return errSupplyOAuthExchange
		}
		issuer := id.Issuer
		if p.platform == PlatformGemini {
			// Google's two accepted issuer representations identify the same user.
			issuer = googleWebIssuer
		}
		g.Binding = fmt.Sprintf("%x", sha256.Sum256([]byte(issuer+"\n"+p.clientID+"\n"+id.Subject)))
		// Users can opt out of plan use during sign-in. Never infer access
		// from identity or a successful HTTP status. Discard unneeded tokens.
		if p.mode != planLink || !hasPlanGrant(res.Scope) {
			g.Mode = identityLink
			return nil
		}
	} else {
		if !claudeConnectionID.MatchString(res.ConnectionID) || !claudeProfileID.MatchString(t.Profile) {
			return errSupplyOAuthExchange
		}
		g.Binding = fmt.Sprintf("%x", sha256.Sum256([]byte(p.clientID+"\n"+t.Profile)))
		g.ConnectionID = res.ConnectionID
	}
	return g.setToken(res, false)
}

func (g *personalGrant) setToken(t *webToken, refresh bool) error {
	if !strings.EqualFold(t.Kind, "bearer") || strings.TrimSpace(t.Access) == "" || t.ExpiresIn <= 60 || t.ExpiresIn > 3600 ||
		strings.TrimSpace(t.Refresh) == "" || (refresh && t.Refresh == g.Refresh) {
		return errSupplyOAuthExchange
	}
	switch g.Mode {
	case organizationLink:
		if t.Scope != "workspace:inference" || (refresh && t.ConnectionID != "") {
			return errSupplyOAuthExchange
		}
	case planLink:
		if (!refresh || t.Scope != "") && !hasPlanGrant(t.Scope) {
			return errSupplyOAuthExchange
		}
	default:
		return errSupplyOAuthExchange
	}
	g.Refresh = t.Refresh
	g.Access = t.Access
	g.ExpiresAt = time.Now().Unix() + t.ExpiresIn
	return nil
}

func (p *webProvider) refresh(ctx context.Context, g *personalGrant) error {
	v := p.clientForm()
	v.Set("grant_type", "refresh_token")
	v.Set("refresh_token", g.Refresh)
	t, err := p.token(ctx, v)
	if err != nil || g.setToken(t, true) != nil {
		return errPersonalInactive
	}
	return nil
}

func (p *webProvider) revoke(ctx context.Context, g *personalGrant) bool {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	v := p.clientForm()
	if p.platform == PlatformAnthropic {
		if !claudeConnectionID.MatchString(g.ConnectionID) {
			return false
		}
		v.Set("connection_id", g.ConnectionID)
		var result struct {
			IDs []string `json:"revoked_connection_ids"`
		}
		return p.call(ctx, http.MethodPost, claudeWebHost+"/v1/oauth/revoke", "", v, &result) == nil &&
			slices.Contains(result.IDs, g.ConnectionID)
	}
	if g.Refresh == "" {
		return false
	}
	v.Set("token_type_hint", "refresh_token")
	v.Set("token", g.Refresh)
	return p.call(ctx, http.MethodPost, openAIWebIssuer+"/api/accounts/oauth/revoke", "", v, nil) == nil
}
