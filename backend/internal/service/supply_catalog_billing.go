package service

import (
	"context"
	"strings"
)

// The quote belongs to the request. A stream may finish after a price change
// or after a supplier stops accepting traffic.
type selectedSupplyPrice struct {
	quote    *SupplyQuote
	revision int64
}

func (a *Account) usesSupplyCatalog() bool {
	return a != nil && (a.SupplyMode() != "" || a.SupplyChannel() != "")
}

func selectWithSupplyPrices(ctx context.Context, settings *SettingService, model string,
	excluded map[int64]struct{}, pick func(map[int64]struct{}) (*AccountSelectionResult, error),
) (*AccountSelectionResult, error) {
	var idx *catalogIndex
	var skipped map[int64]struct{}
	for {
		selection, err := pick(excluded)
		if err != nil || selection == nil || !selection.Account.usesSupplyCatalog() {
			return selection, err
		}
		a := selection.Account
		if idx == nil {
			idx, err = settings.supplyPrices(ctx)
		}
		if err == nil {
			if q := idx.findAccountOffer(a, model); q != nil {
				// Never attach prices to an account in the shared scheduler cache.
				account := *a
				account.supplyOffer = &selectedSupplyPrice{q, idx.book.PublishedRevision}
				account.RateMultiplier = nil
				result := *selection
				result.Account = &account
				return &result, nil
			}
		}
		if selection.ReleaseFunc != nil {
			selection.ReleaseFunc()
		}
		if err != nil {
			return nil, err
		}
		if _, duplicate := excluded[a.ID]; duplicate {
			return nil, ErrNoAvailableAccounts
		}
		if skipped == nil {
			skipped = make(map[int64]struct{}, len(excluded)+1)
			for id := range excluded {
				skipped[id] = struct{}{}
			}
			excluded = skipped
		}
		skipped[a.ID] = struct{}{}
	}
}

func (p *selectedSupplyPrice) cost(bs *BillingService, tokens UsageTokens, images int, tier string) *CostBreakdown {
	if p == nil || p.quote == nil || p.quote.Discount == nil || p.quote.Base == nil {
		return nil
	}
	base, discount := p.quote.Base, *p.quote.Discount
	bd := &CostBreakdown{}
	switch base.mode() {
	case BillingModePerRequest:
		bd.TotalCost = base.PerRequest
	case BillingModeImage:
		if images <= 0 {
			return nil
		}
		bd.TotalCost = base.PerImage * float64(images)
	default:
		if tokens == (UsageTokens{}) {
			// A missing upstream usage report is not evidence of a free call.
			return nil
		}
		pricing := &ModelPricing{
			InputPricePerToken: base.Input / 1e6, OutputPricePerToken: base.Output / 1e6,
			InputPricePerTokenPriority: base.PriorityInput / 1e6, OutputPricePerTokenPriority: base.PriorityOutput / 1e6,
			CacheReadPricePerToken: base.CacheRead / 1e6, CacheReadPricePerTokenPriority: base.PriorityCacheRead / 1e6,
			CacheCreationPricePerToken: base.CacheWrite / 1e6, CacheCreation5mPrice: base.CacheWrite / 1e6,
			CacheCreation1hPrice: base.CacheHour / 1e6, SupportsCacheBreakdown: base.CacheHour > 0,
			ImageOutputPricePerToken:  base.ImageOutput / 1e6,
			LongContextInputThreshold: base.LongContext, LongContextInputMultiplier: base.LongInput, LongContextOutputMultiplier: base.LongOutput,
		}
		bd = bs.computeTokenBreakdown(pricing, tokens, discount, tier, true)
	}
	bd.BillingMode = string(base.mode())
	bd.ActualCost = bd.TotalCost * discount
	return bd
}

func (p *selectedSupplyPrice) snapshot(official float64) *SupplierPriceSnapshot {
	q := p.quote
	return &SupplierPriceSnapshot{
		Source: "catalog", Platform: q.Platform, Model: q.Model, Mode: q.Base.mode(),
		SupplyMode: q.Mode, Channel: q.Channel, Discount: *q.Discount, Revision: p.revision,
		OfficialUSD: official, Base: q.Base, Condition: q.Condition,
	}
}

// The same amount is used for the operator's key and supplier settlement.
// Never fall back to a group price or a similarly named model after dispatch.
func catalogUsage(a *Account, bs *BillingService, model string, tokens UsageTokens, images int, tier string) (*CostBreakdown, *SupplierPriceSnapshot) {
	p := a.supplyOffer
	if p != nil && strings.EqualFold(strings.TrimSpace(model), p.quote.Model) {
		if cost := p.cost(bs, tokens, images, tier); cost != nil {
			return cost, p.snapshot(cost.TotalCost)
		}
	}
	return &CostBreakdown{}, &SupplierPriceSnapshot{Source: "pending", Platform: a.Platform, Model: model, SupplyMode: a.SupplyMode(), Channel: a.SupplyChannel()}
}

func (u *UsageLog) isQuotedSupply() bool {
	return u != nil && u.SupplierID != nil && u.SupplierPricing != nil && u.SupplierPricing.SupplyMode != ""
}

func applyCatalogUsage(log *UsageLog, price *SupplierPriceSnapshot) {
	rate, amount := 1.0, log.ActualCost
	log.SupplierPricing = price
	log.AccountStatsCost = &amount
	log.AccountRateMultiplier = &rate
	log.RateMultiplier = price.Discount
}

func (s *SupplierService) reviewPendingQuote(idx *catalogIndex, u *UsageLog, tokens UsageTokens, operatorID int64) error {
	pending := u.SupplierPricing
	q := idx.prices[quoteKey(pending.SupplyMode, pending.Channel, pending.Model)]
	if q == nil || q.Platform != pending.Platform {
		return ErrSupplierPricingPending
	}
	selected := &selectedSupplyPrice{quote: q, revision: idx.book.PublishedRevision}
	tier := ""
	if u.ServiceTier != nil {
		tier = *u.ServiceTier
	}
	cost := selected.cost(s.billingService, tokens, u.ImageCount, tier)
	if cost == nil {
		return ErrSupplierPricingPending
	}
	u.SupplierPricing = selected.snapshot(cost.TotalCost)
	u.SupplierPricing.ReviewedBy = operatorID
	u.AccountStatsCost = &cost.ActualCost
	return nil
}
