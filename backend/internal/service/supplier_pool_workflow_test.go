//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type memorySettingRepo struct {
	SettingRepository
	values map[string]string
}

func (r *memorySettingRepo) GetValue(_ context.Context, key string) (string, error) {
	v, ok := r.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func (r *memorySettingRepo) Set(_ context.Context, key, value string) error {
	if r.values == nil {
		r.values = map[string]string{}
	}
	r.values[key] = value
	return nil
}

func TestSupplierCandidateAndDispatchPoolWorkflow(t *testing.T) {
	ctx := context.Background()
	supplierID := int64(99)
	account := &Account{
		ID:             21,
		Name:           "user-openai-1",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		OwnerType:      AccountOwnerTypeSupplier,
		SupplierID:     &supplierID,
		Status:         StatusActive,
		ApprovalStatus: AccountApprovalStatusApproved,
		Schedulable:    false, // 候选池
	}
	accountRepo := &supplierApprovalAccountRepo{account: account}
	supplierRepo := &supplierApprovalSupplierRepo{
		profile: &SupplierProfile{ID: supplierID, CompanyName: "Alice", Status: SupplierStatusApproved},
	}
	groupRepo := &supplierApprovalGroupRepo{
		byPlatform: map[string][]Group{
			PlatformOpenAI: {
				{ID: 2, Name: "GPT 系列-余额", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard, SortOrder: 0},
			},
		},
	}

	svc := newSupplierApprovalService(accountRepo, supplierRepo, groupRepo)

	// 1. 管理员从候选池拿号进调度池（自动归入 GPT 统一调度池）
	dispatched, err := svc.DispatchAccounts(ctx, 1, SupplierPoolDispatchInput{AccountIDs: []int64{account.ID}})
	require.NoError(t, err)
	require.Equal(t, 1, dispatched)
	require.NotNil(t, accountRepo.updated)
	require.True(t, accountRepo.updated.Schedulable)
	require.Equal(t, []int64{2}, accountRepo.boundGroupIDs)

	// 2. 管理员将账号移回候选池（暂停对外调度）
	account.Schedulable = true
	parked, err := svc.ParkAccounts(ctx, SupplierPoolParkInput{AccountIDs: []int64{account.ID}})
	require.NoError(t, err)
	require.Equal(t, 1, parked)
	require.False(t, accountRepo.updated.Schedulable)
}

func (r *supplierApprovalAccountRepo) ChangeSupplyPool(ctx context.Context, changes []*Account) error {
	for _, a := range changes {
		if err := r.Update(ctx, a); err != nil {
			return err
		}
		if a.Schedulable {
			if err := r.BindGroups(ctx, a.ID, a.GroupIDs); err != nil {
				return err
			}
		}
	}
	return nil
}
func TestBatchDispatchRejectsExpiredBeforeWriting(t *testing.T) {
	sid := int64(1)
	past := time.Now().Add(-time.Hour)
	store := &supplierApprovalAccountRepo{account: &Account{ID: 1, OwnerType: AccountOwnerTypeSupplier, SupplierID: &sid, Type: AccountTypeAPIKey, ApprovalStatus: AccountApprovalStatusApproved, ExpiresAt: &past}}
	s := newSupplierApprovalService(store, &supplierApprovalSupplierRepo{}, &supplierApprovalGroupRepo{})
	n, err := s.DispatchAccounts(t.Context(), 1, SupplierPoolDispatchInput{AccountIDs: []int64{1}})
	require.Error(t, err)
	require.Zero(t, n)
	require.Nil(t, store.updated)
}

type supplierProfileByUserRepo struct {
	*supplierApprovalSupplierRepo
}

func (r *supplierProfileByUserRepo) GetProfileByUserID(_ context.Context, userID int64) (*SupplierProfile, error) {
	if r.profile == nil || r.profile.UserID != userID {
		return nil, ErrSupplierProfileNotFound
	}
	cp := *r.profile
	return &cp, nil
}

func TestResolveSupplierSettlementCost_UsesAdminUnifiedPricing(t *testing.T) {
	ctx := context.Background()
	settingRepo := &memorySettingRepo{values: map[string]string{}}
	settingSvc := NewSettingService(settingRepo, nil)
	svc := NewSupplierService(nil, nil, nil, nil, nil, nil)
	svc.SetSettingService(settingSvc)

	inPrice := 0.000002  // $2 / 1M
	outPrice := 0.000008 // $8 / 1M
	saved, err := svc.SetDefaultPricing(ctx, []ChannelModelPricing{
		{
			Platform:    PlatformOpenAI,
			Models:      []string{"gpt-5.4"},
			BillingMode: BillingModeToken,
			InputPrice:  &inPrice,
			OutputPrice: &outPrice,
		},
	})
	require.NoError(t, err)
	require.Len(t, saved, 1)

	usageLog := &UsageLog{}
	account := &Account{ID: 10, Platform: PlatformOpenAI, OwnerType: AccountOwnerTypeSupplier}
	applyAccountStatsCost(ctx, usageLog, nil, nil, settingSvc, account, 10, 0, "gpt-5.4", "gpt-5.4",
		UsageTokens{InputTokens: 500_000, OutputTokens: 250_000}, 10.0)
	require.NotNil(t, usageLog.AccountStatsCost)
	require.InDelta(t, 3.0, *usageLog.AccountStatsCost, 1e-9)
}

func TestSupplyModelSelectionLimits(t *testing.T) {
	for _, n := range []int{0, 1, 10, 11, 50, 51} {
		input := grantForTest()
		input.SupportedModels = nil
		for i := range n {
			input.SupportedModels = append(input.SupportedModels, fmt.Sprintf("model-%d", i))
		}
		err := prepareSupplyConnection(&input)
		if n < 1 || n > 50 {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Len(t, input.SupportedModels, n)
	}
}

type unavailablePrices struct{ SettingRepository }

func (unavailablePrices) GetValue(context.Context, string) (string, error) {
	return "", errors.New("store unavailable")
}

func TestSupplierDefaultPriceFailuresAndZero(t *testing.T) {
	in, out := 0.0, 0.000005
	ctx := t.Context()
	store := &memorySettingRepo{}
	svc := new(SupplierService)
	svc.SetSettingService(NewSettingService(store, nil))
	_, err := svc.SetDefaultPricing(ctx, []ChannelModelPricing{{Models: []string{"*"}, InputPrice: &in, OutputPrice: &out}})
	require.NoError(t, err)
	ref := newTestBillingServiceWithPrices(map[string]*ModelPricing{"claude-sonnet-4": {InputPricePerToken: 0.000002}})
	price := func(setting *SettingService, outputs int) *UsageLog {
		u := &UsageLog{}
		applyAccountStatsCost(ctx, u, nil, ref, setting, &Account{OwnerType: AccountOwnerTypeSupplier, Platform: PlatformAnthropic}, 3, 5, "claude-sonnet-4", "", UsageTokens{InputTokens: 1_000_000, OutputTokens: outputs}, 25)
		return u
	}
	zero := price(svc.settingService, 0)
	require.Zero(t, *zero.AccountStatsCost)
	require.Equal(t, "unified", zero.SupplierPricing.Source)
	require.Zero(t, *zero.SupplierPricing.Input)
	require.Equal(t, out, *price(svc.settingService, 1).AccountStatsCost)
	for _, broken := range []string{"", "not-json", "null", "[{}]"} {
		store.values[SettingKeySupplierDefaultPricing] = broken
		result := price(svc.settingService, 0)
		require.Equal(t, "pending", result.SupplierPricing.Source)
		require.Zero(t, *result.AccountStatsCost)
	}
	result := price(NewSettingService(unavailablePrices{}, nil), 0)
	require.Equal(t, "pending", result.SupplierPricing.Source)
	require.Zero(t, *result.AccountStatsCost)
	delete(store.values, SettingKeySupplierDefaultPricing)
	result = price(svc.settingService, 0)
	require.Equal(t, "standard", result.SupplierPricing.Source)
	require.Equal(t, 2.0, *result.AccountStatsCost)
}

func TestSupplierPricePrecedence(t *testing.T) {
	rules := []ChannelModelPricing{
		{Models: []string{"*"}},
		{Platform: PlatformOpenAI, Models: []string{"gpt-*"}},
		{Models: []string{"gpt-5*"}},
		{Models: []string{"gpt-5"}},
		{Platform: PlatformOpenAI, Models: []string{"gpt-5"}},
	}
	require.Same(t, &rules[4], supplierPriceForModel(rules, PlatformOpenAI, "GPT-5"))
	require.Same(t, &rules[2], supplierPriceForModel(rules, PlatformOpenAI, "gpt-5-mini"))
	require.Same(t, &rules[0], supplierPriceForModel(rules, PlatformAnthropic, "claude"))
}
