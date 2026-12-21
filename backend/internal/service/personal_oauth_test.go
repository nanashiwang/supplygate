//go:build unit

package service

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

type privateLinkFixture struct {
	PersonalOAuthRepository
	link         *PersonalOAuthLink
	usage        *PersonalOAuthAnswer
	disconnected bool
}

func (r *privateLinkFixture) ListLinks(context.Context, int64, string, int, int) ([]PersonalOAuthLink, int, error) {
	if r.link == nil {
		return []PersonalOAuthLink{}, 0, nil
	}
	return []PersonalOAuthLink{*r.link}, 1, nil
}
func (r *privateLinkFixture) ClaudeProfile(_ context.Context, _ int64, _ string, create func() (string, error)) (string, error) {
	return create()
}
func (r *privateLinkFixture) AddLink(_ context.Context, l *PersonalOAuthLink) error {
	l.ID = 77
	r.link = l
	return nil
}
func (r *privateLinkFixture) ClaimLink(_ context.Context, id, uid int64, _ string) (*PersonalOAuthLink, error) {
	if r.disconnected || r.link.ID != id || r.link.UserID != uid || r.link.Status != "approved" {
		return nil, ErrPersonalLinkChanged
	}
	v := *r.link
	return &v, nil
}
func (r *privateLinkFixture) SaveLinkGrant(_ context.Context, _, _ int64, _, sealed string) error {
	if r.disconnected {
		return ErrPersonalLinkChanged
	}
	r.link.Sealed = sealed
	return nil
}
func (r *privateLinkFixture) FinishLink(_ context.Context, _, _ int64, _ string, u *PersonalOAuthAnswer) error {
	r.usage = u
	return nil
}
func (r *privateLinkFixture) RemoveLink(_ context.Context, _ int64, uid int64) (*PersonalOAuthLink, error) {
	if r.link.UserID != uid || r.disconnected {
		return nil, ErrPersonalLinkChanged
	}
	r.disconnected = true
	v := *r.link
	r.link.Sealed = ""
	return &v, nil
}

type personalTransport func(*http.Request) *http.Response

func (f personalTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req), nil }
func personalJSON(v any) *http.Response {
	raw, _ := json.Marshal(v)
	return &http.Response{Header: http.Header{"Content-Type": {"application/json"}}, StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}
}

func personalFixture(t *testing.T) (*SupplierService, *privateLinkFixture) {
	t.Helper()
	s, _, _, _ := supplyOAuthFixture(t)
	path := filepath.Join(t.TempDir(), "operator")
	require.NoError(t, os.WriteFile(path, []byte("local-operator"), 0600))
	for k, v := range map[string]string{
		"OPENAI_CLIENT_ID": "registered-web", "OPENAI_CLIENT_SECRET": "openai-test-secret", "OPENAI_PLAN_USAGE": "true",
		"CLAUDE_CLIENT_ID": "registered-claude", "CLAUDE_CLIENT_SECRET": "claude-test-secret", "CLAUDE_OPERATOR_TOKEN_FILE": path,
	} {
		t.Setenv("STARPOOL_"+k, v)
	}
	repo := &privateLinkFixture{}
	s.personal = newPersonalOAuth(s.oauth.store, s.vault, repo, "https://pool.test")
	require.Len(t, s.SupplyOAuthProviders(), 3)
	return s, repo
}

