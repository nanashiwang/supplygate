//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type catalogMemory struct {
	SettingRepository
	raw     string
	version time.Time
	broken  bool
}

func (m *catalogMemory) GetValue(_ context.Context, key string) (string, error) {
	if key != SupplyCatalogKey || m.raw == "" {
		return "", ErrSettingNotFound
	}
	return m.raw, nil
}
func (m *catalogMemory) StoreSupplyCatalog(_ context.Context, previous, next string) (bool, error) {
	if previous != m.raw {
		return false, nil
	}
	m.raw = next
	m.version = m.version.Add(time.Second)
	return true, nil
}
func (m *catalogMemory) ReadSupplyCatalog(_ context.Context, known time.Time) (string, time.Time, error) {
	if m.broken {
		return "", time.Time{}, errors.New("read failed")
	}
	if known.Equal(m.version) {
		return "", m.version, nil
	}
	return m.raw, m.version, nil
}

func sampleQuote() SupplyQuote {
	return SupplyQuote{
		Mode: SupplyModeAPI, Channel: "Example A", Model: "sample-1", Platform: PlatformOpenAI, Auth: "key",
		BaseURL: "https://api.openai.com/v1", Discount: floatPtr(0.3), Enabled: true,
		Manual:       &SupplyBasePrice{Input: 2, Output: 7, CacheRead: 1, CacheWrite: 4, CacheHour: 6},
		ReferenceCNY: floatPtr(45), ReferenceUnit: "CNY",
	}
}
func sampleCatalog() (*SupplierService, *catalogMemory) {
	repo := &catalogMemory{}
	return &SupplierService{settingService: &SettingService{settingRepo: repo}}, repo
}
func submitCatalog(t *testing.T, s *SupplierService, revision int64, quotes ...SupplyQuote) int64 {
	t.Helper()
	saved, err := s.SaveSupplyDraft(t.Context(), revision, quotes)
	require.NoError(t, err)
	result, err := s.PublishSupplyCatalog(t.Context(), saved.Revision)
	require.NoError(t, err)
	return result.PublishedRevision
}

func TestSupplyCatalogDraftIsolationAndExactBase(t *testing.T) {
	ctx := t.Context()
	s, _ := sampleCatalog()
	prices := map[string]*LiteLLMModelPricing{"sample-1": {InputCostPerToken: 0.000002, OutputCostPerToken: 0.000007}}
	s.billingService = &BillingService{pricingService: &PricingService{pricingData: prices}}
	q := sampleQuote()
	q.Manual = nil
	q.Base = &SupplyBasePrice{PerRequest: 999}
	missing := q
	missing.Model = "sample-1-unknown"
	missing.Enabled = false
	tier := SupplyQuote{Mode: SupplyModeSubscription, Channel: "Example B", Family: "Series", Condition: "limited"}
	draft, err := s.SaveSupplyDraft(ctx, 0, []SupplyQuote{q, missing, tier})
	require.NoError(t, err)
	require.Equal(t, 2.0, draft.Draft[0].Base.Input)
	require.Nil(t, draft.Draft[1].Base)
	require.NotEmpty(t, draft.Draft[1].Issue)
	require.NotEmpty(t, draft.Draft[2].Issue)
	market, err := s.SupplyMarket(ctx)
	require.NoError(t, err)
	require.Empty(t, market.Offers)
	require.True(t, market.Configured)
	_, err = s.SaveSupplyDraft(ctx, 0, []SupplyQuote{})
	require.ErrorIs(t, err, ErrCatalogChanged)
	prices["sample-1"].InputCostPerToken = 0.000008
	_, err = s.PublishSupplyCatalog(ctx, draft.Revision)
	require.NoError(t, err)
	_, err = s.PublishSupplyCatalog(ctx, draft.Revision)
	require.ErrorIs(t, err, ErrCatalogChanged)
	market, err = s.SupplyMarket(ctx)
	require.NoError(t, err)
	require.Len(t, market.Offers, 1)
	require.Equal(t, 2.0, market.Offers[0].Base.Input, "the reviewed tariff is pinned")
	raw, err := json.Marshal(market)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "reference")
	require.NotContains(t, string(raw), "limited")
	require.NotContains(t, string(raw), "manual")
	q.Discount = floatPtr(0.42)
	newDraft, err := s.SaveSupplyDraft(ctx, market.Revision, []SupplyQuote{q})
	require.NoError(t, err)
	require.Equal(t, 8.0, newDraft.Draft[0].Base.Input)
	market, err = s.SupplyMarket(ctx)
	require.NoError(t, err)
	require.Equal(t, 0.3, *market.Offers[0].Discount)
	require.Equal(t, 2.0, market.Offers[0].Base.Input)
}

