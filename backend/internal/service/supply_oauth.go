package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
)

// This is a web application grant for an explicitly chosen Google Cloud
// project. Do not fall back to CLI clients, Code Assist or personal sessions.
const (
	supplyOAuthScope    = "https://www.googleapis.com/auth/generative-language.retriever"
	supplyOAuthStateTTL = 5 * time.Minute
	supplyOAuthGrantTTL = 15 * time.Minute
	supplyOAuthCallback = "/supplier/oauth/callback"
)

var (
	supplyProjectID        = regexp.MustCompile("^[a-z][a-z0-9-]{4,28}[a-z0-9]$")
	supplyOAuthID          = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")
	errSupplyOAuthNotReady = infraerrors.ServiceUnavailable("SUPPLY_OAUTH_UNAVAILABLE", "本站暂未启用此平台的 OAuth，请联系管理员")
	errSupplyOAuthExpired  = infraerrors.BadRequest("SUPPLY_OAUTH_EXPIRED", "授权已失效或已使用，请重新授权")
	errSupplyOAuthExchange = infraerrors.BadRequest("SUPPLY_OAUTH_FAILED", "未能完成授权，请重新授权并确认所需权限")
	errSupplyOAuthStore    = infraerrors.ServiceUnavailable("SUPPLY_OAUTH_STORE", "授权服务暂时不可用，请稍后重试")
)

// The browser only receives a single-use reference. Both the verifier and
// the actual grant stay encrypted, including during preflight on another node.
type SupplyOAuthStore interface {
	CreateTicket(ctx context.Context, key, encrypted string, ttl time.Duration) (bool, error)
	ReadTicket(ctx context.Context, key string, consume bool) (string, error)
}

type supplyOAuth struct {
	gemini       *GeminiOAuthService
	store        SupplyOAuthStore
	vault        *SupplyVault
	redirect     string
	subscription bool
}

func supplyRedirect(frontendURL string) string {
	// Only use the operator's existing site URL. Never trust a browser Host,
	// a redirect_uri parameter or a forwarded host supplied by the client.
	redirect := strings.TrimRight(strings.TrimSpace(frontendURL), "/") + supplyOAuthCallback
	u, err := url.Parse(redirect)
	if err != nil {
		return ""
	}
	loopback := u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
	if u.Hostname() == "" || u.User != nil || u.Path != supplyOAuthCallback ||
		redirect != u.Scheme+"://"+u.Host+supplyOAuthCallback ||
		(u.Scheme != "https" && !loopback) {
		return ""
	}
	return redirect
}

func newSupplyOAuth(gemini *GeminiOAuthService, store SupplyOAuthStore, vault *SupplyVault, frontendURL string) *supplyOAuth {
	redirect := supplyRedirect(frontendURL)
	if redirect == "" || store == nil || vault == nil || vault.Encryptor == nil || gemini == nil || gemini.cfg == nil ||
		gemini.oauthClient == nil || !gemini.GetOAuthConfig().AIStudioOAuthEnabled {
		return nil
	}
	return &supplyOAuth{gemini: gemini, store: store, vault: vault, redirect: redirect}
}

type SupplyOAuthProvider struct {
	Platform    string `json:"platform"`
	RedirectURI string `json:"redirect_uri"`
	Mode        string `json:"mode,omitempty"`
	Source      string `json:"source,omitempty"`
}

func (s *SupplierService) SupplyOAuthProviders() []SupplyOAuthProvider {
	out := []SupplyOAuthProvider{}
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		if p := s.personal.provider(platform); p != nil {
			out = append(out, SupplyOAuthProvider{Platform: platform, RedirectURI: p.redirect, Mode: p.mode})
		}
	}
	if s.oauth != nil {
		out = append(out, SupplyOAuthProvider{Platform: PlatformGemini, RedirectURI: s.oauth.redirect})
	}
	return out
}

type SupplyOAuthStart struct {
	URL       string `json:"authorization_url"`
	State     string `json:"state"`
	SessionID string `json:"session_id,omitempty"`
}