func TestPersonalOAuthRequiresSiteRegistration(t *testing.T) {
	s, repo := personalFixture(t)
	// Multiple OAuth configurations are independent from Google.
	base := s.oauth
	s.oauth = nil
	require.Len(t, s.SupplyOAuthProviders(), 2)
	t.Setenv("STARPOOL_OPENAI_CLIENT_ID", openai.ClientID)
	t.Setenv("STARPOOL_CLAUDE_CLIENT_ID", oauth.ClientID)
	s.personal = newPersonalOAuth(base.store, s.vault, repo, "https://pool.test")
	require.Empty(t, s.SupplyOAuthProviders())
	t.Setenv("STARPOOL_OPENAI_CLIENT_ID", "dynamic_agent_client")
	t.Setenv("STARPOOL_CLAUDE_CLIENT_ID", "web")
	t.Setenv("STARPOOL_CLAUDE_OPERATOR_TOKEN_FILE", filepath.Join(t.TempDir(), "missing"))
	s.personal = newPersonalOAuth(base.store, s.vault, repo, "https://pool.test")
	require.Empty(t, s.SupplyOAuthProviders())
	t.Setenv("STARPOOL_CLAUDE_OPERATOR_TOKEN_FILE", "")
	s.personal = newPersonalOAuth(base.store, s.vault, repo, "https://pool.test")
	require.Equal(t, []SupplyOAuthProvider{{Platform: PlatformAnthropic, Mode: identityLink,
		RedirectURI: "https://pool.test/supplier/oauth/callback/anthropic"}}, s.SupplyOAuthProviders())
	t.Setenv("STARPOOL_OPENAI_CLIENT_ID", "our-web")
	t.Setenv("STARPOOL_OPENAI_PLAN_USAGE", "")
	for _, site := range []string{"", "http://example.org", "https://pool.test/ignored", "https://user@pool.test"} {
		s.personal = newPersonalOAuth(base.store, s.vault, repo, site)
		require.Empty(t, s.SupplyOAuthProviders())
	}
	s.personal = newPersonalOAuth(base.store, s.vault, repo, "https://pool.test")
	require.Equal(t, identityLink, s.SupplyOAuthProviders()[0].Mode)
	start, err := s.StartSupplyOAuth(t.Context(), 12, PlatformOpenAI, "", true)
	require.NoError(t, err)
	require.NotContains(t, start.URL, "resource.invoke")
	require.NotContains(t, start.URL, "offline_access")
}

