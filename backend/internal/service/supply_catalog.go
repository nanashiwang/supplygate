package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
)

const (
	SupplyCatalogKey       = "supplier_quote_catalog_v1"
	SupplyModeAPI          = "api"
	SupplyModeSubscription = "subscription"
)

var (
	ErrCatalogChanged         = infraerrors.Conflict("SUPPLY_CATALOG_CHANGED", "报价已更新，请刷新后重新核对")
	ErrSupplyQuoteUnavailable = infraerrors.Conflict("SUPPLY_QUOTE_UNAVAILABLE", "该接入方式或模型暂无有效报价，请重新选择")
)

// All bases are USD. Token prices are per million in the editor and API.
type SupplyBasePrice struct {
	Input             float64 `json:"input"`
	Output            float64 `json:"output"`
	CacheRead         float64 `json:"cache_read"`
	CacheWrite        float64 `json:"cache_write"`
	ImageOutput       float64 `json:"image_output,omitempty"`
	PerRequest        float64 `json:"per_request,omitempty"`
	PerImage          float64 `json:"per_image,omitempty"`
	PriorityInput     float64 `json:"priority_input,omitempty"`
	PriorityOutput    float64 `json:"priority_output,omitempty"`
	PriorityCacheRead float64 `json:"priority_cache_read,omitempty"`
	CacheHour         float64 `json:"cache_hour,omitempty"`
	LongContext       int     `json:"long_context,omitempty"`
	LongInput         float64 `json:"long_input,omitempty"`
	LongOutput        float64 `json:"long_output,omitempty"`
}

func (p SupplyBasePrice) mode() BillingMode {
	if p.PerImage > 0 {
		return BillingModeImage
	}
	if p.PerRequest > 0 {
		return BillingModePerRequest
	}
	return BillingModeToken
}