func TestSupplyCatalogRejectsAmbiguousOrUnapprovedOffers(t *testing.T) {
	ctx := t.Context()
	for _, change := range []func(*SupplyQuote){
		func(q *SupplyQuote) { q.Model = "*" },
		func(q *SupplyQuote) { q.Model = strings.Repeat("m", 101) },
		func(q *SupplyQuote) { q.Channel = "" },
		func(q *SupplyQuote) { q.Auth = "project" },
		func(q *SupplyQuote) { q.Discount = floatPtr(0) },
		func(q *SupplyQuote) { q.Discount = floatPtr(2) },
		func(q *SupplyQuote) { q.Discount = floatPtr(0.13456) },
		func(q *SupplyQuote) { q.Manual.PerRequest = 1 },
		func(q *SupplyQuote) { q.Manual.Output = -1 },
		func(q *SupplyQuote) { q.ReferenceUnit = "guess" },
	} {
		s, _ := sampleCatalog()
		q := sampleQuote()
		change(&q)
		_, err := s.SaveSupplyDraft(ctx, 0, []SupplyQuote{q})
		require.Error(t, err)
	}
	for _, change := range []func(*SupplyQuote){
		func(q *SupplyQuote) { q.Model = "" },
		func(q *SupplyQuote) { q.Channel = "EXAMPLE A" },
		func(q *SupplyQuote) { q.BaseURL = "https://unknown.invalid/v1" },
		func(q *SupplyQuote) { q.Discount = nil },
		func(q *SupplyQuote) { q.Manual = nil },
		func(q *SupplyQuote) {
			q.Model = "sample-2"
			q.Platform = PlatformAnthropic
			q.BaseURL = "https://api.anthropic.com"
		},
	} {
		s, _ := sampleCatalog()
		q := sampleQuote()
		change(&q)
		draft, err := s.SaveSupplyDraft(ctx, 0, []SupplyQuote{q, sampleQuote()})
		require.NoError(t, err)
		_, err = s.PublishSupplyCatalog(ctx, draft.Revision)
		require.Error(t, err)
		market, err := s.SupplyMarket(ctx)
		require.NoError(t, err)
		require.Empty(t, market.Offers)
	}
}

func TestSupplyCatalogSubscriptionSeriesRate(t *testing.T) {
	s, _ := sampleCatalog()
	q := sampleQuote()
	q.Mode, q.Channel, q.Discount = SupplyModeSubscription, "Claude", floatPtr(0.6101)
	b := q
	b.Model, b.Manual, b.Discount = "sample-2", &SupplyBasePrice{Input: 3, Output: 15}, floatPtr(0.6696)
	draft, err := s.SaveSupplyDraft(t.Context(), 0, []SupplyQuote{q, b})
	require.NoError(t, err)
	_, err = s.PublishSupplyCatalog(t.Context(), draft.Revision)
	require.ErrorContains(t, err, "相同的结算比例")

	code := q
	code.Channel, code.Discount = "Claude Code", b.Discount
	api1, api2 := q, b
	api1.Mode, api2.Mode = SupplyModeAPI, SupplyModeAPI
	b.Discount = q.Discount
	submitCatalog(t, s, draft.Revision, q, b, code, api1, api2)
	idx, err := s.settingService.supplyPrices(t.Context())
	require.NoError(t, err)
	for _, row := range []SupplyQuote{q, b, code, api1, api2} {
		match := idx.prices[row.key()]
		require.NotNil(t, match)
		require.Equal(t, row.Discount, match.Discount)
		require.Equal(t, row.Manual, match.Base)
	}
}

