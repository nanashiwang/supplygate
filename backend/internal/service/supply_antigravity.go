package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
)

// supplyAntigravityBaseURL is the operator-approved destination stored for
// Antigravity OAuth supplies. The gateway itself picks the Antigravity API
// endpoint list; this value identifies the channel and binds sealed tokens.
const supplyAntigravityBaseURL = "https://cloudcode-pa.googleapis.com"

var (
	supplyAntigravityRefreshToken = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{8,}$`)
	errSupplyAntigravityNotReady  = infraerrors.ServiceUnavailable("SUPPLY_ANTIGRAVITY_UNAVAILABLE", "本站暂未启用 Antigravity 授权，请联系管理员")
	errSupplyAntigravityInvalid   = infraerrors.BadRequest("SUPPLY_ANTIGRAVITY_FAILED", "Refresh Token 无效或已失效，请重新获取后重试")
)

// supplyAntigravity stores short-lived, encrypted grants created from a
// supplier-provided Antigravity refresh token. Only a single-use reference is
// returned to the browser; access and refresh tokens remain sealed.
type supplyAntigravity struct {
	oauth    *AntigravityOAuthService
	store    SupplyOAuthStore
	vault    *SupplyVault
	validate func(ctx context.Context, refreshToken string) (*AntigravityTokenInfo, error)
}

func newSupplyAntigravity(oauth *AntigravityOAuthService, store SupplyOAuthStore, vault *SupplyVault) *supplyAntigravity {
	if oauth == nil || store == nil || vault == nil || vault.Encryptor == nil || !antigravity.Configured() {
		return nil
	}
	return &supplyAntigravity{
		oauth: oauth, store: store, vault: vault,
		validate: func(ctx context.Context, refreshToken string) (*AntigravityTokenInfo, error) {
			return oauth.ValidateRefreshToken(ctx, refreshToken, nil)
		},
	}
}

type supplyAntigravityGrant struct {
	GrantID   string    `json:"grant_id"`
	Project   string    `json:"project_id,omitempty"`
	Email     string    `json:"email,omitempty"`
	PlanType  string    `json:"plan_type,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (a *supplyAntigravity) ticketKey(userID int64, stage, id string) string {
	return fmt.Sprintf("supply:antigravity:v1:%d:%s:%x", userID, stage, sha256.Sum256([]byte("antigravity\n"+id)))
}

func (a *supplyAntigravity) save(ctx context.Context, userID int64, stage, id string, t supplyOAuthTicket, ttl time.Duration) (time.Time, error) {
	t.Binding = a.ticketKey(userID, stage, id)
	t.ExpiresAt = time.Now().Add(ttl)
	data, err := json.Marshal(t)
	if err != nil {
		return time.Time{}, errSupplyOAuthStore
	}
	encrypted, err := a.vault.Encryptor.Encrypt(string(data))
	if err != nil {
		return time.Time{}, errSupplyOAuthStore
	}
	if ok, err := a.store.CreateTicket(ctx, t.Binding, encrypted, ttl); err != nil || !ok {
		return time.Time{}, errSupplyOAuthStore
	}
	return t.ExpiresAt, nil
}

func (a *supplyAntigravity) read(ctx context.Context, userID int64, stage, id string, consume bool) (*supplyOAuthTicket, error) {
	if a == nil {
		return nil, errSupplyAntigravityNotReady
	}
	if userID <= 0 || !supplyOAuthID.MatchString(id) {
		return nil, errSupplyOAuthExpired
	}
	key := a.ticketKey(userID, stage, id)
	blob, err := a.store.ReadTicket(ctx, key, consume)
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	if blob == "" {
		return nil, errSupplyOAuthExpired
	}
	plain, err := a.vault.Encryptor.Decrypt(blob)
	var t supplyOAuthTicket
	if err != nil || json.Unmarshal([]byte(plain), &t) != nil || t.Binding != key || !time.Now().Before(t.ExpiresAt) ||
		t.Tokens.OAuthType != "antigravity" {
		return nil, errSupplyOAuthExpired
	}
	return &t, nil
}

// StartAntigravityGrant validates a pasted Antigravity refresh token and stores
// the resulting tokens in an encrypted, single-use grant reference.
func (s *SupplierService) StartAntigravityGrant(ctx context.Context, userID int64, channel, refreshToken string, consent bool) (*supplyAntigravityGrant, error) {
	a := s.antigravity
	if a == nil {
		return nil, errSupplyAntigravityNotReady
	}
	channel = strings.TrimSpace(channel)
	if userID < 1 || !consent || channel == "" {
		return nil, supplierAccountInvalid("请确认账号授权范围")
	}
	refreshToken = strings.TrimSpace(refreshToken)
	if len(refreshToken) > 4096 || !supplyAntigravityRefreshToken.MatchString(refreshToken) {
		return nil, errSupplyAntigravityInvalid
	}
	market, err := s.SupplyMarket(ctx)
	if err != nil {
		return nil, err
	}
	available := false
	for _, q := range market.Offers {
		if q.Auth == "refresh_token" && q.Channel == channel && q.Mode == SupplyModeSubscription && q.Platform == PlatformAntigravity {
			available = true
			break
		}
	}
	if !available {
		return nil, ErrSupplyQuoteUnavailable
	}
	validate := a.validate
	if validate == nil {
		validate = func(ctx context.Context, token string) (*AntigravityTokenInfo, error) {
			return a.oauth.ValidateRefreshToken(ctx, token, nil)
		}
	}
	tokenInfo, err := validate(ctx, refreshToken)
	if err != nil || tokenInfo == nil || strings.TrimSpace(tokenInfo.AccessToken) == "" {
		return nil, errSupplyAntigravityInvalid
	}
	refresh := strings.TrimSpace(tokenInfo.RefreshToken)
	if refresh == "" {
		refresh = refreshToken
	}
	id, err := geminicli.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	tokens := supplyOAuthTokens{
		OAuthType:   "antigravity",
		Access:      tokenInfo.AccessToken,
		Refresh:     refresh,
		ExpiresAt:   tokenInfo.ExpiresAt,
		Project:     strings.TrimSpace(tokenInfo.ProjectID),
		Email:       strings.TrimSpace(tokenInfo.Email),
		PlanType:    strings.TrimSpace(tokenInfo.PlanType),
		TokenType:   strings.TrimSpace(tokenInfo.TokenType),
		PrivacyMode: strings.TrimSpace(tokenInfo.PrivacyMode),
	}
	ttl := min(supplyOAuthGrantTTL, time.Until(time.Unix(tokens.ExpiresAt-60, 0)))
	if ttl <= 0 {
		return nil, errSupplyOAuthExpired
	}
	until, err := a.save(ctx, userID, "grant", id, supplyOAuthTicket{Channel: channel, Tokens: tokens}, ttl)
	if err != nil {
		return nil, err
	}
	return &supplyAntigravityGrant{
		GrantID: id, Project: tokens.Project, Email: tokens.Email, PlanType: tokens.PlanType, ExpiresAt: until,
	}, nil
}

func (s *SupplierService) cancelAntigravityGrant(ctx context.Context, userID int64, id string) error {
	if s.antigravity == nil {
		return nil
	}
	_, err := s.antigravity.read(ctx, userID, "grant", id, true)
	if errors.Is(err, errSupplyOAuthExpired) {
		return nil
	}
	return err
}
