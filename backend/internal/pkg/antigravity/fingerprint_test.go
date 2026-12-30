//go:build unit

package antigravity

import (
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
)

func TestClientIdentityForSeedIsStableAndDistributed(t *testing.T) {
	first := ClientIdentityForSeed(20261228)
	again := ClientIdentityForSeed(20261228)
	if first != again {
		t.Fatalf("same seed must produce the same identity: %+v != %+v", first, again)
	}

	ua := first.UserAgent()
	wantPrefix := "antigravity/hub/" + clientVersion() + " (aidev_client; os_type=" + first.OS + "; arch=" + first.Arch
	if !strings.HasPrefix(ua, wantPrefix) {
		t.Fatalf("unexpected identity User-Agent: %q", ua)
	}
	if !strings.Contains(ua, "; cl="+defaultUserAgentBuildCL+"; datacollection_opt_in=false)") {
		t.Fatalf("default version User-Agent must keep the known build: %q", ua)
	}

	seen := make(map[string]struct{})
	for seed := int64(1); seed <= 64; seed++ {
		identity := ClientIdentityForSeed(seed)
		if identity.OS == "" || identity.Arch == "" {
			t.Fatalf("seed %d produced an empty platform: %+v", seed, identity)
		}
		seen[identity.OS+"/"+identity.Arch] = struct{}{}
	}
	if len(seen) < 3 {
		t.Fatalf("expected account seeds to spread across platform variants, got %v", seen)
	}

	zero := (ClientIdentity{}).UserAgent()
	wantDefault := "antigravity/hub/" + clientVersion() + " (aidev_client; os_type=" + runtime.GOOS + "; arch=" + runtime.GOARCH + "; cl=" + defaultUserAgentBuildCL + "; datacollection_opt_in=false)"
	if zero != wantDefault {
		t.Fatalf("zero identity must keep the process default: got %q want %q", zero, wantDefault)
	}
	if GetUserAgent() != zero {
		t.Fatalf("GetUserAgent must remain the process default: got %q", GetUserAgent())
	}
}

func TestNewClientWithOptionsAppliesIdentityAndTLSProfile(t *testing.T) {
	identity := ClientIdentityForSeed(4242)
	profile := (&tlsfingerprint.Profile{Name: "test-profile"}).ForAccount(4242)
	client, err := NewClientWithOptions("", ClientOptions{Identity: identity, TLSProfile: profile})
	if err != nil {
		t.Fatalf("NewClientWithOptions failed: %v", err)
	}
	if got := client.userAgentValue(); got != identity.UserAgent() {
		t.Fatalf("client User-Agent = %q, want %q", got, identity.UserAgent())
	}
	transport, ok := client.httpClient.Transport.(*http.Transport)
	if !ok || transport.DialTLSContext == nil {
		t.Fatalf("expected a TLS fingerprint transport, got %#v", client.httpClient.Transport)
	}

	plain, err := NewClient("")
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	if plain.httpClient.Transport != nil {
		t.Fatal("default client must keep using http.DefaultTransport")
	}
	if got := plain.userAgentValue(); got != GetUserAgent() {
		t.Fatalf("default client User-Agent = %q, want %q", got, GetUserAgent())
	}
}

func TestTLSFingerprintProfileOnlyAdvertisesHTTP1(t *testing.T) {
	profile := (&tlsfingerprint.Profile{
		Name:          "Built-in Default (Node.js 24.x)",
		ALPNProtocols: []string{"http/1.1"},
	}).ForAccount(4242)
	sanitized := tlsfingerprint.HTTP1OnlyProfile(profile)
	if len(sanitized.ALPNProtocols) != 1 || sanitized.ALPNProtocols[0] != "http/1.1" {
		t.Fatalf("ALPN = %v, want [http/1.1]", sanitized.ALPNProtocols)
	}

	transport, err := buildTLSFingerprintTransport(nil, &tlsfingerprint.Profile{
		Name:          "misconfigured",
		ALPNProtocols: []string{"h2", "http/1.1"},
	})
	if err != nil {
		t.Fatalf("buildTLSFingerprintTransport failed: %v", err)
	}
	if transport.ForceAttemptHTTP2 {
		t.Fatal("TLS fingerprint transport must not enable Go HTTP/2")
	}
	if transport.DialTLSContext == nil {
		t.Fatal("expected custom DialTLSContext")
	}
}
