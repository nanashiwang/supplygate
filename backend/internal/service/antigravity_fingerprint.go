package service

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
)

// antigravityFingerprintSeedExtraKey stores the stable per-account fingerprint
// seed in Account.Extra. It is persisted as a string because 63-bit seeds do
// not survive JSON float64 round-trips.
const antigravityFingerprintSeedExtraKey = "antigravity_fp_seed"

// antigravitySeedFromToken derives a stable non-zero seed from an opaque
// token. The same token always maps to the same default Antigravity client
// identity, which lets pre-account authorization calls use the same identity
// that the account will use after it is saved.
func antigravitySeedFromToken(scope, token string) int64 {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0
	}
	sum := sha256.Sum256([]byte("antigravity-fp:v1:" + scope + ":" + token))
	seed := int64(binary.BigEndian.Uint64(sum[:8]) & 0x7fffffffffffffff)
	if seed == 0 {
		seed = 1
	}
	return seed
}

func antigravitySeedFromRefreshToken(refreshToken string) int64 {
	return antigravitySeedFromToken("rt", refreshToken)
}

func antigravitySeedFromAuthCode(code string) int64 {
	return antigravitySeedFromToken("code", code)
}

func parseAntigravityFingerprintSeed(raw any) int64 {
	switch v := raw.(type) {
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err == nil && n > 0 {
			return n
		}
	case int64:
		if v > 0 {
			return v
		}
	case int:
		if v > 0 {
			return int64(v)
		}
	case float64:
		if v > 0 && v <= math.MaxInt64 {
			return int64(v)
		}
	case json.Number:
		if n, err := v.Int64(); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func readAntigravityFingerprintSeed(extra map[string]any) int64 {
	if extra == nil {
		return 0
	}
	return parseAntigravityFingerprintSeed(extra[antigravityFingerprintSeedExtraKey])
}

func setAntigravityFingerprintSeed(extra map[string]any, seed int64) map[string]any {
	if extra == nil {
		extra = make(map[string]any)
	}
	if seed > 0 {
		extra[antigravityFingerprintSeedExtraKey] = strconv.FormatInt(seed, 10)
	}
	return extra
}

// ensureAntigravityFingerprintSeed persists the seed derived from the refresh
// token on newly created admin accounts so later requests keep the same
// identity that was used during authorization validation.
func ensureAntigravityFingerprintSeed(account *Account) {
	if account == nil || account.Platform != PlatformAntigravity || account.Type != AccountTypeOAuth {
		return
	}
	if readAntigravityFingerprintSeed(account.Extra) != 0 {
		return
	}
	refreshToken := strings.TrimSpace(credentialString(account.Credentials, "refresh_token"))
	if refreshToken == "" {
		return
	}
	seed := antigravitySeedFromRefreshToken(refreshToken)
	if seed == 0 {
		return
	}
	account.Extra = setAntigravityFingerprintSeed(account.Extra, seed)
}

// AntigravityFingerprintSeed returns the stable seed for this account.
// Preference order:
//  1. Persisted seed in Extra (survives refresh-token rotation).
//  2. Database account ID for legacy persisted accounts.
//  3. Stable hash of credentials for not-yet-saved supplier preflight accounts.
func (a *Account) AntigravityFingerprintSeed() int64 {
	if a == nil {
		return 0
	}
	if seed := readAntigravityFingerprintSeed(a.Extra); seed != 0 {
		return seed
	}
	if a.ID > 0 {
		return a.ID
	}
	for _, key := range []string{"refresh_token", "email", "project_id", "oauth_grant_id"} {
		if value := strings.TrimSpace(a.GetCredential(key)); value != "" {
			if seed := antigravitySeedFromToken("cred:"+key, value); seed != 0 {
				return seed
			}
		}
	}
	return 0
}

func (a *Account) AntigravityClientIdentity() antigravity.ClientIdentity {
	if a == nil {
		return antigravity.ClientIdentity{}
	}
	return antigravity.ClientIdentityForSeed(a.AntigravityFingerprintSeed())
}

func (a *Account) AntigravityTLSProfile() *tlsfingerprint.Profile {
	if a == nil {
		return nil
	}
	return antigravityTLSProfileForSeed(a.AntigravityFingerprintSeed())
}

// antigravityTLSProfileForSeed builds a stable per-account ClientHello variant
// from the built-in Node.js profile. Using one derivation path everywhere keeps
// gateway, refresh, quota and privacy requests on the same TLS fingerprint.
func antigravityTLSProfileForSeed(seed int64) *tlsfingerprint.Profile {
	base := &tlsfingerprint.Profile{
		Name:          "Built-in Default (Node.js 24.x)",
		ALPNProtocols: []string{"http/1.1"},
	}
	return base.ForAccount(seed)
}

func antigravityClientOptionsForSeed(seed int64) antigravity.ClientOptions {
	return antigravity.ClientOptions{
		Identity:   antigravity.ClientIdentityForSeed(seed),
		TLSProfile: antigravityTLSProfileForSeed(seed),
	}
}

// antigravityClientFactory creates the HTTP client used by out-of-band
// Antigravity API calls. Tests can replace it to stub the network.
var antigravityClientFactory = func(proxyURL string, seed int64) (*antigravity.Client, error) {
	return antigravity.NewClientWithOptions(proxyURL, antigravityClientOptionsForSeed(seed))
}

func newAntigravityClient(proxyURL string, seed int64) (*antigravity.Client, error) {
	return antigravityClientFactory(proxyURL, seed)
}

// applyAntigravityRequestIdentity overrides the global User-Agent set by the
// pkg request builders with the account-specific Hub identity.
func applyAntigravityRequestIdentity(req *http.Request, account *Account) {
	if req == nil || account == nil {
		return
	}
	req.Header.Set("User-Agent", account.AntigravityClientIdentity().UserAgent())
}

// doAntigravityRequest sends a Google Antigravity request using the account's
// stable User-Agent metadata and per-account TLS fingerprint.
func doAntigravityRequest(upstream HTTPUpstream, req *http.Request, account *Account, proxyURL string) (*http.Response, error) {
	if account == nil {
		return upstream.Do(req, proxyURL, 0, 0)
	}
	applyAntigravityRequestIdentity(req, account)
	return upstream.DoWithTLS(req, proxyURL, account.ID, account.Concurrency, account.AntigravityTLSProfile())
}
