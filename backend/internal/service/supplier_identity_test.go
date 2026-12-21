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
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

type identitySettingsStub struct {
	SettingRepository
	data map[string]string
	err  error
}

func (r *identitySettingsStub) GetMultiple(_ context.Context, _ []string) (map[string]string, error) {
	return r.data, r.err
}
func (r *identitySettingsStub) Set(_ context.Context, key, v string) error {
	r.data[key] = v
	return r.err
}
func (r *identitySettingsStub) Delete(_ context.Context, key string) error {
	delete(r.data, key)
	return r.err
}

func identityFixture(t *testing.T) (*SupplierService, *identitySettingsStub, *privateLinkFixture) {
	t.Helper()
	s, _, _, _ := supplyOAuthFixture(t)
	for _, key := range []string{"OPENAI_CLIENT_ID", "CLAUDE_CLIENT_ID", "CLAUDE_OPERATOR_TOKEN_FILE"} {
		t.Setenv("STARPOOL_"+key, "")
	}
	repo := &privateLinkFixture{}
	s.personal = newPersonalOAuth(s.oauth.store, s.vault, repo, "https://pool.test")
	settings := &identitySettingsStub{data: map[string]string{}}
	s.identities = newIdentityRegistry(NewSettingService(settings, &config.Config{}), s.personal, nil)
	return s, settings, repo
}

func TestIdentityWebsiteCredentials(t *testing.T) {
	s, settings, _ := identityFixture(t)
	ctx := t.Context()
	providers, err := s.IdentityProviders(ctx, true)
	require.NoError(t, err)
	require.Empty(t, providers)
	for _, id := range []string{"", "bad client", openai.ClientID, oauth.ClientID, "dynamic_agent_client", geminicli.GeminiCLIOAuthClientID, "sk-key", "client?x=y"} {
		require.Error(t, s.SetIdentityClient(ctx, PlatformOpenAI, &IdentityClientInput{ID: id, Secret: ""}))
	}
	require.Error(t, s.SetIdentityClient(ctx, "arbitrary", &IdentityClientInput{ID: "site-app", Secret: ""}))
	require.Error(t, s.SetIdentityClient(ctx, PlatformGemini, &IdentityClientInput{ID: "site-app", Secret: "registered"}))
	require.Error(t, s.SetIdentityClient(ctx, PlatformGemini, &IdentityClientInput{ID: "web.apps.googleusercontent.com", Secret: ""}))
	require.Error(t, s.SetIdentityClient(ctx, PlatformAnthropic, &IdentityClientInput{ID: "site-app", Secret: "sk-user-key"}))
	require.Empty(t, settings.data)
	require.NoError(t, s.SetIdentityClient(ctx, PlatformOpenAI, &IdentityClientInput{ID: "site-app", Secret: "site-secret"}))
	ciphertext := settings.data[identitySetting(PlatformOpenAI)]
	require.NotEmpty(t, ciphertext)
	require.NotContains(t, ciphertext, "site-secret")
	settings.data[identitySetting(PlatformAnthropic)] = ciphertext
	for _, admin := range []bool{true, false} {
		items, err := s.IdentityProviders(ctx, admin)
		require.NoError(t, err)
		require.Len(t, items, 1)
		require.Equal(t, PlatformOpenAI, items[0].Platform)
		require.Equal(t, identityLink, items[0].Mode)
		require.Equal(t, admin, items[0].Source == "site")
		raw, err := json.Marshal(items)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "site-app")
		require.NotContains(t, string(raw), "site-secret")
		require.NotContains(t, string(raw), ciphertext)
	}
	start, err := s.StartIdentityOAuth(ctx, 1, PlatformOpenAI, true)
	require.NoError(t, err)
	require.NoError(t, s.SetIdentityClient(ctx, PlatformOpenAI, &IdentityClientInput{ID: "new-app", Secret: ""}))
	_, err = s.CompleteIdentityOAuth(ctx, 1, PlatformOpenAI, start.SessionID, start.State, "once", "")
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	require.NoError(t, s.SetIdentityClient(ctx, PlatformOpenAI, nil))
	_, err = s.StartIdentityOAuth(ctx, 1, PlatformOpenAI, true)
	require.ErrorIs(t, err, errSupplyOAuthNotReady)
	settings.err = errors.New("internal error at storage")
	_, err = s.IdentityProviders(ctx, false)
	require.ErrorIs(t, err, errSupplyOAuthStore)
}