func (p SupplyBasePrice) valid() bool {
	for _, x := range []float64{p.Input, p.Output, p.CacheRead, p.CacheWrite, p.ImageOutput, p.PerRequest, p.PerImage, p.PriorityInput, p.PriorityOutput, p.PriorityCacheRead, p.CacheHour, p.LongInput, p.LongOutput} {
		if x < 0 || x > 1e7 || math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	if p.PerRequest > 0 {
		return p == (SupplyBasePrice{PerRequest: p.PerRequest})
	}
	if p.PerImage > 0 {
		return p == (SupplyBasePrice{PerImage: p.PerImage})
	}
	return (p.Input > 0 || p.Output > 0 || p.ImageOutput > 0) && p.LongContext >= 0 &&
		(p.LongContext == 0 || (p.LongInput >= 1 && p.LongOutput >= 1))
}

// Never substitute a similarly named model, a different channel's price
// override or the retail key's multiplier for the official USD tariff.
func (s *BillingService) exactSupplyBase(model string) *SupplyBasePrice {
	if model == "" || s == nil || s.pricingService == nil {
		return nil
	}
	p := s.pricingService
	p.mu.RLock()
	item := p.pricingData[model]
	if item == nil {
		item = p.pricingData[strings.ToLower(model)]
	}
	p.mu.RUnlock()
	if item == nil {
		return nil
	}
	// The exact row exists. Reuse the same standard long-context policy
	// applied to this row by the rest of the billing service.
	base := &SupplyBasePrice{
		Input: item.InputCostPerToken * 1e6, Output: item.OutputCostPerToken * 1e6,
		CacheRead: item.CacheReadInputTokenCost * 1e6, CacheWrite: item.CacheCreationInputTokenCost * 1e6,
		ImageOutput: item.OutputCostPerImageToken * 1e6, CacheHour: item.CacheCreationInputTokenCostAbove1hr * 1e6,
		PriorityInput: item.InputCostPerTokenPriority * 1e6, PriorityOutput: item.OutputCostPerTokenPriority * 1e6,
		PriorityCacheRead: item.CacheReadInputTokenCostPriority * 1e6,
		LongContext:       item.LongContextInputTokenThreshold, LongInput: item.LongContextInputCostMultiplier, LongOutput: item.LongContextOutputCostMultiplier,
	}
	policy := s.applyModelSpecificPricingPolicy(model, &ModelPricing{
		LongContextInputThreshold: base.LongContext, LongContextInputMultiplier: base.LongInput, LongContextOutputMultiplier: base.LongOutput,
	})
	base.LongContext, base.LongInput, base.LongOutput = policy.LongContextInputThreshold, policy.LongContextInputMultiplier, policy.LongContextOutputMultiplier
	if !base.valid() {
		return nil
	}
	return base
}

// SupplyQuote is a draft row until published. A series or conditional offer
// may be staged without a model or ratio. Neither can be guessed at runtime.
type SupplyQuote struct {
	Mode          string   `json:"mode"`
	Channel       string   `json:"channel"`
	Model         string   `json:"model"`
	Platform      string   `json:"platform"`
	Auth          string   `json:"auth"`
	BaseURL       string   `json:"base_url"`
	Discount      *float64 `json:"discount"`
	Enabled       bool     `json:"enabled"`
	Family        string   `json:"family,omitempty"`
	Condition     string   `json:"condition,omitempty"`
	ReferenceCNY  *float64 `json:"reference_cny,omitempty"`
	ReferenceUnit string   `json:"reference_unit,omitempty"`
	// Only an explicitly reviewed manual USD tariff or an exact match in
	// the system's pricing data may become the fixed published base.
	Manual *SupplyBasePrice `json:"manual,omitempty"`
	Base   *SupplyBasePrice `json:"base,omitempty"`
	Issue  string           `json:"issue,omitempty"`
}

type SupplyCatalog struct {
	Revision          int64         `json:"revision"`
	PublishedRevision int64         `json:"published_revision"`
	PublishedAt       *time.Time    `json:"published_at,omitempty"`
	Draft             []SupplyQuote `json:"draft"`
	Live              []SupplyQuote `json:"live"`
}

type SupplyCatalogView struct {
	*SupplyCatalog
	Endpoints        []SupplyEndpoint `json:"endpoints"`
	GeminiReady      bool             `json:"gemini_ready"`
	ProjectReady     bool             `json:"project_ready"`
	AntigravityReady bool             `json:"antigravity_ready"`
}

// Draft prices and reference data are deliberately absent from the supplier API.
type SupplyMarket struct {
	Revision   int64         `json:"revision"`
	Configured bool          `json:"configured"`
	Offers     []SupplyQuote `json:"offers"`
}

type supplyCatalogStore interface {
	StoreSupplyCatalog(ctx context.Context, previous, next string) (bool, error)
	ReadSupplyCatalog(ctx context.Context, known time.Time) (string, time.Time, error)
}

type catalogIndex struct {
	updated time.Time
	book    *SupplyCatalog
	prices  map[string]*SupplyQuote
}

func quoteKey(mode, channel, model string) string {
	return mode + "\x00" + strings.ToLower(strings.TrimSpace(channel)) + "\x00" + strings.ToLower(strings.TrimSpace(model))
}

func (q SupplyQuote) key() string { return quoteKey(q.Mode, q.Channel, q.Model) }

func decodeCatalog(raw string) (*SupplyCatalog, error) {
	if raw == "" {
		return &SupplyCatalog{Draft: []SupplyQuote{}, Live: []SupplyQuote{}}, nil
	}
	var book SupplyCatalog
	if err := json.Unmarshal([]byte(raw), &book); err != nil || book.Revision < 1 || book.Live == nil || book.Draft == nil || book.PublishedRevision > book.Revision {
		return nil, fmt.Errorf("invalid supplier price catalog")
	}
	return &book, nil
}

// The DB revision is checked on every priced selection, including when another
// instance publishes. Reuse the immutable decoded index while it is current.
func (s *SettingService) supplyPrices(ctx context.Context) (*catalogIndex, error) {
	if s == nil || s.settingRepo == nil {
		return nil, ErrSupplyQuoteUnavailable
	}
	cached := s.supplyCatalog.Load()
	var known time.Time
	if cached != nil {
		known = cached.updated
	}
	var raw string
	var updated time.Time
	var err error
	if repo, ok := s.settingRepo.(supplyCatalogStore); ok {
		raw, updated, err = repo.ReadSupplyCatalog(ctx, known)
		if err == nil && cached != nil && updated.Equal(known) {
			return cached, nil
		}
	} else {
		raw, err = s.settingRepo.GetValue(ctx, SupplyCatalogKey)
	}
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return nil, err
	}
	book, err := decodeCatalog(raw)
	if err != nil {
		return nil, err
	}
	idx := &catalogIndex{updated: updated, book: book, prices: make(map[string]*SupplyQuote, len(book.Live))}
	for i := range book.Live {
		q := &book.Live[i]
		if !q.Enabled || q.Model == "" || q.Discount == nil || *q.Discount <= 0 || *q.Discount > 1 || q.Base == nil || !q.Base.valid() || idx.prices[q.key()] != nil {
			return nil, ErrSupplyQuoteUnavailable
		}
		idx.prices[q.key()] = q
	}
	if !updated.IsZero() {
		s.supplyCatalog.Store(idx)
	}
	return idx, nil
}

