package service

import (
	"math"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// SupplierPriceSnapshot is immutable once priced. A pending row must never be
// charged at a different rate merely because a settings lookup failed.
type SupplierPriceSnapshot struct {
	SupplyMode  string           `json:"supply_mode,omitempty"`
	Channel     string           `json:"channel,omitempty"`
	Discount    float64          `json:"discount,omitempty"`
	Revision    int64            `json:"revision,omitempty"`
	OfficialUSD float64          `json:"official_usd,omitempty"`
	Condition   string           `json:"condition,omitempty"`
	Base        *SupplyBasePrice `json:"base,omitempty"`
	Source      string           `json:"source"`
	Platform    string           `json:"platform"`
	Model       string           `json:"model"`
	Mode        BillingMode      `json:"mode,omitempty"`
	Input       *float64         `json:"input,omitempty"`
	Output      *float64         `json:"output,omitempty"`
	CacheWrite  *float64         `json:"cache_write,omitempty"`
	CacheRead   *float64         `json:"cache_read,omitempty"`
	ImageOutput *float64         `json:"image_output,omitempty"`
	PerRequest  *float64         `json:"per_request,omitempty"`
	ReviewedBy  int64            `json:"reviewed_by,omitempty"`
}

func normalizeSupplierDefaultPricing(pricing []ChannelModelPricing) ([]ChannelModelPricing, error) {
	normalized := make([]ChannelModelPricing, 0, len(pricing))
	seen := make(map[string]bool)
	invalid := func(message string) error { return infraerrors.BadRequest("SUPPLIER_PRICING_INVALID", message) }
	for _, entry := range pricing {
		entry.Platform = strings.TrimSpace(entry.Platform)
		switch entry.Platform {
		case "", PlatformOpenAI, PlatformAnthropic, PlatformGemini, PlatformAntigravity:
		default:
			return nil, invalid("单价规则的平台无效")
		}
		entry.Models = normalizeSupportedModels(entry.Models)
		if len(entry.Models) == 0 || len(entry.Intervals) > 0 {
			return nil, invalid("请填写模型并使用固定单价")
		}
		for _, model := range entry.Models {
			key := entry.Platform + "\x00" + strings.ToLower(model)
			if seen[key] || strings.Contains(strings.TrimSuffix(model, "*"), "*") {
				return nil, invalid("模型规则重复或通配符位置错误")
			}
			seen[key] = true
		}
		hasTokenPrice := false
		for _, p := range []*float64{entry.InputPrice, entry.OutputPrice, entry.CacheWritePrice, entry.CacheReadPrice, entry.ImageOutputPrice} {
			if p == nil {
				continue
			}
			if *p < 0 || math.IsNaN(*p) || math.IsInf(*p, 0) {
				return nil, invalid("单价必须为非负数")
			}
			hasTokenPrice = true
		}
		switch entry.BillingMode {
		case "", BillingModeToken:
			entry.BillingMode = BillingModeToken
			if !hasTokenPrice || entry.PerRequestPrice != nil {
				return nil, invalid("请至少填写一项 Token 单价，可为零")
			}
		case BillingModeImage, BillingModePerRequest:
			if entry.PerRequestPrice == nil || *entry.PerRequestPrice < 0 || math.IsInf(*entry.PerRequestPrice, 0) || math.IsNaN(*entry.PerRequestPrice) {
				return nil, invalid("请填写有效的按次价格")
			}
		default:
			return nil, invalid("计费模式无效")
		}
		normalized = append(normalized, entry)
	}
	return normalized, nil
}

// Exact identifiers take precedence over prefixes. For equal matches prefer
// platform-specific prices. Among wildcard matches the longest prefix wins.
func supplierPriceForModel(rules []ChannelModelPricing, platform, model string) *ChannelModelPricing {
	var match *ChannelModelPricing
	best := -1
	model = strings.ToLower(strings.TrimSpace(model))
	for i := range rules {
		r := &rules[i]
		if r.Platform != "" && r.Platform != platform {
			continue
		}
		for _, pattern := range r.Models {
			pattern = strings.ToLower(pattern)
			score := 0
			switch {
			case pattern == model:
				score = 2 * (len(model) + 1)
			case strings.HasSuffix(pattern, "*") && strings.HasPrefix(model, strings.TrimSuffix(pattern, "*")):
				score = 2 * (len(pattern) - 1)
			default:
				continue
			}
			if r.Platform != "" {
				score++
			}
			if score > best {
				best = score
				match = r
			}
		}
	}
	return match
}

func resolveSupplierSettlementCost(rules []ChannelModelPricing, configErr error, bs *BillingService, platform, model string, tokens UsageTokens, count int, total float64) (float64, *SupplierPriceSnapshot) {
	snapshot := &SupplierPriceSnapshot{Source: "pending", Platform: platform, Model: strings.TrimSpace(model)}
	if configErr != nil || snapshot.Model == "" {
		return 0, snapshot
	}
	price := supplierPriceForModel(rules, platform, model)
	if price != nil {
		snapshot.Source = "unified"
	} else {
		// Only a successfully read table without a matching rule permits a
		// reference price. Historical supplier quotes are for display/audit only.
		snapshot.Source = "standard"
		if bs == nil {
			return total, snapshot
		}
		p, err := bs.GetModelPricing(snapshot.Model)
		if err != nil || p == nil {
			return total, snapshot
		}
		price = &ChannelModelPricing{BillingMode: BillingModeToken, InputPrice: &p.InputPricePerToken, OutputPrice: &p.OutputPricePerToken,
			CacheWritePrice: &p.CacheCreationPricePerToken, CacheReadPrice: &p.CacheReadPricePerToken, ImageOutputPrice: &p.ImageOutputPricePerToken}
	}
	snapshot.Mode = price.BillingMode
	snapshot.Input, snapshot.Output = price.InputPrice, price.OutputPrice
	snapshot.CacheWrite, snapshot.CacheRead = price.CacheWritePrice, price.CacheReadPrice
	snapshot.ImageOutput, snapshot.PerRequest = price.ImageOutputPrice, price.PerRequestPrice
	cost := calculateStatsCost(price, tokens, count)
	if cost == nil {
		if snapshot.Source == "standard" && total > 0 {
			return total, &SupplierPriceSnapshot{Source: "standard", Platform: platform, Model: snapshot.Model}
		}
		return 0, snapshot
	}
	return *cost, snapshot
}