func TestIdentityReuseWebsiteClientsOnly(t *testing.T) {
	ctx := t.Context()
	s, store, _ := identityFixture(t)
	values := store.data
	values[SettingKeyGoogleOAuthEnabled] = "true"
	values[SettingKeyGoogleOAuthClientID] = "example.apps.googleusercontent.com"
	values[SettingKeyGoogleOAuthClientSecret] = "site-secret"
	values[SettingKeyGoogleOAuthRedirectURL] = "https://other.test/login"
	values[SettingKeyOIDCConnectEnabled] = "true"
	values[SettingKeyOIDCConnectClientID] = "site-client"
	values[SettingKeyOIDCConnectIssuerURL] = "https://unrelated.test"
	values[SettingKeyOIDCConnectRedirectURL] = "https://pool.test/login"
	providers, err := s.IdentityProviders(ctx, true)
	require.NoError(t, err)
	require.Empty(t, providers)
	values[SettingKeyOIDCConnectIssuerURL] = claudeWebIssuer
	values[SettingKeyGoogleOAuthRedirectURL] = "https://pool.test/login"
	providers, err = s.IdentityProviders(ctx, true)
	require.NoError(t, err)
	require.Len(t, providers, 2)
	require.Equal(t, "sub2api", providers[0].Source)
	require.Equal(t, PlatformAnthropic, providers[0].Platform)
	require.Equal(t, PlatformGemini, providers[1].Platform)
	values[SettingKeyOIDCConnectEnabled] = "false"
	values[SettingKeyGoogleOAuthEnabled] = "false"
	providers, err = s.IdentityProviders(ctx, true)
	require.NoError(t, err)
	require.Empty(t, providers)
	// Existing plan settings cannot enable plan scopes on a new identity.
	s, _ = personalFixture(t)
	s.oauth.gemini.cfg.Gemini.OAuth.ClientID = "web.apps.googleusercontent.com"
	s.identities = newIdentityRegistry(NewSettingService(store, &config.Config{}), s.personal, s.oauth)
	providers, err = s.IdentityProviders(ctx, true)
	require.NoError(t, err)
	require.Len(t, providers, 2)
	require.Equal(t, PlatformOpenAI, providers[0].Platform)
	require.Equal(t, identityLink, providers[0].Mode)
	require.Equal(t, PlatformGemini, providers[1].Platform)
	require.Equal(t, "server", providers[0].Source)
	require.Error(t, s.SetIdentityClient(ctx, PlatformOpenAI, &IdentityClientInput{ID: "other", Secret: ""}))
	start, err := s.StartIdentityOAuth(ctx, 2, PlatformOpenAI, true)
	require.NoError(t, err)
	require.NotContains(t, start.URL, "resource")
	require.NotContains(t, start.URL, "offline_access")
	require.Equal(t, planLink, s.personal.provider(PlatformOpenAI).mode)
}