func (s *SupplierService) SupplyMarket(ctx context.Context) (*SupplyMarket, error) {
	idx, err := s.settingService.supplyPrices(ctx)
	if err != nil {
		return nil, err
	}
	result := &SupplyMarket{Revision: idx.book.PublishedRevision, Configured: idx.book.Revision > 0, Offers: []SupplyQuote{}}
	for _, q := range idx.book.Live {
		if !s.quoteEndpointReady(q) {
			continue
		}
		q.Manual, q.ReferenceCNY, q.ReferenceUnit = nil, nil, ""
		result.Offers = append(result.Offers, q)
	}
	return result, nil
}

func (s *SupplierService) GetSupplyCatalog(ctx context.Context) (*SupplyCatalogView, error) {
	book, _, err := s.readSupplyCatalog(ctx)
	if err != nil {
		return nil, err
	}
	return s.reviewCatalog(book), nil
}

func (s *SupplierService) readSupplyCatalog(ctx context.Context) (*SupplyCatalog, string, error) {
	if s.settingService == nil || s.settingService.settingRepo == nil {
		return nil, "", ErrSupplyQuoteUnavailable
	}
	raw, err := s.settingService.settingRepo.GetValue(ctx, SupplyCatalogKey)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return nil, "", err
	}
	book, err := decodeCatalog(raw)
	return book, raw, err
}

func invalidQuote(msg string) error { return infraerrors.BadRequest("SUPPLY_QUOTE_INVALID", msg) }

func (s *SupplierService) SaveSupplyDraft(ctx context.Context, revision int64, rows []SupplyQuote) (*SupplyCatalogView, error) {
	book, previous, err := s.readSupplyCatalog(ctx)
	if err != nil {
		return nil, err
	}
	if revision != book.Revision {
		return nil, ErrCatalogChanged
	}
	if rows == nil || len(rows) > 2000 {
		return nil, invalidQuote("请提交完整的报价列表，最多 2000 行")
	}
	for i := range rows {
		if err := normalizeQuote(&rows[i]); err != nil {
			return nil, invalidQuote(fmt.Sprintf("第 %d 行 · %s", i+1, err.Error()))
		}
	}
	book.Draft = rows
	for i := range book.Draft {
		q := &book.Draft[i]
		q.Base = q.Manual
		if q.Base == nil {
			q.Base = s.billingService.exactSupplyBase(q.Model)
		}
	}
	return s.storeSupplyCatalog(ctx, book, previous)
}