func TestPersonalOAuthOpenAI(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	for _, caseID := range []string{"identity", "declined-plan", "plan", "wrong-nonce", "wrong-audience", "wrong-issuer", "expired", "unverified", "unknown-scope", "wrong-azp"} {
		t.Run(caseID, func(t *testing.T) {
			ctx := t.Context()
			s, repo := personalFixture(t)
			p := s.personal.provider(PlatformOpenAI)
			if caseID == "identity" {
				p.mode = identityLink
			}
			p.verifier = oidc.NewVerifier(openAIWebIssuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, &oidc.Config{ClientID: p.clientID})
			_, err := s.StartSupplyOAuth(ctx, 12, p.platform, "", false)
			require.Error(t, err)
			start, err := s.StartSupplyOAuth(ctx, 12, p.platform, "", true)
			require.NoError(t, err)
			u, err := url.Parse(start.URL)
			require.NoError(t, err)
			q := u.Query()
			require.Equal(t, "https://pool.test/supplier/oauth/callback/openai", q.Get("redirect_uri"))
			require.Equal(t, openAIWebIssuer+"/api/accounts/authorize", u.Scheme+"://"+u.Host+u.Path)
			require.Equal(t, start.State, q.Get("state"))
			require.NotEmpty(t, q.Get("nonce"))
			require.NotContains(t, start.URL, p.secret)
			claims := jwt.MapClaims{"iss": openAIWebIssuer, "sub": "test-sub", "aud": p.clientID, "nonce": q.Get("nonce"),
				"iat": time.Now().Unix(), "exp": time.Now().Add(10 * time.Minute).Unix()}
			switch caseID {
			case "wrong-nonce":
				claims["nonce"] = "another"
			case "wrong-audience":
				claims["aud"] = "some-other-client"
			case "wrong-issuer":
				claims["iss"] = "https://different.test"
			case "expired":
				claims["exp"] = time.Now().Add(-time.Hour).Unix()
			case "wrong-azp":
				claims["azp"] = "other-client"
			}
			id, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
			require.NoError(t, err)
			if caseID == "unverified" {
				id = "not-a-valid-id-token"
			}
			calls := 0
			p.http.Transport = personalTransport(func(r *http.Request) *http.Response {
				calls++
				require.NoError(t, r.ParseForm())
				require.Equal(t, "auth.openai.com", r.URL.Host)
				if r.URL.Path == "/api/accounts/oauth/revoke" {
					require.Equal(t, "demo-rotate", r.PostForm.Get("token"))
					return personalJSON(nil)
				}
				require.Equal(t, "/api/accounts/oauth/token", r.URL.Path)
				require.Equal(t, q.Get("code_challenge"), openai.GenerateCodeChallenge(r.PostForm.Get("code_verifier")))
				require.Equal(t, p.redirect, r.PostForm.Get("redirect_uri"))
				scope := q.Get("scope")
				if caseID == "declined-plan" {
					scope = "openid"
				}
				if caseID == "unknown-scope" {
					scope += " extra"
				}
				token := webToken{ID: id, Kind: "Bearer", Scope: scope, Access: "demo-access", ExpiresIn: 3600}
				if p.mode == planLink {
					token.Refresh = "demo-rotate"
				}
				return personalJSON(token)
			})
			_, err = s.CompletePersonalOAuth(ctx, 13, p.platform, start.State, "callback-code", openAIWebIssuer)
			require.ErrorIs(t, err, errSupplyOAuthExpired)
			_, err = s.CompletePersonalOAuth(ctx, 12, PlatformAnthropic, start.State, "callback-code", claudeWebIssuer)
			require.ErrorIs(t, err, errSupplyOAuthExpired)
			require.Zero(t, calls)
			link, err := s.CompletePersonalOAuth(ctx, 12, p.platform, start.State, "callback-code", openAIWebIssuer)
			require.Equal(t, 1, calls)
			if strings.HasPrefix(caseID, "wrong-") || caseID == "expired" || caseID == "unverified" {
				require.ErrorIs(t, err, errSupplyOAuthExchange)
				require.Nil(t, repo.link)
				return
			}
			require.NoError(t, err)
			_, err = s.CompletePersonalOAuth(ctx, 12, p.platform, start.State, "callback-code", openAIWebIssuer)
			require.ErrorIs(t, err, errSupplyOAuthExpired)
			raw, err := json.Marshal(link)
			require.NoError(t, err)
			for _, private := range []string{"demo-access", "demo-rotate", id, link.Binding, "callback-code", "test-sub"} {
				require.NotContains(t, string(raw), private)
			}
			if caseID != "plan" {
				require.Equal(t, identityLink, link.Status)
				require.Empty(t, link.Sealed)
				return
			}
			require.Equal(t, "pending", link.Status)
			require.NotEmpty(t, link.Sealed)
			_, err = s.InvokePersonalOAuth(ctx, 12, link.ID, "model", "hello", true)
			require.ErrorIs(t, err, ErrPersonalLinkChanged)
			link.Status = "approved"
			_, err = s.InvokePersonalOAuth(ctx, 12, link.ID, "model", "hello", false)
			require.Error(t, err)
			_, err = s.InvokePersonalOAuth(ctx, 21, link.ID, "model", "hello", true)
			require.ErrorIs(t, err, ErrPersonalLinkChanged)
			original := p.http.Transport
			p.http.Transport = personalTransport(func(r *http.Request) *http.Response {
				require.Equal(t, "api.openai.com", r.URL.Host)
				require.Equal(t, "Bearer demo-access", r.Header.Get("Authorization"))
				if r.URL.Path == "/v1/models" {
					return personalJSON(map[string]any{"models": []map[string]string{{"slug": "user-model", "visibility": "list"}, {"slug": "hidden", "visibility": "hide"}}})
				}
				require.Equal(t, "/v1/responses", r.URL.Path)
				var data map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&data))
				require.Equal(t, true, data["stream"])
				require.Equal(t, false, data["store"])
				require.Equal(t, "user-model", data["model"])
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":7,\"output_tokens\":2}}}\n\n"))}
			})
			models, err := s.PersonalOAuthModels(ctx, 12, link.ID)
			require.NoError(t, err)
			require.Equal(t, []string{"user-model"}, models)
			answer, err := s.InvokePersonalOAuth(ctx, 12, link.ID, models[0], "hello", true)
			require.NoError(t, err)
			require.Equal(t, "OK", answer.Text)
			require.EqualValues(t, 7, repo.usage.InputTokens)
			p.http.Transport = original
			revoked, err := s.DisconnectOAuthLink(ctx, link.ID, 12)
			require.NoError(t, err)
			require.True(t, revoked)
			require.Empty(t, link.Sealed)
		})
	}
}