type SupplyOAuthResult struct {
	GrantID   string    `json:"grant_id"`
	Project   string    `json:"project_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type supplyOAuthTokens struct {
	ClientID    string
	Project     string
	Access      string
	Refresh     string
	ExpiresAt   int64
	OAuthType   string
	Email       string
	PlanType    string
	TokenType   string
	PrivacyMode string
	// FingerprintSeed pins the stable Antigravity client identity chosen when
	// the grant was created so the saved account keeps the same fingerprint.
	FingerprintSeed string
}

type supplyOAuthTicket struct {
	AntigravityProxy *antigravityProxyBinding `json:",omitempty"`
	Channel          string
	Binding          string
	ExpiresAt        time.Time
	Verifier         string
	Tokens           supplyOAuthTokens
}

func (o *supplyOAuth) clientID() string {
	if o.subscription {
		return geminicli.GeminiCLIOAuthClientID
	}
	return strings.TrimSpace(o.gemini.cfg.Gemini.OAuth.ClientID)
}

func (o *supplyOAuth) ticketKey(userID int64, stage, id string) string {
	return fmt.Sprintf("supply:oauth:v1:%d:%s:%x", userID, stage, sha256.Sum256([]byte(o.redirect+"\n"+id)))
}

func (o *supplyOAuth) save(ctx context.Context, userID int64, stage, id string, t supplyOAuthTicket, ttl time.Duration) (time.Time, error) {
	t.Binding = o.ticketKey(userID, stage, id)
	t.ExpiresAt = time.Now().Add(ttl)
	data, err := json.Marshal(t)
	if err != nil {
		return time.Time{}, errSupplyOAuthStore
	}
	encrypted, err := o.vault.Encryptor.Encrypt(string(data))
	if err != nil {
		return time.Time{}, errSupplyOAuthStore
	}
	if ok, err := o.store.CreateTicket(ctx, t.Binding, encrypted, ttl); err != nil || !ok {
		return time.Time{}, errSupplyOAuthStore
	}
	return t.ExpiresAt, nil
}

func (o *supplyOAuth) read(ctx context.Context, userID int64, stage, id string, consume bool) (*supplyOAuthTicket, error) {
	if o == nil {
		return nil, errSupplyOAuthNotReady
	}
	if userID <= 0 || !supplyOAuthID.MatchString(id) {
		return nil, errSupplyOAuthExpired
	}
	key := o.ticketKey(userID, stage, id)
	blob, err := o.store.ReadTicket(ctx, key, consume)
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	if blob == "" {
		return nil, errSupplyOAuthExpired
	}
	plain, err := o.vault.Encryptor.Decrypt(blob)
	var t supplyOAuthTicket
	if err != nil || json.Unmarshal([]byte(plain), &t) != nil || t.Binding != key || !time.Now().Before(t.ExpiresAt) ||
		t.Tokens.ClientID != o.clientID() {
		return nil, errSupplyOAuthExpired
	}
	if o.subscription {
		if !isGeminiSubscription(t.Tokens.OAuthType) || t.Channel == "" || (stage == "state" && t.Verifier == "") ||
			((stage == "grant" || t.Tokens.Project != "") && !supplyProjectID.MatchString(t.Tokens.Project)) {
			return nil, errSupplyOAuthExpired
		}
	} else if !supplyProjectID.MatchString(t.Tokens.Project) || isGeminiSubscription(t.Tokens.OAuthType) {
		return nil, errSupplyOAuthExpired
	}
	return &t, nil
}

func (s *SupplierService) StartSupplyOAuth(ctx context.Context, userID int64, platform, project string, consent bool) (*SupplyOAuthStart, error) {
	if platform == PlatformOpenAI || platform == PlatformAnthropic {
		if userID <= 0 || !consent || project != "" {
			return nil, supplierAccountInvalid("请确认账号授权范围")
		}
		return s.personal.start(ctx, userID, platform)
	}
	if platform != PlatformGemini {
		return nil, errSupplyOAuthNotReady
	}
	return s.startProjectGrant(ctx, userID, project, consent, "")
}

func (s *SupplierService) startProjectGrant(ctx context.Context, userID int64, project string, consent bool, channel string) (*SupplyOAuthStart, error) {
	o := s.oauth
	if o == nil {
		return nil, errSupplyOAuthNotReady
	}
	if userID < 1 || !consent || !supplyProjectID.MatchString(project) {
		return nil, supplierAccountInvalid("请填写有权授权的 Google Cloud 项目 ID 并确认授权范围")
	}
	state, err := geminicli.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	verifier, err := geminicli.GenerateCodeVerifier()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	cfg := geminicli.OAuthConfig{ClientID: o.clientID(), ClientSecret: o.gemini.cfg.Gemini.OAuth.ClientSecret, Scopes: supplyOAuthScope}
	raw, err := geminicli.BuildAuthorizationURL(cfg, state, geminicli.GenerateCodeChallenge(verifier), o.redirect, "", "ai_studio")
	if err != nil {
		return nil, errSupplyOAuthNotReady
	}
	// A contributor must not carry forward unrelated permissions from another
	// authorization made with the same Google Cloud client.
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errSupplyOAuthNotReady
	}
	q := u.Query()
	q.Set("include_granted_scopes", "false")
	u.RawQuery = q.Encode()
	t := supplyOAuthTicket{Channel: channel, Verifier: verifier, Tokens: supplyOAuthTokens{ClientID: o.clientID(), Project: project}}
	if _, err := o.save(ctx, userID, "state", state, t, supplyOAuthStateTTL); err != nil {
		return nil, err
	}
	return &SupplyOAuthStart{URL: u.String(), State: state}, nil
}

// Google refresh responses can omit the previously granted scope and refresh
// token. Never accept a wider grant, even if the user has other Google scopes.
func (t *supplyOAuthTokens) apply(resp *geminicli.TokenResponse) error {
	if resp == nil || !strings.EqualFold(resp.TokenType, "bearer") || strings.TrimSpace(resp.AccessToken) == "" ||
		resp.ExpiresIn <= 60 || resp.ExpiresIn > 86400 || (strings.TrimSpace(resp.Scope) != supplyOAuthScope &&
		(resp.Scope != "" || t.Refresh == "")) {
		return errSupplyOAuthExchange
	}
	if strings.TrimSpace(resp.RefreshToken) != "" {
		t.Refresh = resp.RefreshToken
	}
	if t.Refresh == "" {
		return errSupplyOAuthExchange
	}
	t.Access = resp.AccessToken
	t.ExpiresAt = time.Now().Unix() + resp.ExpiresIn
	return nil
}

func (s *SupplierService) CompleteSupplyOAuth(ctx context.Context, userID int64, state, code string) (*SupplyOAuthResult, error) {
	if strings.TrimSpace(code) == "" || len(code) > 4096 {
		return nil, errSupplyOAuthExchange
	}
	o := s.oauth
	t, err := o.read(ctx, userID, "state", state, true)
	if err != nil {
		return nil, err
	}
	resp, err := o.gemini.oauthClient.ExchangeCode(ctx, "ai_studio", code, t.Verifier, o.redirect, "")
	if err != nil || t.Tokens.apply(resp) != nil {
		return nil, errSupplyOAuthExchange
	}
	id, err := geminicli.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	ttl := min(supplyOAuthGrantTTL, time.Until(time.Unix(t.Tokens.ExpiresAt-60, 0)))
	if ttl <= 0 {
		return nil, errSupplyOAuthExpired
	}
	until, err := o.save(ctx, userID, "grant", id, supplyOAuthTicket{Channel: t.Channel, Tokens: t.Tokens}, ttl)
	if err != nil {
		return nil, err
	}
	return &SupplyOAuthResult{GrantID: id, Project: t.Tokens.Project, ExpiresAt: until}, nil
}

func (s *SupplierService) CancelSupplyOAuth(ctx context.Context, userID int64, id string) error {
	if strings.HasPrefix(id, supplyGeminiGrantPrefix) {
		_, err := s.readGeminiGrant(ctx, userID, id, true)
		if errors.Is(err, errSupplyOAuthExpired) {
			return nil
		}
		return err
	}
	if s.oauth != nil {
		_, err := s.oauth.read(ctx, userID, "grant", id, true)
		if err == nil {
			return nil
		}
		if !errors.Is(err, errSupplyOAuthExpired) {
			return err
		}
	}
	return s.cancelAntigravityGrant(ctx, userID, id)
}