func normalizeQuote(q *SupplyQuote) error {
	q.Base = nil
	q.Issue = ""
	q.Channel = strings.TrimSpace(q.Channel)
	q.Model = strings.TrimSpace(q.Model)
	q.Family = strings.TrimSpace(q.Family)
	q.Condition = strings.TrimSpace(q.Condition)
	q.BaseURL = strings.TrimSpace(q.BaseURL)
	if q.Mode != SupplyModeAPI && q.Mode != SupplyModeSubscription {
		return errors.New("选择订阅账号或官方 API Key")
	}
	if q.Channel == "" || utf8.RuneCountInString(q.Channel) > 64 || utf8.RuneCountInString(q.Family) > 80 || utf8.RuneCountInString(q.Condition) > 160 ||
		strings.IndexFunc(q.Channel+q.Family+q.Condition, unicode.IsControl) >= 0 {
		return errors.New("请检查订阅类型或 API 渠道名称及条件")
	}
	// usage_logs.model, requested_model and upstream_model are VARCHAR(100).
	if q.Model != "" && (len(q.Model) > 100 || !supplyModelName.MatchString(q.Model)) {
		return errors.New("请使用不超过 100 个字符的具体模型标识")
	}
	if IsRetiredGeminiModel(q.Platform, q.Model) {
		return errors.New("该 Gemini 模型已下架，请移除该行或选择其他模型")
	}
	if q.Platform != "" && q.Platform != PlatformOpenAI && q.Platform != PlatformAnthropic && q.Platform != PlatformGemini && q.Platform != PlatformAntigravity {
		return errors.New("接口协议无效")
	}
	if q.Auth == "" {
		q.Auth = "key"
	}
	project := q.Auth == "project" && q.Mode == SupplyModeSubscription && q.Platform == PlatformGemini
	antigravity := q.Auth == "refresh_token" && q.Mode == SupplyModeSubscription && q.Platform == PlatformAntigravity
	gemini := q.Auth == "gemini_oauth" && q.Mode == SupplyModeSubscription && q.Platform == PlatformGemini
	if q.Auth != "key" && !project && !antigravity && !gemini {
		return errors.New("授权类型与模式不匹配")
	}
	if len(q.BaseURL) > 512 || strings.ContainsAny(q.BaseURL, "\r\n\t\x00?#@") {
		return errors.New("接口地址无效")
	}
	if q.Discount != nil {
		x := *q.Discount
		if x <= 0 || x > 1 || math.IsNaN(x) || math.Abs(x*1e4-math.Round(x*1e4)) > 1e-8 {
			return errors.New("折扣应大于 0 且不超过 100%，最多两位百分数小数")
		}
	}
	if q.ReferenceCNY != nil && (*q.ReferenceCNY < 0 || *q.ReferenceCNY > 1e7 || math.IsNaN(*q.ReferenceCNY)) {
		return errors.New("人民币参考价无效")
	}
	if q.ReferenceUnit != "" && q.ReferenceUnit != "USD" && q.ReferenceUnit != "CNY" {
		return errors.New("参考基数无效")
	}
	if q.Manual != nil && !q.Manual.valid() {
		return errors.New("请核对美元基价，按次、按图和按 Token 只能选一种")
	}
	return nil
}

func (s *SupplierService) quoteEndpointReady(q SupplyQuote) bool {
	if q.Auth == "gemini_oauth" {
		return q.Mode == SupplyModeSubscription && q.Platform == PlatformGemini && q.BaseURL == geminicli.GeminiCliBaseURL && s.geminiSubscription != nil
	}
	if q.Mode == SupplyModeSubscription && q.Platform == PlatformGemini && q.Auth == "key" {
		return false
	}
	if q.Auth == "project" {
		return q.Mode == SupplyModeSubscription && q.Platform == PlatformGemini && q.BaseURL == geminicli.AIStudioBaseURL && s.oauth != nil
	}
	if q.Auth == "refresh_token" {
		return q.Mode == SupplyModeSubscription && q.Platform == PlatformAntigravity && q.BaseURL == supplyAntigravityBaseURL && s.antigravity != nil
	}
	return q.Auth == "key" && supplyEndpointAllowed(q.Platform, q.BaseURL)
}

func supplyEndpointAllowed(platform, base string) bool {
	if platform == PlatformAntigravity && base == supplyAntigravityBaseURL {
		return true
	}
	for _, ep := range SupplyEndpoints() {
		if ep.Platform == platform && ep.BaseURL == base {
			return true
		}
	}
	return false
}