func TestSupplyCatalogSubscriptionSettlement(t *testing.T) {
	s, _ := sampleCatalog()
	// Two subscriptions and an API key can serve exactly the same model.
	// Billing must use the selected account's offer, independent of row order.
	claude := sampleQuote()
	claude.Platform, claude.BaseURL = PlatformAnthropic, "https://api.anthropic.com"
	claude.Mode, claude.Channel, claude.Discount = SupplyModeSubscription, "Claude", floatPtr(0.6101)
	code, api, gemini := claude, claude, claude
	code.Channel, code.Discount = "Claude Code", floatPtr(0.6696)
	api.Mode, api.Discount = SupplyModeAPI, floatPtr(0.9)
	gemini.Platform, gemini.BaseURL = PlatformGemini, geminicli.AIStudioBaseURL
	gemini.Mode, gemini.Channel, gemini.Discount = SupplyModeAPI, "Gemini", floatPtr(0.253)
	rev := submitCatalog(t, s, 0, code, api, gemini, claude)

	for _, tc := range []struct {
		quote SupplyQuote
		want  float64
	}{{claude, 61.01}, {code, 66.96}, {gemini, 25.30}, {api, 90}} {
		q := tc.quote
		selection, err := selectWithSupplyPrices(t.Context(), s.settingService, q.Model, nil,
			func(map[int64]struct{}) (*AccountSelectionResult, error) {
				return &AccountSelectionResult{Account: quotedAccount(q)}, nil
			})
		require.NoError(t, err)
		cost, snapshot := catalogUsage(selection.Account, &BillingService{}, q.Model,
			UsageTokens{InputTokens: 15_000_000, OutputTokens: 10_000_000}, 0, "")
		require.Equal(t, q.Channel, snapshot.Channel)
		require.Equal(t, q.Mode, snapshot.SupplyMode)
		require.Equal(t, rev, snapshot.Revision)
		require.InDelta(t, 100, snapshot.OfficialUSD, 1e-9)
		log := &UsageLog{ActualCost: cost.ActualCost}
		applyCatalogUsage(log, snapshot)
		require.InDelta(t, tc.want, *log.AccountStatsCost, 1e-9)
		require.Equal(t, 1.0, *log.AccountRateMultiplier)
	}
}

func TestSupplyCatalogSingleSubscriptionRequiresReview(t *testing.T) {
	s, _ := sampleCatalog()
	q := sampleQuote()
	q.Mode, q.Channel = SupplyModeSubscription, "Example"
	in := SupplierAccountInput{Name: "Example", Type: AccountTypeAPIKey, Platform: q.Platform,
		ConnectionKind: "api", Authorized: true, SupportedModels: []string{q.Model},
		SupplyMode: q.Mode, SupplyChannel: q.Channel, CatalogRevision: submitCatalog(t, s, 0, q),
		Credentials: map[string]any{"base_url": q.BaseURL, "api_key": "fixture-project-only"}}
	require.NoError(t, s.prepareSupplyInput(t.Context(), 12, &in))
	require.True(t, in.requireReview)
}

func TestSupplyCatalogGPTSubscriptionNeedsOwnPublishedRate(t *testing.T) {
	ctx := t.Context()
	s, _ := sampleCatalog()
	api := sampleQuote()
	api.Channel, api.Model = "OpenAI", "gpt-5-mini"
	gpt := api
	gpt.Mode, gpt.Channel, gpt.Discount, gpt.Enabled = SupplyModeSubscription, "GPT", nil, false
	rev := submitCatalog(t, s, 0, api, gpt)
	request := SupplierAccountInput{
		Name: "GPT", Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Authorized: true,
		ConnectionKind: "api", SupplyMode: gpt.Mode, SupplyChannel: gpt.Channel, CatalogRevision: rev,
		SupportedModels: []string{gpt.Model}, Credentials: map[string]any{"base_url": gpt.BaseURL, "api_key": "fixture-only"},
	}
	require.ErrorIs(t, s.prepareSupplyInput(ctx, 1, &request), ErrSupplyQuoteUnavailable)
	gpt.Enabled = true
	draft, err := s.SaveSupplyDraft(ctx, rev, []SupplyQuote{api, gpt})
	require.NoError(t, err)
	_, err = s.PublishSupplyCatalog(ctx, draft.Revision)
	require.Error(t, err, "an API price must never substitute for a missing subscription rate")

	gpt.Discount = floatPtr(0.3725)
	draft, err = s.SaveSupplyDraft(ctx, draft.Revision, []SupplyQuote{api, gpt})
	require.NoError(t, err)
	market, err := s.SupplyMarket(ctx)
	require.NoError(t, err)
	require.Len(t, market.Offers, 1)
	require.Equal(t, api.Discount, market.Offers[0].Discount)
	published, err := s.PublishSupplyCatalog(ctx, draft.Revision)
	require.NoError(t, err)
	request.CatalogRevision = published.PublishedRevision
	require.NoError(t, s.prepareSupplyInput(ctx, 1, &request))
	require.True(t, request.requireReview)
	idx, err := s.settingService.supplyPrices(ctx)
	require.NoError(t, err)
	require.Equal(t, api.Discount, idx.findAccountOffer(quotedAccount(api), api.Model).Discount)
	require.Equal(t, gpt.Discount, idx.findAccountOffer(quotedAccount(gpt), gpt.Model).Discount)
}