func TestPersonalOAuthClaudeIdentity(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	for _, test := range []string{"public", "confidential", "nonce-mismatch", "unexpected-grant"} {
		t.Run(test, func(t *testing.T) {
			s, repo := personalFixture(t)
			t.Setenv("STARPOOL_CLAUDE_OPERATOR_TOKEN_FILE", "")
			if test == "public" {
				t.Setenv("STARPOOL_CLAUDE_CLIENT_SECRET", "")
			}
			s.personal = newPersonalOAuth(s.oauth.store, s.vault, repo, "https://pool.test")
			p := s.personal.provider(PlatformAnthropic)
			require.NotNil(t, p.verifier)
			p.verifier = oidc.NewVerifier(claudeWebIssuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}},
				&oidc.Config{ClientID: p.clientID, SupportedSigningAlgs: []string{oidc.ES256}})
			var nonce, challenge, state string
			p.http.Transport = personalTransport(func(r *http.Request) *http.Response {
				require.Equal(t, "auth.claude.com", r.URL.Host)
				require.NoError(t, r.ParseForm())
				form := r.PostForm
				require.Equal(t, p.clientID, form.Get("client_id"))
				require.Equal(t, test != "public", form.Has("client_secret"))
				switch r.URL.Path {
				case "/v1/oauth/par":
					require.Equal(t, "openid", form.Get("scope"))
					for _, k := range []string{"user_profile_id", "connection_auth_target", "connection_type"} {
						require.False(t, form.Has(k))
					}
					nonce, challenge, state = form.Get("nonce"), form.Get("code_challenge"), form.Get("state")
					require.NotEmpty(t, nonce)
					require.NotEqual(t, nonce, state)
					return personalJSON(map[string]any{"request_uri": "urn:example:sign-in", "expires_in": 60})
				case "/v1/oauth/token":
					require.Equal(t, challenge, oauth.GenerateCodeChallenge(form.Get("code_verifier")))
					if test == "nonce-mismatch" {
						nonce += "wrong"
					}
					claims := jwt.MapClaims{"iss": claudeWebIssuer, "aud": p.clientID, "sub": "subject", "nonce": nonce,
						"exp": time.Now().Add(10 * time.Minute).Unix(), "iat": time.Now().Unix()}
					id, err := jwt.NewWithClaims(jwt.SigningMethodES256, claims).SignedString(key)
					require.NoError(t, err)
					res := webToken{ID: id, Access: "discard-me", Kind: "Bearer", Scope: "openid", ExpiresIn: 3600}
					if test == "unexpected-grant" {
						res.Scope = "workspace:inference"
					}
					return personalJSON(res)
				default:
					t.Fatalf("unexpected endpoint %q", r.URL.Path)
					return nil
				}
			})
			ctx := t.Context()
			start, err := s.StartSupplyOAuth(ctx, 12, p.platform, "", true)
			require.NoError(t, err)
			require.Equal(t, state, start.State)
			require.NotContains(t, start.URL, nonce)
			_, err = s.CompletePersonalOAuth(ctx, 12, p.platform, state, "code", "")
			require.ErrorIs(t, err, errSupplyOAuthExpired)
			link, err := s.CompletePersonalOAuth(ctx, 12, p.platform, state, "code", claudeWebIssuer)
			if test == "nonce-mismatch" || test == "unexpected-grant" {
				require.ErrorIs(t, err, errSupplyOAuthExchange)
				require.Nil(t, repo.link)
				return
			}
			require.NoError(t, err)
			require.Equal(t, identityLink, link.Status)
			require.Empty(t, link.Sealed)
			require.Len(t, link.Binding, 64)
			_, err = s.PersonalOAuthModels(ctx, 12, link.ID)
			require.ErrorIs(t, err, ErrPersonalLinkChanged)
		})
	}
}