func supplyEndpointMatches(platform, quoteBaseURL, accountBaseURL string) bool {
	if platform == PlatformGemini && quoteBaseURL == geminicli.GeminiCliBaseURL {
		return accountBaseURL == quoteBaseURL
	}
	if !supplyEndpointAllowed(platform, quoteBaseURL) {
		return false
	}
	if isDynamicSupplyEndpointTemplate(platform, quoteBaseURL) {
		canonical, ok := normalizeAzureSupplyBaseURL(platform, accountBaseURL)
		return ok && canonical == accountBaseURL
	}
	return quoteBaseURL == accountBaseURL
}

func (s *SupplierService) reviewCatalog(book *SupplyCatalog) *SupplyCatalogView {
	for i := range book.Draft {
		q := &book.Draft[i]
		q.Issue = ""
		switch {
		case q.Model == "":
			q.Issue = "请指定具体模型"
		case q.Discount == nil:
			q.Issue = "请核对美元折扣"
		case !s.quoteEndpointReady(*q):
			if q.Auth == "project" {
				q.Issue = "请配置 Google 项目授权"
			} else if q.Auth == "gemini_oauth" {
				q.Issue = "请配置 Gemini 订阅授权"
			} else if q.Mode == SupplyModeSubscription && q.Platform == PlatformGemini {
				q.Issue = "Gemini 订阅请选择 Google One / Code Assist 授权，API Key 请使用官方密钥模式"
			} else if q.Auth == "refresh_token" {
				q.Issue = "请配置 Antigravity 授权"
			} else {
				q.Issue = "请选择已核准的接口"
			}
		case q.Base == nil || !q.Base.valid():
			q.Issue = "缺少该型号的美元基价"
		}
	}
	return &SupplyCatalogView{SupplyCatalog: book, Endpoints: SupplyEndpoints(), ProjectReady: s.oauth != nil, GeminiReady: s.geminiSubscription != nil, AntigravityReady: s.antigravity != nil}
}

// Publishing is a separate operation on an already saved version. No client
// can smuggle changes in with the publish request or overwrite a newer draft.
func (s *SupplierService) PublishSupplyCatalog(ctx context.Context, revision int64) (*SupplyCatalogView, error) {
	book, previous, err := s.readSupplyCatalog(ctx)
	if err != nil {
		return nil, err
	}
	if revision == 0 || revision != book.Revision {
		return nil, ErrCatalogChanged
	}
	s.reviewCatalog(book)
	live := make([]SupplyQuote, 0, len(book.Draft))
	seen := map[string]bool{}
	channels := map[string]SupplyQuote{}
	for i, q := range book.Draft {
		if !q.Enabled {
			continue
		}
		if q.Issue != "" {
			return nil, invalidQuote(fmt.Sprintf("第 %d 行 · %s", i+1, q.Issue))
		}
		if seen[q.key()] {
			return nil, invalidQuote("同一订阅类型或 API 渠道下，每个模型只能启用一个报价")
		}
		seen[q.key()] = true
		k := quoteKey(q.Mode, q.Channel, "")
		if p, ok := channels[k]; ok {
			if p.Platform != q.Platform || p.Auth != q.Auth || p.BaseURL != q.BaseURL || p.Channel != q.Channel {
				return nil, invalidQuote("同一订阅类型或 API 渠道请使用一致的名称、授权方式与接口")
			}
			// Subscription channels identify a series. Each model keeps its
			// own official USD base, while the series has one payout rate.
			if q.Mode == SupplyModeSubscription && *p.Discount != *q.Discount {
				return nil, invalidQuote(fmt.Sprintf("订阅类型 %s 的所有型号须使用相同的结算比例", q.Channel))
			}
		}
		channels[k] = q
		q.ReferenceCNY, q.ReferenceUnit = nil, ""
		live = append(live, q)
	}
	now := time.Now().UTC()
	book.Live, book.PublishedAt, book.PublishedRevision = live, &now, book.Revision+1
	return s.storeSupplyCatalog(ctx, book, previous)
}