func TestSupplyCatalogBindsModeChannelAndConsent(t *testing.T) {
	ctx := t.Context()
	s, _ := sampleCatalog()
	q := sampleQuote()
	b := q
	b.Mode, b.Discount = SupplyModeSubscription, floatPtr(0.75)
	rev := submitCatalog(t, s, 0, q, b)
	input := func() SupplierAccountInput {
		return SupplierAccountInput{Name: "Example", Type: AccountTypeAPIKey, Platform: q.Platform,
			ConnectionKind: "api", Authorized: true, SupportedModels: []string{q.Model},
			SupplyMode: b.Mode, SupplyChannel: b.Channel, CatalogRevision: rev,
			Credentials: map[string]any{"base_url": q.BaseURL, "api_key": "fixture-project-only"}}
	}
	good := input()
	require.NoError(t, s.prepareSupplyInput(ctx, 12, &good))
	require.True(t, good.requireReview, "keys alone do not prove tier eligibility")
	require.Equal(t, "subscription", good.Extra["supply_mode"])
	require.Equal(t, b.Channel, good.Extra["supply_channel"])
	for _, change := range []func(*SupplierAccountInput){
		func(i *SupplierAccountInput) { i.Authorized = false },
		func(i *SupplierAccountInput) { i.SupplyMode = ""; i.SupplyChannel = "" },
		func(i *SupplierAccountInput) { i.SupplyChannel = "Example B" },
		func(i *SupplierAccountInput) { i.CatalogRevision++ },
		func(i *SupplierAccountInput) { i.SupportedModels = []string{"none"} },
		func(i *SupplierAccountInput) {
			i.Credentials["base_url"] = "https://api.anthropic.com"
			i.Platform = PlatformAnthropic
		},
		func(i *SupplierAccountInput) { i.ConnectionKind = "oauth" },
	} {
		bad := input()
		change(&bad)
		require.Error(t, s.prepareSupplyInput(ctx, 12, &bad))
	}
}

func TestSupplyCatalogEnforcesProjectOwnerAndChannel(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := supplyOAuthFixture(t)
	s.settingService = &SettingService{settingRepo: &catalogMemory{}}
	q := sampleQuote()
	q.Auth, q.Mode, q.Platform, q.BaseURL, q.Model = "project", SupplyModeSubscription, PlatformGemini, geminicli.AIStudioBaseURL, "gemini-flash"
	second := q
	second.Channel = "Other"
	rev := submitCatalog(t, s, 0, q, second)
	_, err := s.StartSupplyProject(ctx, 12, "unknown", "project-a", true)
	require.ErrorIs(t, err, ErrSupplyQuoteUnavailable)
	start, err := s.StartSupplyProject(ctx, 12, q.Channel, "project-a", true)
	require.NoError(t, err)
	grant, err := s.CompleteSupplyOAuth(ctx, 12, start.State, "provider-code")
	require.NoError(t, err)
	input := SupplierAccountInput{OAuthGrantID: grant.GrantID, Name: "Project", Platform: q.Platform, Type: AccountTypeOAuth,
		ConnectionKind: "oauth", Authorized: true, SupportedModels: []string{q.Model}, SupplyChannel: second.Channel, SupplyMode: q.Mode, CatalogRevision: rev}
	require.ErrorIs(t, s.prepareSupplyInput(ctx, 12, &input), errSupplyOAuthExpired)
	input.SupplyChannel = q.Channel
	require.Error(t, s.prepareSupplyInput(ctx, 13, &input))
	input.TestToken = fixtureSupplyPreflight(t, s, input)
	a, err := s.CreateSupplierAccount(ctx, 12, input)
	require.NoError(t, err)
	require.True(t, a.IsSupplyProject())
	require.True(t, canRenewSupplyAPI(a, input))
	wrong := input
	wrong.SupplyChannel = second.Channel
	require.False(t, canRenewSupplyAPI(a, wrong))
	wrong = input
	wrong.Type = AccountTypeAPIKey
	require.False(t, canRenewSupplyAPI(a, wrong))
	require.NoError(t, s.checkSupplyDispatch(ctx, a))
	require.NotNil(t, a.openSupplyOAuth())
	a.Extra["supply_channel"] = second.Channel
	require.Nil(t, a.openSupplyOAuth())
}

