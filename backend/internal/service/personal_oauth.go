package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/coreos/go-oidc/v3/oidc"
)

const (
	identityLink     = "identity"
	planLink         = "plan"
	organizationLink = "organization"
	openAIWebIssuer  = "https://auth.openai.com"
	googleWebIssuer  = "https://accounts.google.com"
	claudeWebIssuer  = "https://identity.anthropic.com/users"
	claudeWebHost    = "https://auth.claude.com"
)

var (
	ErrPersonalLinkChanged = infraerrors.Conflict("OAUTH_LINK_CHANGED", "连接已变更或正在使用中，请刷新后重试")
	errPersonalInactive    = infraerrors.Forbidden("OAUTH_LINK_INACTIVE", "此连接未获调用权限或授权已失效")
	errPersonalProvider    = infraerrors.ServiceUnavailable("OAUTH_PROVIDER_FAILED", "服务商未能完成这次请求，请检查授权和可用额度")
	claudeProfileID        = regexp.MustCompile(`^uprof_[a-zA-Z0-9]{4,100}$`)
	claudeConnectionID     = regexp.MustCompile(`^ocon_[a-zA-Z0-9]{4,100}$`)
)

// These records have no account/group ID. Only a signed-in link owner can
// start a request. The public gateway and the admin approval API have no path
// to the access token or to a caller-supplied upstream URL.
type PersonalOAuthLink struct {
	ID           int64      `json:"id"`
	UserID       int64      `json:"user_id"`
	Platform     string     `json:"platform"`
	Mode         string     `json:"mode"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	Requests     int64      `json:"requests"`
	InputTokens  int64      `json:"input_tokens"`
	OutputTokens int64      `json:"output_tokens"`
	Binding      string     `json:"-"`
	Sealed       string     `json:"-"`
}

type PersonalOAuthRepository interface {
	ClaudeProfile(ctx context.Context, userID int64, clientID string, create func() (string, error)) (string, error)
	AddLink(context.Context, *PersonalOAuthLink) error
	ListLinks(ctx context.Context, owner int64, status string, limit, offset int) ([]PersonalOAuthLink, int, error)
	ReviewLink(ctx context.Context, id, reviewerID int64, approve bool) (*PersonalOAuthLink, error)
	RemoveLink(ctx context.Context, id, userID int64) (*PersonalOAuthLink, error)
	ClaimLink(ctx context.Context, id, userID int64, lease string) (*PersonalOAuthLink, error)
	SaveLinkGrant(ctx context.Context, id, userID int64, lease, sealed string) error
	FinishLink(ctx context.Context, id, userID int64, lease string, usage *PersonalOAuthAnswer) error
}

type personalOAuth struct {
	store     SupplyOAuthStore
	vault     *SupplyVault
	repo      PersonalOAuthRepository
	redirect  string
	providers map[string]*webProvider
}

type webProvider struct {
	platform, clientID, secret, redirect, mode string
	sessionID, source                          string
	useBasic                                   bool
	operatorFile                               string
	http                                       *http.Client
	verifier                                   *oidc.IDTokenVerifier
}

func newPersonalOAuth(store SupplyOAuthStore, vault *SupplyVault, repo PersonalOAuthRepository, site string) *personalOAuth {
	o := &personalOAuth{store: store, vault: vault, repo: repo, redirect: supplyRedirect(site), providers: map[string]*webProvider{}}
	if o.redirect == "" || store == nil || repo == nil || vault == nil || vault.Encryptor == nil {
		return o
	}
	// Both the callback and all provider endpoints are fixed on the server.
	// Never use the native Codex or Claude Code clients on behalf of a website.
	env := func(name string) string { return strings.TrimSpace(os.Getenv("STARPOOL_" + name)) }
	client := &http.Client{Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if id := env("OPENAI_CLIENT_ID"); id != "" && id != openai.ClientID && id != "dynamic_agent_client" {
		p := &webProvider{platform: PlatformOpenAI, clientID: id, secret: env("OPENAI_CLIENT_SECRET"),
			mode: identityLink, redirect: o.redirect + "/openai", http: client}
		if strings.EqualFold(env("OPENAI_PLAN_USAGE"), "true") {
			p.mode = planLink
		}
		ctx := oidc.ClientContext(context.Background(), client)
		keys := oidc.NewRemoteKeySet(ctx, openAIWebIssuer+"/.well-known/jwks.json")
		p.verifier = oidc.NewVerifier(openAIWebIssuer, keys, &oidc.Config{ClientID: id, SupportedSigningAlgs: []string{oidc.RS256}})
		o.providers[p.platform] = p
	}
	id, secret, operatorFile := env("CLAUDE_CLIENT_ID"), env("CLAUDE_CLIENT_SECRET"), env("CLAUDE_OPERATOR_TOKEN_FILE")
	if id != "" && id != oauth.ClientID {
		// An ordinary Claude identity has no organization, customer profile
		// or billing grant. Never downgrade a broken billing configuration.
		if operatorFile == "" {
			ctx := oidc.ClientContext(context.Background(), client)
			keys := oidc.NewRemoteKeySet(ctx, claudeWebIssuer+"/jwks.json")
			o.providers[PlatformAnthropic] = &webProvider{platform: PlatformAnthropic, clientID: id, secret: secret,
				mode: identityLink, redirect: o.redirect + "/anthropic", http: client,
				verifier: oidc.NewVerifier(claudeWebIssuer, keys, &oidc.Config{ClientID: id, SupportedSigningAlgs: []string{oidc.ES256}})}
		} else if info, err := os.Stat(operatorFile); err == nil && secret != "" && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= 65536 {
			o.providers[PlatformAnthropic] = &webProvider{platform: PlatformAnthropic, clientID: id, secret: secret,
				mode: organizationLink, operatorFile: operatorFile, redirect: o.redirect + "/anthropic", http: client}
		}
	}
	return o
}

func (o *personalOAuth) provider(platform string) *webProvider {
	if o == nil {
		return nil
	}
	return o.providers[platform]
}

type personalTicket struct {
	ReverifyID                          int64
	Key, Verifier, Nonce, Mode, Profile string
	Until                               time.Time
}

func (p *webProvider) ticketKey(uid int64, state string) string {
	if p.sessionID != "" {
		state += "\n" + p.sessionID
	}
	return fmt.Sprintf("supply:web:v1:%d:%s:%x", uid, p.platform, sha256.Sum256([]byte(p.clientID+"\n"+p.redirect+"\n"+state)))
}

func (o *personalOAuth) start(ctx context.Context, uid int64, platform string) (*SupplyOAuthStart, error) {
	return o.startForLink(ctx, uid, platform, 0)
}

func (o *personalOAuth) startForLink(ctx context.Context, uid int64, platform string, requestedID int64) (*SupplyOAuthStart, error) {
	p := o.provider(platform)
	if p == nil {
		return nil, errSupplyOAuthNotReady
	}
	existing, _, err := o.repo.ListLinks(ctx, uid, "active", 3, 0)
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	var reverifyID int64
	for _, l := range existing {
		if l.Platform == platform {
			if l.Mode != identityLink || l.Status != identityLink || p.mode != identityLink || l.ID <= 0 || l.ID != requestedID || l.UserID != uid {
				return nil, ErrPersonalLinkChanged
			}
			reverifyID = l.ID
		}
	}
	if requestedID != reverifyID {
		return nil, ErrPersonalLinkChanged
	}
	state, err := oauth.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	t := personalTicket{Key: p.ticketKey(uid, state), Mode: p.mode, ReverifyID: reverifyID}
	var target string
	if p.mode != organizationLink {
		t.Nonce, err = oauth.GenerateState()
		if err != nil {
			return nil, errSupplyOAuthStore
		}
	}
	t.Verifier, err = oauth.GenerateCodeVerifier()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	if platform == PlatformOpenAI || platform == PlatformGemini {
		q := url.Values{"response_type": {"code"}, "client_id": {p.clientID}, "redirect_uri": {p.redirect},
			"state": {state}, "nonce": {t.Nonce}, "code_challenge": {oauth.GenerateCodeChallenge(t.Verifier)},
			"code_challenge_method": {"S256"}, "scope": {"openid profile email"}}
		if platform == PlatformGemini {
			q.Set("scope", "openid email")
			q.Set("access_type", "online")
			q.Set("include_granted_scopes", "false")
			target = googleWebIssuer + "/o/oauth2/v2/auth?" + q.Encode()
		} else {
			if p.mode == planLink {
				q.Set("scope", "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct")
				q.Set("resource", openAIResource)
			}
			target = openAIWebIssuer + "/api/accounts/authorize?" + q.Encode()
		}
	} else {
		if p.mode == organizationLink {
			t.Profile, err = o.repo.ClaudeProfile(ctx, uid, p.clientID, func() (string, error) { return p.createClaudeProfile(ctx, uid) })
			if err != nil || !claudeProfileID.MatchString(t.Profile) {
				return nil, errPersonalProvider
			}
		}
		target, err = p.claudeApproval(ctx, &t, state)
		if err != nil {
			return nil, err
		}
	}
	t.Until = time.Now().Add(supplyOAuthStateTTL)
	blob, err := o.encrypt(t)
	if err != nil {
		return nil, err
	}
	if ok, err := o.store.CreateTicket(ctx, t.Key, blob, supplyOAuthStateTTL); err != nil || !ok {
		return nil, errSupplyOAuthStore
	}
	return &SupplyOAuthStart{URL: target, State: state, SessionID: p.sessionID}, nil
}

func (o *personalOAuth) encrypt(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", errSupplyOAuthStore
	}
	blob, err := o.vault.Encryptor.Encrypt(string(raw))
	if err != nil || blob == "" {
		return "", errSupplyOAuthStore
	}
	return blob, nil
}

type personalGrant struct {
	Owner                             int64
	Platform, ClientID, Binding, Mode string
	Access, Refresh, ConnectionID     string
	ExpiresAt                         int64
}

func (s *SupplierService) CompletePersonalOAuth(ctx context.Context, uid int64, platform, state, code, issuer string) (*PersonalOAuthLink, error) {
	return s.personal.complete(ctx, uid, platform, state, code, issuer)
}

func (o *personalOAuth) complete(ctx context.Context, uid int64, platform, state, code, issuer string) (*PersonalOAuthLink, error) {
	p := o.provider(platform)
	if p == nil {
		return nil, errSupplyOAuthNotReady
	}
	if uid <= 0 || !supplyOAuthID.MatchString(state) || strings.TrimSpace(code) == "" || len(code) > 4096 ||
		(platform == PlatformAnthropic && issuer != claudeWebIssuer) ||
		(platform == PlatformGemini && issuer != "" && issuer != googleWebIssuer) ||
		(platform == PlatformOpenAI && issuer != "" && issuer != openAIWebIssuer) {
		return nil, errSupplyOAuthExpired
	}
	key := p.ticketKey(uid, state)
	blob, err := o.store.ReadTicket(ctx, key, true)
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	if blob == "" {
		return nil, errSupplyOAuthExpired
	}
	plain, err := o.vault.Encryptor.Decrypt(blob)
	var t personalTicket
	if err != nil || json.Unmarshal([]byte(plain), &t) != nil || t.Key != key || t.Mode != p.mode || !time.Now().Before(t.Until) || t.Verifier == "" {
		return nil, errSupplyOAuthExpired
	}
	g := &personalGrant{Owner: uid, Platform: platform, ClientID: p.clientID, Mode: p.mode}
	if err := p.exchange(ctx, g, &t, code); err != nil {
		return nil, err
	}
	link := &PersonalOAuthLink{UserID: uid, Platform: platform, Mode: g.Mode, Binding: g.Binding, Status: "pending"}
	if g.Mode == identityLink {
		// An identity assertion never becomes an inference grant.
		link.Status = identityLink
		link.ID = t.ReverifyID
	} else {
		link.Sealed, err = o.encrypt(g)
		if err != nil {
			return nil, err
		}
	}
	if err = o.repo.AddLink(ctx, link); err != nil {
		return nil, err
	}
	return link, nil
}

func (s *SupplierService) MyOAuthLinks(ctx context.Context, uid int64) ([]PersonalOAuthLink, error) {
	if uid <= 0 || s.personal == nil {
		return nil, errPersonalInactive
	}
	rows, _, err := s.personal.repo.ListLinks(ctx, uid, "mine", 10, 0)
	return rows, err
}

func (s *SupplierService) AdminOAuthLinks(ctx context.Context, status string, page int) ([]PersonalOAuthLink, int, error) {
	switch status {
	case "", "approved", "pending", "identity", "disconnected", "rejected":
	default:
		return nil, 0, supplierAccountInvalid("无效的连接状态")
	}
	if page < 1 || page > 1000000 {
		return nil, 0, supplierAccountInvalid("无效的页码")
	}
	return s.personal.repo.ListLinks(ctx, 0, status, 20, (page-1)*20)
}

func (s *SupplierService) OAuthCallbackBase() string {
	if s.personal == nil {
		return ""
	}
	return s.personal.redirect
}

func (o *personalOAuth) open(l *PersonalOAuthLink) (*personalGrant, *webProvider, error) {
	p := o.provider(l.Platform)
	if p == nil || l.Sealed == "" || l.Mode != p.mode || l.Mode == identityLink {
		return nil, nil, errPersonalInactive
	}
	raw, err := o.vault.Encryptor.Decrypt(l.Sealed)
	var g personalGrant
	if err != nil || json.Unmarshal([]byte(raw), &g) != nil || g.Owner != l.UserID || g.Binding != l.Binding || g.Platform != l.Platform || g.Mode != l.Mode || g.ClientID != p.clientID || g.Access == "" {
		return nil, nil, errPersonalInactive
	}
	return &g, p, nil
}

func (s *SupplierService) ReviewOAuthLink(ctx context.Context, id, reviewerID int64, approve bool) (bool, error) {
	if id < 1 || reviewerID < 1 {
		return false, errPersonalInactive
	}
	link, err := s.personal.repo.ReviewLink(ctx, id, reviewerID, approve)
	if err != nil || approve {
		return false, err
	}
	return s.personal.revoke(ctx, link), nil
}

func (s *SupplierService) DisconnectOAuthLink(ctx context.Context, id, uid int64) (bool, error) {
	if id < 1 || uid < 1 {
		return false, errPersonalInactive
	}
	link, err := s.personal.repo.RemoveLink(ctx, id, uid)
	if err != nil {
		return false, err
	}
	return s.personal.revoke(ctx, link), nil
}

func (o *personalOAuth) revoke(ctx context.Context, l *PersonalOAuthLink) bool {
	if l.Mode == identityLink {
		return false
	}
	g, p, err := o.open(l)
	if err != nil {
		return false
	}
	return p.revoke(ctx, g)
}
