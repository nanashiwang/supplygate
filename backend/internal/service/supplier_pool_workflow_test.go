//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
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
		Type:           AccountTypeOAuth,
		OwnerType:      AccountOwnerTypeSupplier,
		SupplierID:     &supplierID,
		Status:         StatusActive,
		ApprovalStatus: AccountApprovalStatusApproved,
		Schedulable:    false, // 候选池
		Credentials:    map[string]any{"access_token": "old-tok"},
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

func TestSupplierReauthorizePreservesPoolStateAndClearsError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	supplierID := int64(99)
	account := &Account{
		ID:             33,
		Name:           "user-claude-1",
		Platform:       PlatformAnthropic,
		Type:           AccountTypeOAuth,
		OwnerType:      AccountOwnerTypeSupplier,
		SupplierID:     &supplierID,
		Status:         StatusError,
		ErrorMessage:   "token expired",
		ApprovalStatus: AccountApprovalStatusApproved,
		Schedulable:    true,
		GroupIDs:       []int64{3},
		Credentials:    map[string]any{"access_token": "stale"},
	}
	accountRepo := &supplierApprovalAccountRepo{account: account}
	supplierRepo := &supplierApprovalSupplierRepo{
		profile: &SupplierProfile{ID: supplierID, UserID: 7, CompanyName: "Bob", Status: SupplierStatusApproved},
	}
	// GetProfileByUserID stub via wrapper
	svc := NewSupplierService(&supplierProfileByUserRepo{supplierApprovalSupplierRepo: supplierRepo}, accountRepo, &supplierApprovalGroupRepo{}, nil, nil, nil)

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/supplier/accounts/33/reauthorize", nil)
	updated, err := svc.ReauthorizeSupplierAccount(c, 7, 33, SupplierReauthorizeInput{
		Credentials: map[string]any{"access_token": "fresh-tok", "refresh_token": "fresh-ref"},
		Extra:       map[string]any{"email_address": "bob@example.com"},
	})
	require.NoError(t, err)
	require.Equal(t, StatusActive, updated.Status)
	require.Empty(t, updated.ErrorMessage)
	require.True(t, updated.Schedulable, "reauthorize must preserve dispatch pool state")
	require.Equal(t, []int64{3}, updated.GroupIDs)
	require.Equal(t, "fresh-tok", updated.Credentials["access_token"])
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
	applyAccountStatsCost(ctx, usageLog, nil, nil, nil, settingSvc, account, 10, 0, "gpt-5.4", "gpt-5.4",
		UsageTokens{InputTokens: 500_000, OutputTokens: 250_000}, 10.0)
	require.NotNil(t, usageLog.AccountStatsCost)
	require.InDelta(t, 3.0, *usageLog.AccountStatsCost, 1e-9)
}
