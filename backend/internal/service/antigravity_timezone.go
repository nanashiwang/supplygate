package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

// antigravityTimezoneExtraKey 允许为账号显式配置本地时区（IANA 名称或 ±HH:MM 偏移）。
// 未配置时按账号代理出口国家推断，使 <ADDITIONAL_METADATA> 的本地时间与出口 IP 地区一致。
const antigravityTimezoneExtraKey = "antigravity_timezone"

// antigravityCountryTimezones 出口国家代码到代表性 IANA 时区的映射。
// 跨多时区国家取主要时区，必要时可用 antigravity_timezone 覆盖。
var antigravityCountryTimezones = map[string]string{
	"AE": "Asia/Dubai",
	"AR": "America/Argentina/Buenos_Aires",
	"AT": "Europe/Vienna",
	"AU": "Australia/Sydney",
	"BD": "Asia/Dhaka",
	"BE": "Europe/Brussels",
	"BR": "America/Sao_Paulo",
	"CA": "America/Toronto",
	"CH": "Europe/Zurich",
	"CL": "America/Santiago",
	"CN": "Asia/Shanghai",
	"CO": "America/Bogota",
	"CZ": "Europe/Prague",
	"DE": "Europe/Berlin",
	"DK": "Europe/Copenhagen",
	"EG": "Africa/Cairo",
	"ES": "Europe/Madrid",
	"FI": "Europe/Helsinki",
	"FR": "Europe/Paris",
	"GB": "Europe/London",
	"GR": "Europe/Athens",
	"HK": "Asia/Hong_Kong",
	"HU": "Europe/Budapest",
	"ID": "Asia/Jakarta",
	"IE": "Europe/Dublin",
	"IL": "Asia/Jerusalem",
	"IN": "Asia/Kolkata",
	"IT": "Europe/Rome",
	"JP": "Asia/Tokyo",
	"KE": "Africa/Nairobi",
	"KR": "Asia/Seoul",
	"KZ": "Asia/Almaty",
	"MX": "America/Mexico_City",
	"MY": "Asia/Kuala_Lumpur",
	"NG": "Africa/Lagos",
	"NL": "Europe/Amsterdam",
	"NO": "Europe/Oslo",
	"NZ": "Pacific/Auckland",
	"PH": "Asia/Manila",
	"PK": "Asia/Karachi",
	"PL": "Europe/Warsaw",
	"PT": "Europe/Lisbon",
	"RO": "Europe/Bucharest",
	"RU": "Europe/Moscow",
	"SA": "Asia/Riyadh",
	"SE": "Europe/Stockholm",
	"SG": "Asia/Singapore",
	"TH": "Asia/Bangkok",
	"TR": "Europe/Istanbul",
	"TW": "Asia/Taipei",
	"UA": "Europe/Kyiv",
	"US": "America/New_York",
	"VN": "Asia/Ho_Chi_Minh",
	"ZA": "Africa/Johannesburg",
}

// AntigravityExplicitTimezone 返回账号显式配置的时区；未配置或无法解析时返回 nil。
func (a *Account) AntigravityExplicitTimezone() *time.Location {
	if a == nil {
		return nil
	}
	return parseAntigravityTimezone(a.GetExtraString(antigravityTimezoneExtraKey))
}

// ParseAntigravityTimezone 解析 IANA 时区名或 ±HH:MM / ±HHMM / ±HH 固定偏移。
func ParseAntigravityTimezone(raw string) *time.Location {
	return parseAntigravityTimezone(raw)
}

func parseAntigravityTimezone(raw string) *time.Location {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.EqualFold(raw, "UTC") || strings.EqualFold(raw, "Z") {
		return time.UTC
	}
	if loc, err := time.LoadLocation(raw); err == nil {
		return loc
	}
	offset, ok := parseFixedTimezoneOffset(raw)
	if !ok {
		return nil
	}
	return time.FixedZone(formatFixedTimezoneOffset(offset), offset)
}

func parseFixedTimezoneOffset(raw string) (int, bool) {
	if len(raw) < 2 {
		return 0, false
	}
	sign := 1
	switch raw[0] {
	case '+':
	case '-':
		sign = -1
	default:
		return 0, false
	}
	body := strings.ReplaceAll(raw[1:], ":", "")
	if len(body) == 2 {
		hours, err := strconv.Atoi(body)
		if err != nil || hours > 14 {
			return 0, false
		}
		return sign * hours * 3600, true
	}
	if len(body) == 4 {
		hours, err1 := strconv.Atoi(body[:2])
		minutes, err2 := strconv.Atoi(body[2:])
		if err1 != nil || err2 != nil || hours > 14 || minutes > 59 {
			return 0, false
		}
		return sign * (hours*3600 + minutes*60), true
	}
	return 0, false
}