func quotedAccount(q SupplyQuote) *Account {
	return &Account{ID: 23, OwnerType: AccountOwnerTypeSupplier, SupplierID: i64p(27), Type: AccountTypeAPIKey,
		SupportedModels: []string{q.Model}, Platform: q.Platform, Credentials: map[string]any{"base_url": q.BaseURL},
		Extra: map[string]any{"supply_mode": q.Mode, "supply_channel": q.Channel}, RateMultiplier: floatPtr(9)}
}

func TestSupplyCatalogPinsBeforeForwardingAndIgnoresMultipliers(t *testing.T) {
	ctx := t.Context()
	s, _ := sampleCatalog()
	q := sampleQuote()
	second := q
	second.Channel, second.Discount = "Other", floatPtr(0.19)
	rev := submitCatalog(t, s, 0, q, second)
	a := quotedAccount(q)
	discontinued := quotedAccount(q)
	discontinued.ID = 12
	discontinued.Extra["supply_channel"] = "Old"
	excluded := map[int64]struct{}{90: {}}
	releases := 0
	pick := func(skip map[int64]struct{}) (*AccountSelectionResult, error) {
		if _, ok := skip[12]; !ok {
			return &AccountSelectionResult{Account: discontinued, ReleaseFunc: func() { releases++ }}, nil
		}
		if _, ok := skip[23]; ok {
			return nil, ErrNoAvailableAccounts
		}
		return &AccountSelectionResult{Account: a}, nil
	}
	selection, err := selectWithSupplyPrices(ctx, s.settingService, q.Model, excluded, pick)
	require.NoError(t, err)
	require.Equal(t, 1, releases)
	require.Len(t, excluded, 1)
	require.Nil(t, a.supplyOffer)
	require.Equal(t, 9.0, a.BillingRateMultiplier())
	require.Equal(t, 1.0, selection.Account.BillingRateMultiplier())

	q.Discount = floatPtr(0.6)
	submitCatalog(t, s, rev, q)
	repo := &openAIRecordUsageLogRepoStub{inserted: true}
	user := &openAIRecordUsageUserRepoStub{}
	gateway := newOpenAIRecordUsageServiceForTest(repo, user, &openAIRecordUsageSubRepoStub{}, nil)
	err = gateway.RecordUsage(ctx, &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{RequestID: "stream", Model: q.Model, Usage: OpenAIUsage{InputTokens: 1_500_000, CacheReadInputTokens: 500_000, OutputTokens: 1_000_000}},
		APIKey: &APIKey{ID: 12, GroupID: i64p(55), Group: &Group{ID: 55, RateMultiplier: 5}},
		User:   &User{ID: 7}, Account: selection.Account,
	})
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls)
	log := repo.lastLog
	require.InDelta(t, 9.5, log.TotalCost, 1e-9)
	require.InDelta(t, 2.85, log.ActualCost, 1e-9)
	require.InDelta(t, 2.85, user.lastAmount, 1e-9)
	require.Equal(t, log.ActualCost, *log.AccountStatsCost)
	require.Equal(t, 1.0, *log.AccountRateMultiplier)
	require.Equal(t, 0.3, log.RateMultiplier)
	require.Equal(t, rev, log.SupplierPricing.Revision)
	require.Equal(t, q.Channel, log.SupplierPricing.Channel)
	next, err := selectWithSupplyPrices(ctx, s.settingService, q.Model, nil, pick)
	require.NoError(t, err)
	require.Equal(t, 0.6, *next.Account.supplyOffer.quote.Discount)
	submitCatalog(t, s, rev+2, second)
	_, err = selectWithSupplyPrices(ctx, s.settingService, q.Model, nil, pick)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
}

