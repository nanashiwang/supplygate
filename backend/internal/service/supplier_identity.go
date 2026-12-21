package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/coreos/go-oidc/v3/oidc"
)

// Personal connections share the site's web registrations, never another
// user's grant. Provider URLs, signing algorithms and callbacks are fixed.
var identityPlatforms = []string{PlatformOpenAI, PlatformAnthropic, PlatformGemini}
var webClientID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{2,255}$`)

type identityClient struct {
	Platform, Redirect, ID, Secret string
	Basic                          bool
}

// IdentityClientInput is write-only. It is never included in a provider listing.
type IdentityClientInput struct {
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
	Basic  bool   `json:"client_secret_basic"`
}

func (c identityClient) valid() bool {
	if c.Basic && (c.Platform != PlatformOpenAI || c.Secret == "") {
		return false
	}
	switch c.ID {
	case openai.ClientID, oauth.ClientID, geminicli.GeminiCLIOAuthClientID, "dynamic_agent_client":
		return false
	}
	if !webClientID.MatchString(c.ID) || strings.HasPrefix(c.ID, "sk-") || len(c.Secret) > 2048 ||
		strings.ContainsAny(c.Secret, "\x00\r\n\t ") || strings.HasPrefix(c.Secret, "sk-") {
		return false
	}
	switch c.Platform {
	case PlatformOpenAI, PlatformAnthropic:
		return true
	case PlatformGemini:
		return strings.HasSuffix(c.ID, ".apps.googleusercontent.com") && c.Secret != ""
	}
	return false
}

func identitySetting(platform string) string { return "supplier_identity_web_" + platform }

func identityRedirect(base, platform string) string {
	switch platform {
	case PlatformOpenAI, PlatformAnthropic:
		return base + "/" + platform
	case PlatformGemini:
		return base
	}
	return ""
}

type identityIssuer struct {
	name, algorithm string
	keys            oidc.KeySet
}

type identityRegistry struct {
	settings *SettingService
	http     *http.Client
	issuers  map[string]identityIssuer
	server   map[string]identityClient
}

func newIdentityRegistry(settings *SettingService, o *personalOAuth, google *supplyOAuth) *identityRegistry {
	if o == nil || o.redirect == "" || o.store == nil || o.repo == nil || o.vault == nil || o.vault.Encryptor == nil || settings == nil || settings.settingRepo == nil {
		return nil
	}
	client := &http.Client{Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx := oidc.ClientContext(context.Background(), client)
	r := &identityRegistry{
		settings: settings, http: client, server: map[string]identityClient{},
		issuers: map[string]identityIssuer{
			PlatformOpenAI:    {openAIWebIssuer, oidc.RS256, oidc.NewRemoteKeySet(ctx, openAIWebIssuer+"/.well-known/jwks.json")},
			PlatformAnthropic: {claudeWebIssuer, oidc.ES256, oidc.NewRemoteKeySet(ctx, claudeWebIssuer+"/jwks.json")},
			PlatformGemini:    {googleWebIssuer, oidc.RS256, oidc.NewRemoteKeySet(ctx, "https://www.googleapis.com/oauth2/v3/certs")},
		},
	}
	for id, p := range o.providers {
		// An organization billing client is not a Claude sign-in app.
		c := identityClient{Platform: id, Redirect: p.redirect, ID: p.clientID, Secret: p.secret}
		if p.mode != organizationLink && c.valid() {
			r.server[id] = c
		}
	}
	if google != nil {
		c := identityClient{Platform: PlatformGemini, Redirect: o.redirect, ID: google.clientID(), Secret: strings.TrimSpace(google.gemini.cfg.Gemini.OAuth.ClientSecret)}
		if c.valid() {
			r.server[PlatformGemini] = c
		}
	}
	return r
}

// Reuse only compatible, enabled, same-site web applications. The operator
// must allow the personal callback at the provider as well as the login URL.
func (r *identityRegistry) siteClients(values map[string]string, base string) map[string]identityClient {
	out := make(map[string]identityClient)
	sameSite := func(raw string) bool {
		u, err := url.Parse(raw)
		return err == nil && u.User == nil && u.Hostname() != "" && supplyRedirect(u.Scheme+"://"+u.Host) == base
	}
	google := r.settings.effectiveEmailOAuthConfig(values, "google")
	if google.Enabled && sameSite(google.RedirectURL) && google.AuthorizeURL == googleWebIssuer+"/o/oauth2/v2/auth" && google.TokenURL == "https://oauth2.googleapis.com/token" {
		out[PlatformGemini] = identityClient{Platform: PlatformGemini, Redirect: base, ID: google.ClientID, Secret: google.ClientSecret}
	}
	if r.settings.cfg == nil {
		return out
	}
	cfg := r.settings.cfg.OIDC
	if raw, ok := values[SettingKeyOIDCConnectEnabled]; ok {
		cfg.Enabled = raw == "true"
	}
	if !cfg.Enabled || !sameSite(firstNonEmpty(values[SettingKeyOIDCConnectRedirectURL], cfg.RedirectURL)) {
		return out
	}
	issuer := firstNonEmpty(values[SettingKeyOIDCConnectIssuerURL], cfg.IssuerURL)
	method := firstNonEmpty(values[SettingKeyOIDCConnectTokenAuthMethod], cfg.TokenAuthMethod)
	id := firstNonEmpty(values[SettingKeyOIDCConnectClientID], cfg.ClientID)
	secret := firstNonEmpty(values[SettingKeyOIDCConnectClientSecret], cfg.ClientSecret)
	if method == "none" {
		secret = ""
	} else if method != "" && (secret == "" || (method != "client_secret_post" && method != "client_secret_basic")) {
		return out
	}
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		if issuer == r.issuers[platform].name {
			out[platform] = identityClient{Platform: platform, Redirect: identityRedirect(base, platform), ID: id, Secret: secret, Basic: method == "client_secret_basic"}
		}
	}
	return out
}

// Each request gets a fresh view and its own session. The shared registry
// holds fixed JWKS caches only. Changes to site registrations need no restart.
func (s *SupplierService) identityFlow(ctx context.Context) (*personalOAuth, error) {
	r := s.identities
	if r == nil {
		return nil, errSupplyOAuthNotReady
	}
	o := *s.personal
	o.providers = make(map[string]*webProvider)
	keys := []string{SettingKeyGoogleOAuthEnabled, SettingKeyGoogleOAuthClientID, SettingKeyGoogleOAuthClientSecret, SettingKeyGoogleOAuthRedirectURL,
		SettingKeyOIDCConnectEnabled, SettingKeyOIDCConnectClientID, SettingKeyOIDCConnectClientSecret, SettingKeyOIDCConnectIssuerURL,
		SettingKeyOIDCConnectRedirectURL, SettingKeyOIDCConnectTokenAuthMethod}
	for _, id := range identityPlatforms {
		keys = append(keys, identitySetting(id))
	}
	values, err := r.settings.settingRepo.GetMultiple(ctx, keys)
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	site := r.siteClients(values, o.redirect)
	for _, id := range identityPlatforms {
		c, source := site[id], "sub2api"
		if fixed, ok := r.server[id]; ok {
			c, source = fixed, "server"
		} else if encrypted := values[identitySetting(id)]; encrypted != "" {
			plain, err := o.vault.Encryptor.Decrypt(encrypted)
			var saved identityClient
			if err != nil || json.Unmarshal([]byte(plain), &saved) != nil {
				continue
			}
			c, source = saved, "site"
		}
		if !c.valid() || c.Platform != id || c.Redirect != identityRedirect(o.redirect, id) {
			continue
		}
		issuer := r.issuers[id]
		o.providers[id] = &webProvider{platform: id, clientID: c.ID, secret: c.Secret, redirect: c.Redirect, mode: identityLink, http: r.http, source: source, useBasic: c.Basic,
			verifier: oidc.NewVerifier(issuer.name, issuer.keys, &oidc.Config{ClientID: c.ID, SupportedSigningAlgs: []string{issuer.algorithm}})}
	}
	return &o, nil
}

func (s *SupplierService) IdentityProviders(ctx context.Context, admin bool) ([]SupplyOAuthProvider, error) {
	out := []SupplyOAuthProvider{}
	if s.identities == nil {
		return out, nil
	}
	o, err := s.identityFlow(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range identityPlatforms {
		if p := o.provider(id); p != nil {
			item := SupplyOAuthProvider{Platform: id, RedirectURI: p.redirect, Mode: identityLink}
			if admin {
				item.Source = p.source
			}
			out = append(out, item)
		}
	}
	return out, nil
}

func (s *SupplierService) SetIdentityClient(ctx context.Context, platform string, input *IdentityClientInput) error {
	r := s.identities
	if r == nil {
		return errSupplyOAuthNotReady
	}
	if _, ok := r.issuers[platform]; !ok {
		return supplierAccountInvalid("不支持此授权平台")
	}
	if _, fixed := r.server[platform]; fixed {
		return supplierAccountInvalid("该网站应用由服务器配置管理")
	}
	key := identitySetting(platform)
	if input == nil {
		if err := r.settings.settingRepo.Delete(ctx, key); err != nil {
			return errSupplyOAuthStore
		}
		return nil
	}
	c := identityClient{Platform: platform, Redirect: identityRedirect(s.personal.redirect, platform), ID: strings.TrimSpace(input.ID), Secret: strings.TrimSpace(input.Secret), Basic: input.Basic}
	if !c.valid() {
		return supplierAccountInvalid("请填写服务商为本站签发的网站应用信息")
	}
	encrypted, err := s.personal.encrypt(c)
	if err != nil || r.settings.settingRepo.Set(ctx, key, encrypted) != nil {
		return errSupplyOAuthStore
	}
	return nil
}

func (s *SupplierService) StartIdentityOAuth(ctx context.Context, uid int64, platform string, consent bool) (*SupplyOAuthStart, error) {
	return s.StartIdentityOAuthForLink(ctx, uid, platform, consent, 0)
}

func (s *SupplierService) StartIdentityOAuthForLink(ctx context.Context, uid int64, platform string, consent bool, linkID int64) (*SupplyOAuthStart, error) {
	if uid < 1 || !consent {
		return nil, supplierAccountInvalid("请确认仅绑定本人账号")
	}
	o, err := s.identityFlow(ctx)
	if err != nil {
		return nil, err
	}
	p := o.provider(platform)
	if p == nil {
		return nil, errSupplyOAuthNotReady
	}
	// This second random value stays in the initiating tab and never travels
	// through a provider's redirect URL.
	p.sessionID, err = oauth.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	return o.startForLink(ctx, uid, platform, linkID)
}

func (s *SupplierService) identitySession(ctx context.Context, uid int64, platform, session, state string) (*personalOAuth, error) {
	if uid < 1 || !supplyOAuthID.MatchString(session) || !supplyOAuthID.MatchString(state) {
		return nil, errSupplyOAuthExpired
	}
	o, err := s.identityFlow(ctx)
	if err != nil {
		return nil, err
	}
	p := o.provider(platform)
	if p == nil {
		return nil, errSupplyOAuthNotReady
	}
	p.sessionID = session
	return o, nil
}

func (s *SupplierService) CancelIdentityOAuth(ctx context.Context, uid int64, platform, session, state string) error {
	o, err := s.identitySession(ctx, uid, platform, session, state)
	if err != nil {
		return err
	}
	if _, err = o.store.ReadTicket(ctx, o.provider(platform).ticketKey(uid, state), true); err != nil {
		return errSupplyOAuthStore
	}
	return nil
}

func (s *SupplierService) CompleteIdentityOAuth(ctx context.Context, uid int64, platform, session, state, code, issuer string) (*PersonalOAuthLink, error) {
	o, err := s.identitySession(ctx, uid, platform, session, state)
	if err != nil {
		return nil, err
	}
	return o.complete(ctx, uid, platform, state, code, issuer)
}