func TestPersonalOAuthClaudePARAndIndividualBilling(t *testing.T) {
	ctx := t.Context()
	s, repo := personalFixture(t)
	p := s.personal.provider(PlatformAnthropic)
	var par url.Values
	revoked := false
	p.http.Transport = personalTransport(func(r *http.Request) *http.Response {
		require.Equal(t, "https", r.URL.Scheme)
		if r.URL.Host == "api.anthropic.com" {
			require.Equal(t, claudeAPIVersion, r.Header.Get("anthropic-version"))
			if r.URL.Path == "/v1/user_profiles" {
				require.Equal(t, "Bearer local-operator", r.Header.Get("Authorization"))
				return personalJSON(map[string]string{"id": "uprof_sample1"})
			}
			require.Equal(t, "Bearer new-customer", r.Header.Get("Authorization"))
			require.Empty(t, r.Header.Get("x-api-key"))
			if r.URL.Path == "/v1/models" {
				return personalJSON(map[string]any{"data": []map[string]string{{"id": "claude-test"}}})
			}
			require.Equal(t, "/v1/messages", r.URL.Path)
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.NotContains(t, string(body), "billing_policy")
			return personalJSON(map[string]any{"content": []map[string]string{{"type": "text", "text": "done"}}, "usage": map[string]int{"input_tokens": 12, "output_tokens": 3}})
		}
		require.Equal(t, "auth.claude.com", r.URL.Host)
		require.NoError(t, r.ParseForm())
		require.Equal(t, p.secret, r.PostForm.Get("client_secret"))
		require.Equal(t, p.clientID, r.PostForm.Get("client_id"))
		require.Empty(t, r.URL.RawQuery)
		switch r.URL.Path {
		case "/v1/oauth/par":
			par = r.PostForm
			require.Equal(t, "uprof_sample1", par.Get("user_profile_id"))
			require.Equal(t, "billing:attribution offline_access", par.Get("scope"))
			require.Equal(t, "organization_shared", par.Get("connection_type"))
			require.Equal(t, "platform", par.Get("connection_auth_target"))
			require.Equal(t, "https://pool.test/supplier/oauth/callback/anthropic", par.Get("redirect_uri"))
			return personalJSON(map[string]any{"request_uri": "urn:provider:test-reference", "expires_in": 120})
		case "/v1/oauth/token":
			if r.PostForm.Get("grant_type") == "refresh_token" {
				require.Empty(t, r.PostForm.Get("scope"))
				require.Equal(t, "rotate-1", r.PostForm.Get("refresh_token"))
				return personalJSON(webToken{Kind: "Bearer", Access: "new-customer", Refresh: "rotate-2", Scope: "workspace:inference", ExpiresIn: 3600})
			}
			require.Equal(t, par.Get("code_challenge"), oauth.GenerateCodeChallenge(r.PostForm.Get("code_verifier")))
			return personalJSON(webToken{Kind: "Bearer", Access: "first-customer", Refresh: "rotate-1", Scope: "workspace:inference", ExpiresIn: 3600, ConnectionID: "ocon_example"})
		case "/v1/oauth/revoke":
			revoked = true
			require.Equal(t, "ocon_example", r.PostForm.Get("connection_id"))
			return personalJSON(map[string]any{"revoked_connection_ids": []string{"ocon_example"}})
		default:
			t.Fatalf("unexpected endpoint %s", r.URL.Path)
			return nil
		}
	})
	_, err := s.StartSupplyOAuth(ctx, 12, p.platform, "uprof_untrusted", true)
	require.Error(t, err)
	start, err := s.StartSupplyOAuth(ctx, 12, p.platform, "", true)
	require.NoError(t, err)
	require.Equal(t, start.State, par.Get("state"))
	u, err := url.Parse(start.URL)
	require.NoError(t, err)
	require.Equal(t, "auth.claude.com", u.Host)
	require.Equal(t, "/oauth/authorize", u.Path)
	require.Len(t, u.Query(), 2)
	require.Equal(t, "urn:provider:test-reference", u.Query().Get("request_uri"))
	for _, issuer := range []string{"", openAIWebIssuer, "https://auth.claude.com"} {
		_, err = s.CompletePersonalOAuth(ctx, 12, p.platform, start.State, "approved", issuer)
		require.ErrorIs(t, err, errSupplyOAuthExpired)
	}
	link, err := s.CompletePersonalOAuth(ctx, 12, p.platform, start.State, "approved", claudeWebIssuer)
	require.NoError(t, err)
	require.Equal(t, "pending", link.Status)
	require.Equal(t, organizationLink, link.Mode)
	raw, _ := json.Marshal(link)
	require.NotContains(t, string(raw), "ocon_")
	require.NotContains(t, string(raw), "rotate-1")
	link.Status = "approved"
	grant, _, err := s.personal.open(link)
	require.NoError(t, err)
	grant.ExpiresAt = time.Now().Unix() + 2
	link.Sealed, err = s.personal.encrypt(grant)
	require.NoError(t, err)
	models, err := s.PersonalOAuthModels(ctx, 12, 77)
	require.NoError(t, err)
	require.Equal(t, []string{"claude-test"}, models)
	grant, _, err = s.personal.open(link)
	require.NoError(t, err)
	require.Equal(t, "rotate-2", grant.Refresh)
	require.Nil(t, repo.usage)
	answer, err := s.InvokePersonalOAuth(ctx, 12, 77, "claude-test", "hello", true)
	require.NoError(t, err)
	require.Equal(t, "done", answer.Text)
	require.EqualValues(t, 12, repo.usage.InputTokens)
	require.EqualValues(t, 3, repo.usage.OutputTokens)
	_, err = s.StartSupplyOAuth(ctx, 12, p.platform, "", true)
	require.ErrorIs(t, err, ErrPersonalLinkChanged)
	ok, err := s.DisconnectOAuthLink(ctx, 77, 12)
	require.NoError(t, err)
	require.True(t, ok && revoked)
	_, err = s.InvokePersonalOAuth(ctx, 12, 77, "claude-test", "hello", true)
	require.ErrorIs(t, err, ErrPersonalLinkChanged)
}