func TestSupplyCatalogCacheBreakdownAndPending(t *testing.T) {
	ctx := t.Context()
	s, repo := sampleCatalog()
	q := sampleQuote()
	q.Platform, q.BaseURL = PlatformAnthropic, "https://api.anthropic.com"
	rev := submitCatalog(t, s, 0, q)
	released := 0
	pick := func(map[int64]struct{}) (*AccountSelectionResult, error) {
		return &AccountSelectionResult{Account: quotedAccount(q), ReleaseFunc: func() { released++ }}, nil
	}
	selection, err := selectWithSupplyPrices(ctx, s.settingService, q.Model, nil, pick)
	require.NoError(t, err)
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	user := &openAIRecordUsageUserRepoStub{}
	gateway := newGatewayRecordUsageServiceForTest(logs, user, &openAIRecordUsageSubRepoStub{})
	err = gateway.RecordUsage(ctx, &RecordUsageInput{
		Result: &ForwardResult{RequestID: "cached", Model: q.Model, Usage: ClaudeUsage{InputTokens: 1_000_000, CacheCreationInputTokens: 2_000_000, CacheCreation5mTokens: 1_000_000, CacheCreation1hTokens: 1_000_000}},
		APIKey: &APIKey{ID: 3}, User: &User{ID: 7}, Account: selection.Account, ForceCacheBilling: true,
	})
	require.NoError(t, err)
	require.InDelta(t, 12.0, logs.lastLog.TotalCost, 1e-9)
	require.InDelta(t, 3.6, *logs.lastLog.AccountStatsCost, 1e-9)
	require.InDelta(t, 3.6, user.lastAmount, 1e-9)
	require.Equal(t, 1_000_000, logs.lastLog.InputTokens)
	_, price := catalogUsage(selection.Account, nil, q.Model, UsageTokens{}, 0, "")
	require.Equal(t, "pending", price.Source)
	row := &UsageLog{SupplierPricing: price}
	idx, err := s.settingService.supplyPrices(ctx)
	require.NoError(t, err)
	require.ErrorIs(t, s.reviewPendingQuote(idx, row, UsageTokens{}, 42), ErrSupplierPricingPending)
	require.NoError(t, s.reviewPendingQuote(idx, row, UsageTokens{OutputTokens: 1000}, 42))
	require.Equal(t, rev, row.SupplierPricing.Revision)
	require.Equal(t, int64(42), row.SupplierPricing.ReviewedBy)
	_, price = catalogUsage(selection.Account, nil, "unquoted", UsageTokens{InputTokens: 100}, 0, "")
	require.Equal(t, "pending", price.Source)
	row.SupplierPricing = price
	require.ErrorIs(t, s.reviewPendingQuote(idx, row, UsageTokens{InputTokens: 100}, 42), ErrSupplierPricingPending)
	repo.broken = true
	_, err = selectWithSupplyPrices(ctx, s.settingService, q.Model, nil, pick)
	require.Error(t, err)
	require.Equal(t, 1, released)
}

func TestSupplyCatalogImageAndRequestCounts(t *testing.T) {
	q := sampleQuote()
	q.Base = &SupplyBasePrice{PerImage: 1.25}
	selected := &selectedSupplyPrice{&q, 2}
	require.Nil(t, selected.cost(nil, UsageTokens{}, 0, ""))
	require.InDelta(t, 1.5, selected.cost(nil, UsageTokens{}, 4, "").ActualCost, 1e-9)
	q.Base = &SupplyBasePrice{PerRequest: 1.25}
	require.InDelta(t, 0.375, selected.cost(nil, UsageTokens{}, 4, "").ActualCost, 1e-9)
}