func (s *SupplierService) storeSupplyCatalog(ctx context.Context, book *SupplyCatalog, previous string) (*SupplyCatalogView, error) {
	for i := range book.Draft {
		book.Draft[i].Issue = ""
	}
	book.Revision++
	raw, err := json.Marshal(book)
	if err != nil {
		return nil, err
	}
	repo, ok := s.settingService.settingRepo.(supplyCatalogStore)
	if !ok {
		return nil, ErrSupplyQuoteUnavailable
	}
	saved, err := repo.StoreSupplyCatalog(ctx, previous, string(raw))
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, ErrCatalogChanged
	}
	return s.reviewCatalog(book), nil
}

func (s *SupplierService) StartSupplyProject(ctx context.Context, userID int64, channel, project string, consent bool) (*SupplyOAuthStart, error) {
	market, err := s.SupplyMarket(ctx)
	if err != nil {
		return nil, err
	}
	for _, q := range market.Offers {
		if q.Auth == "project" && q.Channel == channel && q.Mode == SupplyModeSubscription {
			return s.startProjectGrant(ctx, userID, project, consent, q.Channel)
		}
	}
	return nil, ErrSupplyQuoteUnavailable
}

func (a *Account) SupplyMode() string {
	if a == nil || a.OwnerType != AccountOwnerTypeSupplier {
		return ""
	}
	mode, _ := a.Extra["supply_mode"].(string)
	return mode
}

func (a *Account) SupplyChannel() string {
	if a == nil || a.OwnerType != AccountOwnerTypeSupplier {
		return ""
	}
	channel, _ := a.Extra["supply_channel"].(string)
	return channel
}

// A key for an approved subscription API and a delegated project are distinct
// from a personal identity. The operator fixes the destination for each offer.
func (s *SupplierService) prepareSupplyInput(ctx context.Context, userID int64, in *SupplierAccountInput) error {
	if err := s.prepareSupplyGrant(ctx, userID, in); err != nil {
		return err
	}
	if in.SupplyMode == "" && in.SupplyChannel == "" {
		if s.settingService == nil || in.legacyRenewal {
			return nil
		}
		idx, err := s.settingService.supplyPrices(ctx)
		if err != nil {
			return err
		}
		if idx.book.Revision != 0 {
			return ErrSupplyQuoteUnavailable
		}
		return nil
	}
	idx, err := s.settingService.supplyPrices(ctx)
	if err != nil {
		return err
	}
	if in.CatalogRevision == 0 || idx.book.PublishedRevision != in.CatalogRevision {
		return ErrCatalogChanged
	}
	auth := "key"
	if in.ConnectionKind == "oauth" {
		if in.Platform == PlatformAntigravity {
			auth = "refresh_token"
		} else if in.oauthGrant != nil && isGeminiSubscription(in.oauthGrant.OAuthType) {
			auth = "gemini_oauth"
		} else {
			auth = "project"
		}
	} else if in.ConnectionKind != "api" {
		return ErrSupplyQuoteUnavailable
	}
	accountBaseURL, _ := in.Credentials["base_url"].(string)
	for _, model := range in.SupportedModels {
		q := idx.prices[quoteKey(in.SupplyMode, in.SupplyChannel, model)]
		if q == nil || q.Model != model || q.Channel != in.SupplyChannel || q.Platform != in.Platform || q.Auth != auth || !supplyEndpointMatches(q.Platform, q.BaseURL, accountBaseURL) || !s.quoteEndpointReady(*q) {
			return ErrSupplyQuoteUnavailable
		}
		// A working credential alone cannot prove a subscription type,
		// including when it is the only type offered for this model.
		if q.Mode == SupplyModeSubscription || q.Condition != "" {
			in.requireReview = true
			continue
		}
		for _, other := range idx.book.Live {
			if other.key() != q.key() && other.Auth == auth && other.BaseURL == q.BaseURL && strings.EqualFold(other.Model, q.Model) &&
				(*other.Discount != *q.Discount || *other.Base != *q.Base) {
				in.requireReview = true
				break
			}
		}
	}
	in.Extra["supply_mode"] = in.SupplyMode
	in.Extra["supply_channel"] = in.SupplyChannel
	return nil
}