func formatFixedTimezoneOffset(offset int) string {
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	return sign + strconv.Itoa(offset/3600) + ":" + strconv.Itoa((offset%3600)/60)
}

// antigravityTimezoneFromCountry 返回出口国家代码对应的时区；未知国家返回 nil。
func antigravityTimezoneFromCountry(countryCode string) *time.Location {
	code := strings.ToUpper(strings.TrimSpace(countryCode))
	if code == "" {
		return nil
	}
	name, ok := antigravityCountryTimezones[code]
	if !ok {
		return nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return loc
}

type antigravityProxyTimezoneEntry struct {
	loc     *time.Location
	expires time.Time
}

type antigravityProxyTimezoneCache struct {
	mu      sync.Mutex
	entries map[int64]antigravityProxyTimezoneEntry
}

const antigravityProxyTimezoneTTL = 10 * time.Minute

func (c *antigravityProxyTimezoneCache) get(proxyID int64, now time.Time) (*time.Location, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[proxyID]
	if !ok || now.After(entry.expires) {
		return nil, false
	}
	return entry.loc, true
}

func (c *antigravityProxyTimezoneCache) set(proxyID int64, loc *time.Location, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[int64]antigravityProxyTimezoneEntry)
	}
	c.entries[proxyID] = antigravityProxyTimezoneEntry{loc: loc, expires: now.Add(antigravityProxyTimezoneTTL)}
}

// AntigravityTimezone 返回该账号请求应使用的本地时区：
//  1. 账号 Extra 中显式配置的 antigravity_timezone；
//  2. 按账号绑定代理的出口国家推断；
//  3. 回退到服务器时区。
func (s *AntigravityGatewayService) AntigravityTimezone(ctx context.Context, account *Account) *time.Location {
	if account != nil {
		if loc := account.AntigravityExplicitTimezone(); loc != nil {
			return loc
		}
		if account.ProxyID != nil && s != nil && s.proxyLatencyCache != nil {
			if loc := s.proxyTimezone(ctx, *account.ProxyID); loc != nil {
				return loc
			}
		}
	}
	return time.Local
}

func (s *AntigravityGatewayService) proxyTimezone(ctx context.Context, proxyID int64) *time.Location {
	if proxyID <= 0 || s.proxyLatencyCache == nil {
		return nil
	}
	now := time.Now()
	if loc, ok := s.proxyTimezoneCache.get(proxyID, now); ok {
		return loc
	}
	infos, err := s.proxyLatencyCache.GetProxyLatencies(ctx, []int64{proxyID})
	if err != nil {
		return nil
	}
	var loc *time.Location
	if info := infos[proxyID]; info != nil {
		loc = antigravityTimezoneFromCountry(info.CountryCode)
	}
	s.proxyTimezoneCache.set(proxyID, loc, now)
	return loc
}

// ErrAntigravityProxyUnavailable 表示账号已绑定代理但代理不可用。
// 此时必须失败而不是静默直连，避免出口 IP 漂移到服务器 IP。
var ErrAntigravityProxyUnavailable = errors.New("antigravity account proxy is bound but unavailable")

// AntigravityProxyURL 返回账号应使用的代理 URL。
// 未绑定代理时返回空字符串（直连）；已绑定但代理缺失、ID 不一致或非 active 时返回错误。
func AntigravityProxyURL(account *Account) (string, error) {
	if account == nil {
		return "", nil
	}
	// 授权和模型请求必须使用同一出口，包括尚未入库的供号自定义代理。
	if account.supplyPreflight != nil || account.IsSupplyAntigravity() {
		proxyURL, err := account.antigravitySupplyProxyURL()
		if err != nil {
			return "", ErrAntigravityProxyUnavailable
		}
		return proxyURL, nil
	}
	if account.ProxyID == nil || *account.ProxyID == 0 {
		return "", nil
	}
	proxy := account.Proxy
	if *account.ProxyID < 0 || proxy == nil || proxy.ID != *account.ProxyID || !proxy.IsActive() {
		return "", ErrAntigravityProxyUnavailable
	}
	return proxy.URL(), nil
}