func TestPersonalOAuthCredentialsAreBoundAndRestricted(t *testing.T) {
	s, _ := personalFixture(t)
	g := personalGrant{Owner: 12, Platform: PlatformAnthropic, ClientID: "registered-claude", Mode: organizationLink, Binding: "original", Access: "demo", Refresh: "previous"}
	for _, tkn := range []webToken{
		{Kind: "Bearer", Scope: "workspace:inference", ExpiresIn: 3600, Access: "access", Refresh: "previous"},
		{Kind: "Bearer", Scope: "extra", ExpiresIn: 3600, Access: "access", Refresh: "new"},
		{Kind: "Bearer", Scope: "workspace:inference", ExpiresIn: 9999, Access: "access", Refresh: "new"},
		{Kind: "Bearer", Scope: "workspace:inference", ExpiresIn: 3600, Access: "access", Refresh: "new", ConnectionID: "ocon_another"},
	} {
		require.Error(t, g.setToken(&tkn, true))
	}
	sealed, err := s.personal.encrypt(g)
	require.NoError(t, err)
	link := PersonalOAuthLink{UserID: 12, Platform: PlatformAnthropic, Mode: organizationLink, Binding: "original", Sealed: sealed}
	_, _, err = s.personal.open(&link)
	require.NoError(t, err)
	for _, change := range []func(*PersonalOAuthLink){
		func(l *PersonalOAuthLink) { l.UserID++ }, func(l *PersonalOAuthLink) { l.Mode = identityLink },
		func(l *PersonalOAuthLink) { l.Platform = PlatformOpenAI }, func(l *PersonalOAuthLink) { l.Binding = "other" },
		func(l *PersonalOAuthLink) { l.Sealed = "invalid" },
	} {
		bad := link
		change(&bad)
		_, _, err = s.personal.open(&bad)
		require.ErrorIs(t, err, errPersonalInactive)
	}
}

