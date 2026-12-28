package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
)

const (
	SupplyProxyModeSystem = "system"
	SupplyProxyModeCustom = "custom"
	SupplyProxyModeKeep   = "keep"
)

// SupplierProxyInput describes a supplier-configured custom outbound proxy.
// Modeled after CRS proxy configuration (protocol + host + port + optional auth).
type SupplierProxyInput struct {
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// SupplierProxyTestResult returns sanitized exit info from probing a custom proxy.
type SupplierProxyTestResult struct {
	Success     bool   `json:"success"`
	Message     string `json:"message"`
	LatencyMs   int64  `json:"latency_ms,omitempty"`
	IPAddress   string `json:"ip_address,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	Region      string `json:"region,omitempty"`
	City        string `json:"city,omitempty"`
}

var (
	supplierProxyCGNATPrefix = netip.MustParsePrefix("100.64.0.0/10")
	// Overridable in unit tests so host validation tests stay deterministic and offline.
	resolveSupplierProxyIPs = defaultResolveSupplierProxyIPs
)

func defaultResolveSupplierProxyIPs(ctx context.Context, host string) ([]net.IP, error) {
	resolveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return net.DefaultResolver.LookupIP(resolveCtx, "ip", host)
}

func isBlockedSupplierProxyIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if supplierProxyCGNATPrefix.Contains(addr) {
		return true
	}
	return false
}

func validateSupplierProxyHost(ctx context.Context, rawHost string, resolveDNS bool) (string, error) {
	host := strings.TrimSpace(rawHost)
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimSpace(host[1 : len(host)-1])
	}
	if host == "" || len(host) > 255 {
		return "", infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "请填写有效的代理主机地址")
	}
	if strings.ContainsAny(host, " \t\r\n/@?#\\") {
		return "", infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "代理主机地址格式不正确")
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".localhost") ||
		strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return "", infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "不允许使用本地或内网代理地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedSupplierProxyIP(ip) {
			return "", infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "不允许使用内网、回环或保留 IP 作为代理地址")
		}
		return ip.String(), nil
	}
	if strings.Contains(host, ":") || !strings.Contains(lower, ".") {
		return "", infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "代理主机必须是公网 IP 或完整域名")
	}
	if resolveDNS {
		ips, err := resolveSupplierProxyIPs(ctx, lower)
		if err != nil || len(ips) == 0 {
			return "", infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "无法解析代理域名，请核对主机地址")
		}
		for _, ip := range ips {
			if isBlockedSupplierProxyIP(ip) {
				return "", infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "代理域名解析到了不允许的内网或保留地址")
			}
		}
	}
	return lower, nil
}

func normalizeSupplierProxyInput(ctx context.Context, cfg *SupplierProxyInput, resolveDNS bool) (*Proxy, error) {
	if cfg == nil {
		return nil, infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "请填写自定义代理配置")
	}
	protocol := strings.ToLower(strings.TrimSpace(cfg.Protocol))
	switch protocol {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "仅支持 SOCKS5、HTTP 或 HTTPS 代理协议")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "代理端口必须在 1 到 65535 之间")
	}
	host, err := validateSupplierProxyHost(ctx, cfg.Host, resolveDNS)
	if err != nil {
		return nil, err
	}
	username := strings.TrimSpace(cfg.Username)
	password := cfg.Password
	if strings.ContainsAny(username, "\r\n\x00") || strings.ContainsAny(password, "\r\n\x00") {
		return nil, infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "代理认证信息包含非法字符")
	}
	if utf8.RuneCountInString(username) > 100 || utf8.RuneCountInString(password) > 100 {
		return nil, infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "代理用户名和密码长度不能超过 100 字符")
	}
	if (username == "") != (password == "") {
		return nil, infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "填写代理认证时，用户名和密码需要同时提供")
	}
	p := &Proxy{
		Protocol: protocol,
		Host:     host,
		Port:     cfg.Port,
		Username: username,
		Password: password,
		Status:   StatusActive,
	}
	// Fail-fast: verify proxy URL parses cleanly (socks5 auto-upgrades to socks5h on dial).
	if _, parsed, err := proxyurl.Parse(p.URL()); err != nil || parsed == nil {
		return nil, infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "代理地址格式无效，请检查后重试")
	}
	return p, nil
}

func prepareSupplierProxy(ctx context.Context, input *SupplierAccountInput, resolveDNS bool) error {
	mode := strings.ToLower(strings.TrimSpace(input.ProxyMode))
	if mode == "" {
		if input.CustomProxy != nil && (strings.TrimSpace(input.CustomProxy.Host) != "" || input.CustomProxy.Port != 0) {
			mode = SupplyProxyModeCustom
		} else {
			mode = SupplyProxyModeSystem
		}
	}
	switch mode {
	case SupplyProxyModeSystem:
		input.ProxyMode = SupplyProxyModeSystem
		input.CustomProxy = nil
		input.resolvedProxy = nil
		applySupplierProxyMetadata(input.Extra, SupplyProxyModeSystem, nil)
		return nil
	case SupplyProxyModeKeep:
		if input.existingProxyID == nil || input.existingProxy == nil {
			return infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "当前账号未配置可保留的自定义代理，请重新选择代理方式")
		}
		if _, err := validateSupplierProxyHost(ctx, input.existingProxy.Host, resolveDNS); err != nil {
			return err
		}
		input.ProxyMode = SupplyProxyModeKeep
		input.CustomProxy = nil
		cp := *input.existingProxy
		input.resolvedProxy = &cp
		applySupplierProxyMetadata(input.Extra, SupplyProxyModeCustom, &cp)
		return nil
	case SupplyProxyModeCustom:
		p, err := normalizeSupplierProxyInput(ctx, input.CustomProxy, resolveDNS)
		if err != nil {
			return err
		}
		input.ProxyMode = SupplyProxyModeCustom
		input.resolvedProxy = p
		applySupplierProxyMetadata(input.Extra, SupplyProxyModeCustom, p)
		return nil
	default:
		return infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "无效的代理模式")
	}
}

func applySupplierProxyMetadata(extra map[string]any, mode string, p *Proxy) {
	if extra == nil {
		return
	}
	if mode == SupplyProxyModeCustom && p != nil {
		extra["supply_proxy_mode"] = SupplyProxyModeCustom
		extra["supply_proxy"] = map[string]any{
			"protocol": p.Protocol,
			"host":     p.Host,
			"port":     p.Port,
			"has_auth": p.Username != "" && p.Password != "",
		}
		return
	}
	extra["supply_proxy_mode"] = SupplyProxyModeSystem
	delete(extra, "supply_proxy")
}

// SupplierProxySummary only returns the current supplier's own custom endpoint.
// Do not expose system proxy addresses, proxy IDs, usernames or passwords.
func (a *Account) SupplierProxySummary() map[string]any {
	if a == nil || a.OwnerType != AccountOwnerTypeSupplier || a.SupplierID == nil ||
		a.ProxyID == nil || a.Proxy == nil || a.Proxy.ID != *a.ProxyID ||
		a.Extra["supply_proxy_mode"] != SupplyProxyModeCustom ||
		!strings.HasPrefix(a.Proxy.Name, fmt.Sprintf("供号#%d · ", *a.SupplierID)) {
		return nil
	}
	out := make(map[string]any)
	applySupplierProxyMetadata(out, SupplyProxyModeCustom, a.Proxy)
	return out
}

func supplierProxyHash(mode string, p *Proxy) string {
	if mode == SupplyProxyModeSystem || p == nil {
		return SupplyProxyModeSystem
	}
	raw := fmt.Sprintf("%s|%s|%d|%s|%s", p.Protocol, p.Host, p.Port, p.Username, p.Password)
	sum := sha256.Sum256([]byte(raw))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func supplierProxyName(supplierID int64, p *Proxy) string {
	name := fmt.Sprintf("供号#%d · %s://%s:%d", supplierID, p.Protocol, p.Host, p.Port)
	runes := []rune(name)
	if len(runes) > 100 {
		return string(runes[:100])
	}
	return name
}

func isSupplierOwnedProxy(account *Account) bool {
	if account == nil || account.ProxyID == nil || account.Proxy == nil {
		return false
	}
	if account.Extra != nil {
		if mode, _ := account.Extra["supply_proxy_mode"].(string); mode == SupplyProxyModeCustom {
			return true
		}
	}
	if account.SupplierID != nil && strings.HasPrefix(account.Proxy.Name, fmt.Sprintf("供号#%d · ", *account.SupplierID)) {
		return true
	}
	return IsSupplierScopedProxyName(account.Proxy.Name)
}

// resolveSupplierSystemProxy picks or preserves an active healthy platform
// system proxy for supplier accounts submitted in "system" mode, enforcing the
// global lifetime cap (MaxSystemProxyLifetimeUses = 3) without falling back to direct.
// When keyChanged is true, the old system proxy binding is released and a fresh
// proxy (preferring a different IP below the lifetime cap) is selected.
// Gemini project OAuth supplies stay direct (ProxyID == nil) by design.
func (s *SupplierService) resolveSupplierSystemProxy(ctx context.Context, existing *Account, hintedProxyID *int64, keyChanged bool) (*int64, *Proxy, error) {
	if s == nil || s.proxyRepo == nil {
		return nil, nil, nil
	}
	pool := s.getSystemProxyPool()

	var existingSysProxyID *int64
	if existing != nil && existing.ProxyID != nil && *existing.ProxyID > 0 && !isSupplierOwnedProxy(existing) {
		pid := *existing.ProxyID
		existingSysProxyID = &pid
	}

	if !keyChanged {
		if hintedProxyID != nil && *hintedProxyID > 0 {
			if existingSysProxyID != nil && *existingSysProxyID == *hintedProxyID {
				// Same-key renewal on its currently bound proxy: allow continuing even
				// if the proxy already reached 3 lifetime uses (no new slot consumed).
				if p, ok, err := pool.IsHealthySystemProxy(ctx, *hintedProxyID); err != nil {
					return nil, nil, err
				} else if ok && p != nil {
					id := p.ID
					return &id, p, nil
				}
			} else {
				if p, ok, err := pool.IsHealthySystemProxyWithCapacity(ctx, *hintedProxyID); err != nil {
					return nil, nil, err
				} else if ok && p != nil {
					id := p.ID
					return &id, p, nil
				}
			}
		}
		if existingSysProxyID != nil {
			if p, ok, err := pool.IsHealthySystemProxy(ctx, *existingSysProxyID); err != nil {
				return nil, nil, err
			} else if ok && p != nil {
				id := p.ID
				return &id, p, nil
			}
		}
		picked, err := pool.PickOne(ctx)
		if err != nil {
			return nil, nil, err
		}
		if picked == nil {
			return nil, nil, newSupplierNoAvailableSystemProxyError()
		}
		id := picked.ID
		return &id, picked, nil
	}

	// Key changed on an existing account: release the previous binding and pick
	// a proxy with remaining lifetime quota (< 3), preferring a different IP first.
	if hintedProxyID != nil && *hintedProxyID > 0 {
		if p, ok, err := pool.IsHealthySystemProxyWithCapacity(ctx, *hintedProxyID); err != nil {
			return nil, nil, err
		} else if ok && p != nil {
			id := p.ID
			return &id, p, nil
		}
	}

	if existingSysProxyID != nil {
		if picked, err := pool.PickOne(ctx, *existingSysProxyID); err != nil {
			return nil, nil, err
		} else if picked != nil {
			id := picked.ID
			return &id, picked, nil
		}
	}

	picked, err := pool.PickOne(ctx)
	if err != nil {
		return nil, nil, err
	}
	if picked == nil {
		return nil, nil, newSupplierNoAvailableSystemProxyError()
	}
	id := picked.ID
	return &id, picked, nil
}

func (s *SupplierService) resolveOrCreateSupplierProxy(ctx context.Context, supplierID int64, p *Proxy) (*int64, *Proxy, error) {
	if p == nil {
		return nil, nil, nil
	}
	if s.proxyRepo == nil {
		return nil, nil, infraerrors.ServiceUnavailable("SUPPLIER_PROXY_UNAVAILABLE", "代理服务暂不可用，请稍后重试")
	}
	name := supplierProxyName(supplierID, p)
	active, err := s.proxyRepo.ListActive(ctx)
	if err != nil {
		return nil, nil, err
	}
	for i := range active {
		item := active[i]
		if item.Name == name && item.Protocol == p.Protocol && item.Host == p.Host && item.Port == p.Port &&
			item.Username == p.Username && item.Password == p.Password && item.IsActive() {
			id := item.ID
			cp := item
			return &id, &cp, nil
		}
	}
	created := &Proxy{
		Name:     name,
		Protocol: p.Protocol,
		Host:     p.Host,
		Port:     p.Port,
		Username: p.Username,
		Password: p.Password,
		Status:   StatusActive,
	}
	if err := s.proxyRepo.Create(ctx, created); err != nil {
		return nil, nil, err
	}
	id := created.ID
	return &id, created, nil
}

func (s *SupplierService) SetProxyProber(prober ProxyExitInfoProber) {
	if s == nil {
		return
	}
	s.proxyProber = prober
}

func (s *SupplierService) SetProxyLatencyCache(cache ProxyLatencyCache) {
	if s == nil {
		return
	}
	s.systemProxyPoolMu.Lock()
	defer s.systemProxyPoolMu.Unlock()
	s.proxyLatencyCache = cache
	s.systemProxyPool = nil
}

func (s *SupplierService) getSystemProxyPool() *SystemProxyPool {
	s.systemProxyPoolMu.Lock()
	defer s.systemProxyPoolMu.Unlock()
	if s.systemProxyPool == nil {
		s.systemProxyPool = NewSystemProxyPool(s.proxyRepo, s.proxyLatencyCache)
	}
	return s.systemProxyPool
}

func (s *SupplierService) TestSupplierProxy(ctx context.Context, userID int64, input SupplierProxyInput) (*SupplierProxyTestResult, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !supplierAccountSubmissionEnabled(profile) {
		return nil, infraerrors.Forbidden("SUPPLIER_NOT_APPROVED", "supplier account submission is not approved")
	}
	p, err := normalizeSupplierProxyInput(ctx, &input, true)
	if err != nil {
		return nil, err
	}
	if s.proxyProber == nil {
		return nil, infraerrors.ServiceUnavailable("SUPPLIER_PROXY_TEST_UNAVAILABLE", "代理检测服务暂不可用")
	}
	exitInfo, latencyMs, err := s.proxyProber.ProbeProxy(ctx, p.URL())
	if err != nil {
		return &SupplierProxyTestResult{
			Success: false,
			Message: "代理连接失败，请核对协议、地址、端口和认证信息",
		}, nil
	}
	result := &SupplierProxyTestResult{
		Success:   true,
		Message:   "代理连接正常",
		LatencyMs: latencyMs,
	}
	if exitInfo != nil {
		result.IPAddress = exitInfo.IP
		result.Country = exitInfo.Country
		result.CountryCode = exitInfo.CountryCode
		result.Region = exitInfo.Region
		result.City = exitInfo.City
	}
	return result, nil
}