func TestIdentityOwnerOnly(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	for _, platform := range identityPlatforms {
		t.Run(platform, func(t *testing.T) {
			ctx := t.Context()
			s, _, repo := identityFixture(t)
			id := "web-app"
			scope := "openid"
			endpoint := "https://oauth2.googleapis.com/token"
			algorithm, key := jwt.SigningMethod(jwt.SigningMethodRS256), crypto.Signer(rsaKey)
			switch platform {
			case PlatformAnthropic:
				algorithm, key = jwt.SigningMethodES256, ecKey
				endpoint = claudeWebHost + "/v1/oauth/token"
			case PlatformOpenAI:
				scope = "openid profile email"
				endpoint = openAIWebIssuer + "/api/accounts/oauth/token"
			case PlatformGemini:
				scope = "openid email"
				id += ".apps.googleusercontent.com"
			}
			require.NoError(t, s.SetIdentityClient(ctx, platform, &IdentityClientInput{ID: id, Secret: "web-secret"}))
			issuer := s.identities.issuers[platform]
			issuer.keys = &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{key.Public()}}
			s.identities.issuers[platform] = issuer
			var q url.Values
			var exchanges int
			s.identities.http.Transport = personalTransport(func(r *http.Request) *http.Response {
				require.NoError(t, r.ParseForm())
				require.Equal(t, r.PostForm.Get("client_id"), id)
				require.Equal(t, "web-secret", r.PostForm.Get("client_secret"))
				if r.URL.String() == claudeWebHost+"/v1/oauth/par" {
					require.Equal(t, PlatformAnthropic, platform)
					q = r.PostForm
					require.Empty(t, q.Get("user_profile_id"))
					require.Empty(t, q.Get("connection_type"))
					return personalJSON(map[string]any{"request_uri": "urn:example:par", "expires_in": 300})
				}
				exchanges++
				require.Equal(t, endpoint, r.URL.String())
				require.Equal(t, "once", r.PostForm.Get("code"))
				require.Equal(t, q.Get("redirect_uri"), r.PostForm.Get("redirect_uri"))
				require.Equal(t, q.Get("code_challenge"), oauth.GenerateCodeChallenge(r.PostForm.Get("code_verifier")))
				token, err := jwt.NewWithClaims(algorithm, jwt.MapClaims{
					"iss": issuer.name, "sub": "opaque-identity", "aud": id, "nonce": q.Get("nonce"),
					"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
				}).SignedString(key)
				require.NoError(t, err)
				return personalJSON(webToken{ID: token, Scope: scope, Access: "discard-test-value"})
			})
			_, err := s.StartIdentityOAuth(ctx, 0, platform, true)
			require.Error(t, err)
			_, err = s.StartIdentityOAuth(ctx, 20, platform, false)
			require.Error(t, err)
			start, err := s.StartIdentityOAuth(ctx, 20, platform, true)
			require.NoError(t, err)
			require.NotContains(t, start.URL, start.SessionID)
			require.NotContains(t, start.URL, "web-secret")
			u, err := url.Parse(start.URL)
			require.NoError(t, err)
			if platform != PlatformAnthropic {
				q = u.Query()
			}
			require.Equal(t, scope, q.Get("scope"))
			require.Equal(t, start.State, q.Get("state"))
			require.Equal(t, "S256", q.Get("code_challenge_method"))
			require.NotEmpty(t, q.Get("nonce"))
			require.Equal(t, identityRedirect(s.personal.redirect, platform), q.Get("redirect_uri"))
			if platform == PlatformGemini {
				require.Equal(t, "online", q.Get("access_type"))
				require.Equal(t, "false", q.Get("include_granted_scopes"))
			}
			for _, attempt := range []struct {
				user                   int64
				session, state, issuer string
			}{
				{19, start.SessionID, start.State, issuer.name}, {20, strings.Repeat("x", 43), start.State, issuer.name},
				{20, start.SessionID, strings.Repeat("y", 43), issuer.name}, {20, start.SessionID, start.State, "https://other.test"},
				{20, "", start.State, issuer.name},
			} {
				_, err = s.CompleteIdentityOAuth(ctx, attempt.user, platform, attempt.session, attempt.state, "once", attempt.issuer)
				require.ErrorIs(t, err, errSupplyOAuthExpired)
			}
			require.Nil(t, repo.link)
			require.Zero(t, exchanges)
			link, err := s.CompleteIdentityOAuth(ctx, 20, platform, start.SessionID, start.State, "once", issuer.name)
			require.NoError(t, err)
			require.Equal(t, identityLink, link.Status)
			require.Equal(t, identityLink, link.Mode)
			require.Empty(t, link.Sealed)
			require.Len(t, link.Binding, 64)
			raw, err := json.Marshal(link)
			require.NoError(t, err)
			for _, sensitive := range []string{link.Binding, "opaque-identity", "web-secret", "discard-test-value", "grant_id", start.SessionID} {
				require.NotContains(t, string(raw), sensitive)
			}
			require.Empty(t, s.personal.store.(*ticketStoreStub).values)
			require.Nil(t, s.accountRepo.(*supplierOAuthAccountsStub).persisted)
			_, err = s.CompleteIdentityOAuth(ctx, 20, platform, start.SessionID, start.State, "once", issuer.name)
			require.ErrorIs(t, err, errSupplyOAuthExpired)
			_, err = s.StartIdentityOAuth(ctx, 20, platform, true)
			require.ErrorIs(t, err, ErrPersonalLinkChanged)
			_, err = s.StartIdentityOAuthForLink(ctx, 20, platform, true, link.ID+1)
			require.ErrorIs(t, err, ErrPersonalLinkChanged)
			_, err = s.StartIdentityOAuthForLink(ctx, 19, platform, true, link.ID)
			require.ErrorIs(t, err, ErrPersonalLinkChanged)
			retry, err := s.StartIdentityOAuthForLink(ctx, 20, platform, true, link.ID)
			require.NoError(t, err)
			if platform != PlatformAnthropic {
				next, parseErr := url.Parse(retry.URL)
				require.NoError(t, parseErr)
				q = next.Query()
			}
			renewed, err := s.CompleteIdentityOAuth(ctx, 20, platform, retry.SessionID, retry.State, "once", issuer.name)
			require.NoError(t, err)
			require.Equal(t, link.ID, renewed.ID)
			require.Equal(t, link.Binding, renewed.Binding)
			require.Empty(t, renewed.Sealed)
			require.Nil(t, s.accountRepo.(*supplierOAuthAccountsStub).persisted)
			_, err = s.PersonalOAuthModels(ctx, 20, link.ID)
			require.Error(t, err)
			_, err = s.InvokePersonalOAuth(ctx, 20, link.ID, "demo", "test", true)
			require.Error(t, err)
			_, err = s.DisconnectOAuthLink(ctx, link.ID, 19)
			require.Error(t, err)
			_, err = s.DisconnectOAuthLink(ctx, link.ID, 20)
			require.NoError(t, err)
			require.Equal(t, 2, exchanges)
		})
	}
}