func (a *Account) IsSupplyAntigravity() bool {
	return a != nil && a.OwnerType == AccountOwnerTypeSupplier && a.Type == AccountTypeOAuth && a.Platform == PlatformAntigravity &&
		((a.SupplyMode() == SupplyModeSubscription && a.SupplyChannel() != "") || !a.usesSupplyCatalog()) &&
		a.GetCredential(sealedSupplyKey) != "" && a.GetCredential("base_url") == supplyAntigravityBaseURL
}

func (a *Account) IsSupplyGeminiSubscription() bool {
	return a != nil && a.OwnerType == AccountOwnerTypeSupplier && a.Type == AccountTypeOAuth && a.Platform == PlatformGemini &&
		a.SupplyMode() == SupplyModeSubscription && a.SupplyChannel() != "" && isGeminiSubscription(a.GetCredential("oauth_type")) &&
		a.GetCredential("project_id") != "" && a.GetCredential("supply_quota_project") == "" && a.GetCredential("base_url") == geminicli.GeminiCliBaseURL &&
		a.GetCredential(sealedSupplyKey) != "" && a.ProxyID == nil
}

func (a *Account) IsSupplyOAuth() bool {
	return a.IsSupplyProject() || a.IsSupplyAntigravity() || a.IsSupplyGeminiSubscription()
}

func (a *Account) IsSupplyProject() bool {
	return a != nil && a.OwnerType == AccountOwnerTypeSupplier && a.Type == AccountTypeOAuth && a.Platform == PlatformGemini &&
		((a.SupplyMode() == SupplyModeSubscription && a.SupplyChannel() != "") || !a.usesSupplyCatalog()) &&
		a.GetCredential("oauth_type") == "ai_studio" &&
		a.GetCredential("supply_quota_project") != "" && a.GetCredential("base_url") == geminicli.AIStudioBaseURL &&
		a.GetCredential(sealedSupplyKey) != "" && a.ProxyID == nil
}

func (idx *catalogIndex) findAccountOffer(a *Account, model string) *SupplyQuote {
	if idx == nil || a == nil || a.SupplierID == nil || len(a.SupportedModels) == 0 || model == "" || !a.IsModelSupported(model) {
		return nil
	}
	q := idx.prices[quoteKey(a.SupplyMode(), a.SupplyChannel(), model)]
	if q == nil || q.Channel != a.SupplyChannel() || q.Platform != a.Platform || !supplyEndpointMatches(q.Platform, q.BaseURL, a.GetCredential("base_url")) {
		return nil
	}
	if (q.Auth == "key" && a.Type == AccountTypeAPIKey) || (q.Auth == "project" && a.IsSupplyProject()) ||
		(q.Auth == "gemini_oauth" && a.IsSupplyGeminiSubscription()) || (q.Auth == "refresh_token" && a.IsSupplyAntigravity()) {
		return q
	}
	return nil
}

func (s *SupplierService) checkSupplyDispatch(ctx context.Context, a *Account) error {
	if a.Type != AccountTypeAPIKey && !a.IsSupplyOAuth() {
		return infraerrors.BadRequest("SUPPLIER_API_REQUIRED", "请选择可调用的订阅授权或官方 API Key")
	}
	if a.SupplyMode() == "" && a.SupplyChannel() == "" {
		return nil
	}
	models := a.ActiveSupportedModels()
	if len(models) == 0 ||
		(a.IsSupplyProject() && s.oauth == nil) || (a.IsSupplyGeminiSubscription() && s.geminiSubscription == nil) ||
		(a.Type == AccountTypeOAuth && a.Platform == PlatformAntigravity && s.antigravity == nil) {
		return ErrSupplyQuoteUnavailable
	}
	idx, err := s.settingService.supplyPrices(ctx)
	if err != nil {
		return err
	}
	for _, model := range models {
		if idx.findAccountOffer(a, model) == nil {
			return ErrSupplyQuoteUnavailable
		}
	}
	return nil
}