func TestSupplyProbeReachingItsOwnOutputCap(t *testing.T) {
	for _, item := range []struct {
		event  string
		capped bool
		ok     bool
	}{
		{`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"},"usage":{"output_tokens":32}}}`, true, true},
		{`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"},"usage":{"output_tokens":32}}}`, false, false},
		{`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}`, true, false},
		{`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"content_filter"},"usage":{"output_tokens":8}}}`, true, false},
		{`{"type":"response.output_text.delta","delta":"partial"}`, true, false},
		{`{"type":"response.completed"}`, true, true},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/", nil)
		err := (&AccountTestService{}).processOpenAIStream(c, strings.NewReader("data: "+item.event+"\n\n"), item.capped)
		require.Equal(t, item.ok, err == nil, item.event)
	}
}

func TestSupplyCatalogBillingOwnsOneUsageRow(t *testing.T) {
	q := sampleQuote()
	q.Base = q.Manual
	a := quotedAccount(q)
	a.supplyOffer = &selectedSupplyPrice{quote: &q, revision: 2}
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	billing := &openAIRecordUsageBillingRepoStub{}
	gateway := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	call := &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{RequestID: "single", Model: q.Model, Usage: OpenAIUsage{InputTokens: 1000}},
		APIKey: &APIKey{ID: 12}, User: &User{ID: 5}, Account: a,
	}
	for _, applied := range []bool{true, false} {
		billing.result = &UsageBillingApplyResult{Applied: applied}
		require.NoError(t, gateway.RecordUsage(t.Context(), call))
		cmd := billing.lastCmd
		require.NotNil(t, cmd.SupplierUsage)
		require.Equal(t, cmd.RequestID, cmd.SupplierUsage.RequestID)
		require.InDelta(t, 0.0006, cmd.BalanceCost, 1e-10)
		require.Equal(t, cmd.BalanceCost, *cmd.SupplierUsage.AccountStatsCost)
		require.Zero(t, logs.calls, "do not write a second copy outside the transaction")
	}
	billing.err = errors.New("transaction rolled back")
	require.ErrorIs(t, gateway.RecordUsage(t.Context(), call), billing.err)
	require.Zero(t, logs.calls)
}

type payoutStoreStub struct {
	supplierProfileRepoStub
	supplierID int64
	ciphertext string
}

func (r *payoutStoreStub) RequestSupplierPayout(_ context.Context, _, supplierID int64, sealed string) error {
	r.supplierID = supplierID
	r.ciphertext = sealed
	return nil
}
func (r *payoutStoreStub) GetSupplierPayout(_ context.Context, _ int64) (int64, string, error) {
	return r.supplierID, r.ciphertext, nil
}

func TestSupplierPayoutBoundToStatementAndOwner(t *testing.T) {
	ctx := t.Context()
	repo := &payoutStoreStub{}
	repo.existing = &SupplierProfile{ID: 21, UserID: 3}
	s := &SupplierService{supplierRepo: repo, vault: &SupplyVault{Encryptor: testGrantCodec{}}}
	valid := SupplierPayout{Method: "wise", Recipient: "Sample", Email: "user@example.test"}
	require.Error(t, s.RequestPayout(ctx, 4, 8, valid))
	for _, bad := range []SupplierPayout{
		{Method: "bank", Recipient: "Demo", Email: valid.Email},
		{Method: "wise", Recipient: "Demo", Email: "name <user@example.test>"},
		{Method: "paypal", Recipient: "one\ntwo", Email: valid.Email},
		{Method: "contact", Recipient: "", Email: valid.Email},
	} {
		require.Error(t, s.RequestPayout(ctx, 3, 8, bad))
	}
	require.Empty(t, repo.ciphertext)
	require.NoError(t, s.RequestPayout(ctx, 3, 8, valid))
	require.NotContains(t, repo.ciphertext, valid.Email)
	details, err := s.GetPayout(ctx, 8)
	require.NoError(t, err)
	require.Equal(t, valid, *details)
	_, err = s.GetPayout(ctx, 9)
	require.ErrorIs(t, err, errPayoutUnavailable)
	repo.supplierID++
	_, err = s.GetPayout(ctx, 8)
	require.ErrorIs(t, err, errPayoutUnavailable)
	s.vault = nil
	require.ErrorIs(t, s.RequestPayout(ctx, 3, 8, valid), errPayoutUnavailable)
}