func TestPersonalOAuthProviderErrorsRedacted(t *testing.T) {
	s, _ := personalFixture(t)
	p := s.personal.provider(PlatformOpenAI)
	p.http.Transport = personalTransport(func(*http.Request) *http.Response {
		return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader("private-provider-detail"))}
	})
	_, err := p.token(t.Context(), p.clientForm())
	require.ErrorIs(t, err, errSupplyOAuthExchange)
	require.NotContains(t, err.Error(), "private-provider-detail")
	_, err = personalResponse(strings.NewReader("data: {\"type\":\"response.failed\",\"error\":\"private-provider-detail\"}\n"))
	require.ErrorIs(t, err, errPersonalProvider)
	require.NotContains(t, err.Error(), "private-provider-detail")
}

func TestPersonalOAuthProviderMustConfirmRevocation(t *testing.T) {
	s, _ := personalFixture(t)
	p := s.personal.provider(PlatformAnthropic)
	g := &personalGrant{ConnectionID: "ocon_connected"}
	for _, ids := range [][]string{nil, {"ocon_other"}, {"ocon_connected"}} {
		p.http.Transport = personalTransport(func(*http.Request) *http.Response {
			return personalJSON(map[string]any{"revoked_connection_ids": ids})
		})
		require.Equal(t, len(ids) > 0 && ids[0] == g.ConnectionID, p.revoke(t.Context(), g))
	}
}

func TestPersonalOAuthOpenAIRefreshAndModelResult(t *testing.T) {
	s, _ := personalFixture(t)
	p := s.personal.provider(PlatformOpenAI)
	g := &personalGrant{Mode: planLink, Access: "demo-1", Refresh: "test-1"}
	p.http.Transport = personalTransport(func(r *http.Request) *http.Response {
		require.NoError(t, r.ParseForm())
		require.Equal(t, "refresh_token", r.PostForm.Get("grant_type"))
		require.Equal(t, openAIResource, r.PostForm.Get("resource"))
		require.Equal(t, "test-1", r.PostForm.Get("refresh_token"))
		require.Empty(t, r.PostForm.Get("scope"))
		return personalJSON(webToken{Kind: "Bearer", Access: "demo-2", Refresh: "test-2", ExpiresIn: 3600})
	})
	require.NoError(t, p.refresh(t.Context(), g))
	require.Equal(t, "test-2", g.Refresh)
	for _, scope := range []string{"openid", "offline_access resource.invoke", "chatgpt.tokens.use.direct resource.invoke unknown"} {
		require.Error(t, g.setToken(&webToken{Scope: scope, Kind: "Bearer", Access: "demo-3", Refresh: "test-3", ExpiresIn: 3600}, true))
	}
	require.Equal(t, "test-2", g.Refresh)
	require.Error(t, g.setToken(&webToken{Kind: "Bearer", Access: "demo-3", Refresh: "test-2", ExpiresIn: 3600}, true))
	answer, err := personalResponse(strings.NewReader(`data: {"type":"response.output_text.delta","delta":"partial"}

data: {"type":"response.completed","response":{"output":[{"type":"reasoning","content":[{"type":"output_text","text":"internal"}]},{"type":"message","content":[{"type":"output_text","text":"final"}]}],"usage":{"input_tokens":3,"output_tokens":7}}}

`))
	require.NoError(t, err)
	require.Equal(t, "final", answer.Text)
	require.EqualValues(t, 3, answer.InputTokens)
	require.EqualValues(t, 7, answer.OutputTokens)
}