func TestIdentityConcurrentTabs(t *testing.T) {
	s, _, _ := identityFixture(t)
	ctx := t.Context()
	require.NoError(t, s.SetIdentityClient(ctx, PlatformOpenAI, &IdentityClientInput{ID: "site-client", Secret: ""}))
	var group sync.WaitGroup
	tabs := make([]*SupplyOAuthStart, 8)
	errs := make([]error, len(tabs))
	for i := range tabs {
		group.Go(func() { tabs[i], errs[i] = s.StartIdentityOAuth(ctx, 22, PlatformOpenAI, true) })
	}
	group.Wait()
	sessions := map[string]bool{}
	for i, start := range tabs {
		require.NoError(t, errs[i])
		require.NotNil(t, start)
		require.False(t, sessions[start.SessionID])
		sessions[start.SessionID] = true
	}
	require.Nil(t, s.personal.provider(PlatformOpenAI))
}

func TestIdentityScopeAllowlist(t *testing.T) {
	for _, id := range identityPlatforms {
		p := &webProvider{platform: id}
		for _, bad := range []webToken{
			{Refresh: "unexpected"}, {ConnectionID: "unexpected"}, {Scope: "openid offline_access"},
			{Scope: "openid resource.invoke"}, {Scope: "openid " + supplyOAuthScope}, {Scope: "email"},
		} {
			require.False(t, p.identityResponse(&bad))
		}
		require.True(t, p.identityResponse(&webToken{}))
		require.True(t, p.identityResponse(&webToken{Scope: "openid"}))
		require.Equal(t, id == PlatformOpenAI, p.identityResponse(&webToken{Scope: "openid profile email"}))
		require.Equal(t, id == PlatformGemini, p.identityResponse(&webToken{Scope: "https://www.googleapis.com/auth/userinfo.email openid"}))
	}
}

func TestIdentityOpenAIClientAuthentication(t *testing.T) {
	ctx := t.Context()
	s, _, _ := identityFixture(t)
	input := &IdentityClientInput{ID: "site-app", Basic: true}
	require.Error(t, s.SetIdentityClient(ctx, PlatformOpenAI, input))
	input.Secret = "secret+/:&"
	require.Error(t, s.SetIdentityClient(ctx, PlatformAnthropic, input))
	require.NoError(t, s.SetIdentityClient(ctx, PlatformOpenAI, input))
	s.identities.http.Transport = personalTransport(func(r *http.Request) *http.Response {
		require.Equal(t, openAIWebIssuer+"/api/accounts/oauth/token", r.URL.String())
		id, secret, ok := r.BasicAuth()
		require.True(t, ok)
		require.Equal(t, url.QueryEscape(input.ID), id)
		require.Equal(t, url.QueryEscape(input.Secret), secret)
		require.NoError(t, r.ParseForm())
		require.Equal(t, input.ID, r.PostForm.Get("client_id"))
		require.False(t, r.PostForm.Has("client_secret"))
		return personalJSON(webToken{ID: "deliberately-invalid"})
	})
	start, err := s.StartIdentityOAuth(ctx, 1, PlatformOpenAI, true)
	require.NoError(t, err)
	require.NotContains(t, start.URL, input.Secret)
	_, err = s.CompleteIdentityOAuth(ctx, 1, PlatformOpenAI, start.SessionID, start.State, "once", "")
	require.ErrorIs(t, err, errSupplyOAuthExchange)
}

func TestIdentityCancelledTicketIsConsumedByOwnerOnly(t *testing.T) {
	ctx := t.Context()
	s, _, links := identityFixture(t)
	require.NoError(t, s.SetIdentityClient(ctx, PlatformOpenAI, &IdentityClientInput{ID: "test-only-app"}))
	start, err := s.StartIdentityOAuth(ctx, 42, PlatformOpenAI, true)
	require.NoError(t, err)
	tickets := s.personal.store.(*ticketStoreStub)
	require.NoError(t, s.CancelIdentityOAuth(ctx, 43, PlatformOpenAI, start.SessionID, start.State))
	require.Len(t, tickets.values, 1)
	require.NoError(t, s.CancelIdentityOAuth(ctx, 42, PlatformOpenAI, start.SessionID, start.State))
	require.Empty(t, tickets.values)
	_, err = s.CompleteIdentityOAuth(ctx, 42, PlatformOpenAI, start.SessionID, start.State, "not-used", "")
	require.ErrorIs(t, err, errSupplyOAuthExpired)
	require.Nil(t, links.link)
}
