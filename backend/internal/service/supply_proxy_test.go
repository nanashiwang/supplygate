//go:build unit

package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type memorySupplierProxyRepo struct {
	ProxyRepository
	nextID  int64
	proxies []Proxy
}

func (r *memorySupplierProxyRepo) ListActive(_ context.Context) ([]Proxy, error) {
	out := make([]Proxy, 0, len(r.proxies))
	for _, p := range r.proxies {
		if p.Status == StatusActive {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *memorySupplierProxyRepo) Create(_ context.Context, p *Proxy) error {
	r.nextID++
	p.ID = r.nextID
	r.proxies = append(r.proxies, *p)
	return nil
}

type stubProxyProber struct {
	lastURL string
	info    *ProxyExitInfo
	latency int64
	err     error
}

func (s *stubProxyProber) ProbeProxy(_ context.Context, proxyURL string) (*ProxyExitInfo, int64, error) {
	s.lastURL = proxyURL
	return s.info, s.latency, s.err
}

func TestSupplierProxyValidationBlocksPrivateAndAllowsPublic(t *testing.T) {
	origResolve := resolveSupplierProxyIPs
	t.Cleanup(func() { resolveSupplierProxyIPs = origResolve })
	resolveSupplierProxyIPs = func(_ context.Context, host string) ([]net.IP, error) {
		switch host {
		case "proxy.public.example":
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		case "rebind.example":
			return []net.IP{net.ParseIP("10.0.0.5")}, nil
		default:
			return nil, errors.New("not found")
		}
	}

	ctx := context.Background()
	validCases := []SupplierProxyInput{
		{Protocol: "socks5", Host: "93.184.216.34", Port: 1080},
		{Protocol: "socks5h", Host: "proxy.public.example", Port: 1080, Username: "alice", Password: "secret"},
		{Protocol: "http", Host: "93.184.216.34", Port: 8080},
		{Protocol: "https", Host: "proxy.public.example", Port: 8443},
	}
	for _, tc := range validCases {
		p, err := normalizeSupplierProxyInput(ctx, &tc, true)
		require.NoError(t, err, tc)
		require.Equal(t, tc.Port, p.Port)
	}

	invalidCases := []SupplierProxyInput{
		{Protocol: "ftp", Host: "93.184.216.34", Port: 1080},
		{Protocol: "socks5", Host: "93.184.216.34", Port: 0},
		{Protocol: "socks5", Host: "93.184.216.34", Port: 70000},
		{Protocol: "socks5", Host: "127.0.0.1", Port: 1080},
		{Protocol: "socks5", Host: "10.0.0.1", Port: 1080},
		{Protocol: "socks5", Host: "172.16.0.10", Port: 1080},
		{Protocol: "socks5", Host: "192.168.1.2", Port: 1080},
		{Protocol: "socks5", Host: "169.254.169.254", Port: 80},
		{Protocol: "socks5", Host: "100.64.0.1", Port: 1080},
		{Protocol: "socks5", Host: "localhost", Port: 1080},
		{Protocol: "socks5", Host: "postgres", Port: 5432},
		{Protocol: "socks5", Host: "redis.internal", Port: 6379},
		{Protocol: "socks5", Host: "rebind.example", Port: 1080},
		{Protocol: "socks5", Host: "93.184.216.34", Port: 1080, Username: "only-user"},
		{Protocol: "socks5", Host: "93.184.216.34", Port: 1080, Password: "only-pass"},
	}
	for _, tc := range invalidCases {
		_, err := normalizeSupplierProxyInput(ctx, &tc, true)
		require.Error(t, err, "expected error for %+v", tc)
	}
}

func TestSupplierService_TestProxyAndReuseScopedProxyRow(t *testing.T) {
	origResolve := resolveSupplierProxyIPs
	t.Cleanup(func() { resolveSupplierProxyIPs = origResolve })
	resolveSupplierProxyIPs = func(_ context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}

	profiles := &supplierProfileRepoStub{
		existing: &SupplierProfile{ID: 42, UserID: 12, Status: SupplierStatusApproved},
	}
	proxies := &memorySupplierProxyRepo{}
	prober := &stubProxyProber{
		info:    &ProxyExitInfo{IP: "93.184.216.34", Country: "美国", CountryCode: "US", City: "Los Angeles"},
		latency: 112,
	}
	svc := NewSupplierService(profiles, nil, nil, proxies, nil, nil)
	svc.SetProxyProber(prober)

	res, err := svc.TestSupplierProxy(context.Background(), 12, SupplierProxyInput{
		Protocol: "socks5",
		Host:     "proxy.public.example",
		Port:     1080,
		Username: "u1",
		Password: "p1",
	})
	require.NoError(t, err)
	require.True(t, res.Success)
	require.Equal(t, int64(112), res.LatencyMs)
	require.Equal(t, "93.184.216.34", res.IPAddress)
	require.Equal(t, "socks5://u1:p1@proxy.public.example:1080", prober.lastURL)

	// Reusing identical proxy for the same supplier must not create duplicate rows,
	// while a different supplier gets an isolated proxy row.
	p, err := normalizeSupplierProxyInput(context.Background(), &SupplierProxyInput{
		Protocol: "socks5", Host: "93.184.216.34", Port: 1080, Username: "u1", Password: "p1",
	}, true)
	require.NoError(t, err)
	id1, _, err := svc.resolveOrCreateSupplierProxy(context.Background(), 42, p)
	require.NoError(t, err)
	id2, _, err := svc.resolveOrCreateSupplierProxy(context.Background(), 42, p)
	require.NoError(t, err)
	require.Equal(t, *id1, *id2)
	idOther, _, err := svc.resolveOrCreateSupplierProxy(context.Background(), 99, p)
	require.NoError(t, err)
	require.NotEqual(t, *id1, *idOther)
	require.Len(t, proxies.proxies, 2)
}

func TestSupplierTestTokenBindsProxyConfig(t *testing.T) {
	svc := NewSupplierService(nil, nil, nil, nil, nil, nil)
	base := grantForTest()
	base.ProxyMode = SupplyProxyModeCustom
	base.CustomProxy = &SupplierProxyInput{Protocol: "socks5", Host: "93.184.216.34", Port: 1080}
	require.NoError(t, prepareSupplyConnection(&base))

	now := time.Now()
	token, err := svc.signSupplierTestToken(supplierTestTokenPayload{
		SupplierID:      42,
		Operation:       "create",
		Platform:        base.Platform,
		Type:            base.Type,
		CredentialsHash: supplierCredentialsHash(base.Credentials),
		ProxyHash:       supplierProxyHash(base.ProxyMode, base.resolvedProxy),
		SupportedModels: base.SupportedModels,
		IssuedAtUnix:    now.Unix(),
		ExpiresAtUnix:   now.Add(10 * time.Minute).Unix(),
	})
	require.NoError(t, err)
	base.TestToken = token

	// Exact match succeeds
	_, err = svc.validateSupplierTestToken(42, "create", 0, base, base.SupportedModels)
	require.NoError(t, err)

	// Switching to system IP after testing with custom proxy fails
	swappedSystem := grantForTest()
	swappedSystem.ProxyMode = SupplyProxyModeSystem
	swappedSystem.TestToken = token
	require.NoError(t, prepareSupplyConnection(&swappedSystem))
	_, err = svc.validateSupplierTestToken(42, "create", 0, swappedSystem, swappedSystem.SupportedModels)
	require.ErrorContains(t, err, "SUPPLIER_TEST_TOKEN_MISMATCH")

	// Switching to a different custom proxy fails
	swappedProxy := grantForTest()
	swappedProxy.ProxyMode = SupplyProxyModeCustom
	swappedProxy.CustomProxy = &SupplierProxyInput{Protocol: "http", Host: "93.184.216.35", Port: 8080}
	swappedProxy.TestToken = token
	require.NoError(t, prepareSupplyConnection(&swappedProxy))
	_, err = svc.validateSupplierTestToken(42, "create", 0, swappedProxy, swappedProxy.SupportedModels)
	require.ErrorContains(t, err, "SUPPLIER_TEST_TOKEN_MISMATCH")

	// Transient pretest account carries proxy for AccountTestService
	transient := supplierInputToTransientAccount(base, 42)
	require.NotNil(t, transient.ProxyID)
	require.NotNil(t, transient.Proxy)
	require.Equal(t, "socks5://93.184.216.34:1080", transient.Proxy.URL())
	require.Equal(t, "custom", transient.Extra["supply_proxy_mode"])
	meta, ok := transient.Extra["supply_proxy"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "socks5", meta["protocol"])
	require.Equal(t, "93.184.216.34", meta["host"])
	require.Equal(t, 1080, meta["port"])
	require.Equal(t, false, meta["has_auth"])
	require.NotContains(t, meta, "password")

	// Keep mode works when existingProxy is attached during update
	gin.SetMode(gin.TestMode)
	keep := grantForTest()
	keep.ProxyMode = SupplyProxyModeKeep
	pid := int64(5)
	keep.existingProxyID = &pid
	keep.existingProxy = &Proxy{ID: 5, Protocol: "socks5", Host: "93.184.216.34", Port: 1080, Username: "u", Password: "p", Status: StatusActive}
	require.NoError(t, prepareSupplyConnection(&keep))
	require.Equal(t, SupplyProxyModeKeep, keep.ProxyMode)
	require.NotNil(t, keep.resolvedProxy)
	require.Equal(t, "socks5://u:p@93.184.216.34:1080", keep.resolvedProxy.URL())
	_ = httptest.NewRecorder()
	_ = http.MethodPost
}
