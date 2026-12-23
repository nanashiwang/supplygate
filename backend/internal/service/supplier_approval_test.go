//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type supplierApprovalAccountRepo struct {
	SupplierAccountRepository
	account        *Account
	updated        *Account
	boundAccountID int64
	boundGroupIDs  []int64
	bindCalls      int
}

func (r *supplierApprovalAccountRepo) GetByID(ctx context.Context, id int64) (*Account, error) {
	if r.account == nil || r.account.ID != id {
		return nil, ErrAccountNotFound
	}
	cp := *r.account
	cp.GroupIDs = append([]int64(nil), r.account.GroupIDs...)
	return &cp, nil
}

func (r *supplierApprovalAccountRepo) Update(ctx context.Context, account *Account) error {
	cp := *account
	cp.GroupIDs = append([]int64(nil), account.GroupIDs...)
	r.updated = &cp
	return nil
}

func (r *supplierApprovalAccountRepo) BindGroups(ctx context.Context, accountID int64, groupIDs []int64) error {
	r.bindCalls++
	r.boundAccountID = accountID
	r.boundGroupIDs = append([]int64(nil), groupIDs...)
	return nil
}

type supplierApprovalSupplierRepo struct {
	SupplierRepository
	pending *SupplierAccountPricingRevision
	profile *SupplierProfile
}

func (r *supplierApprovalSupplierRepo) UpdateProfileStatus(ctx context.Context, id int64, status string, reviewerID int64, reviewNote string) (*SupplierProfile, error) {
	if r.profile == nil || r.profile.ID != id {
		return nil, ErrSupplierProfileNotFound
	}
	cp := *r.profile
	cp.Status = status
	cp.ReviewedBy = &reviewerID
	cp.ReviewNote = reviewNote
	now := time.Now()
	cp.ReviewedAt = &now
	return &cp, nil
}

func (r *supplierApprovalSupplierRepo) GetProfileByID(ctx context.Context, id int64) (*SupplierProfile, error) {
	if r.profile == nil || r.profile.ID != id {
		return nil, ErrSupplierProfileNotFound
	}
	cp := *r.profile
	return &cp, nil
}

func (r *supplierApprovalSupplierRepo) GetPendingPricingRevision(ctx context.Context, accountID int64) (*SupplierAccountPricingRevision, error) {
	if r.pending == nil || r.pending.AccountID != accountID {
		return nil, ErrSupplierPricingNotFound
	}
	cp := *r.pending
	return &cp, nil
}

type supplierApprovalGroupRepo struct {
	GroupRepository
	byID              map[int64]*Group
	byPlatform        map[string][]Group
	active            []Group
	created           []Group
	getByIDCalls      []int64
	listPlatformCalls []string
}

func (r *supplierApprovalGroupRepo) GetByID(ctx context.Context, id int64) (*Group, error) {
	r.getByIDCalls = append(r.getByIDCalls, id)
	group, ok := r.byID[id]
	if !ok {
		return nil, ErrGroupNotFound
	}
	cp := *group
	return &cp, nil
}

func (r *supplierApprovalGroupRepo) ListActiveByPlatform(ctx context.Context, platform string) ([]Group, error) {
	r.listPlatformCalls = append(r.listPlatformCalls, platform)
	return append([]Group(nil), r.byPlatform[platform]...), nil
}

func newSupplierApprovalService(accountRepo *supplierApprovalAccountRepo, supplierRepo *supplierApprovalSupplierRepo, groupRepo *supplierApprovalGroupRepo) *SupplierService {
	return NewSupplierService(supplierRepo, accountRepo, groupRepo, nil, nil, nil)
}

func supplierApprovalAccount(platform string) *Account {
	supplierID := int64(99)
	return &Account{
		ID:             7,
		Name:           "supplier account",
		Platform:       platform,
		Type:           AccountTypeAPIKey,
		OwnerType:      AccountOwnerTypeSupplier,
		SupplierID:     &supplierID,
		Status:         StatusActive,
		ApprovalStatus: AccountApprovalStatusPending,
	}
}

func TestReviewProfile_ApprovedEnsuresMarketplaceGroups(t *testing.T) {
	supplierID := int64(99)
	reviewerID := int64(501)
	supplierRepo := &supplierApprovalSupplierRepo{
		profile: &SupplierProfile{
			ID:          supplierID,
			CompanyName: "Acme",
			Notes:       "Public intro",
			Status:      SupplierStatusPending,
		},
	}
	groupRepo := &supplierApprovalGroupRepo{
		active: []Group{
			{
				ID:                8,
				Name:              "Acme OpenAI",
				Platform:          PlatformOpenAI,
				Status:            StatusActive,
				SubscriptionType:  SubscriptionTypeSubscription,
				IsExclusive:       true,
				SupplierProfileID: &supplierID,
				RateMultiplier:    1,
			},
		},
	}

	profile, err := newSupplierApprovalService(&supplierApprovalAccountRepo{}, supplierRepo, groupRepo).
		ReviewProfile(context.Background(), supplierID, reviewerID, SupplierStatusApproved, "ok")

	require.NoError(t, err)
	require.Equal(t, SupplierStatusApproved, profile.Status)
	require.Len(t, groupRepo.created, 2)

	createdByPlatform := make(map[string]Group, len(groupRepo.created))
	for _, group := range groupRepo.created {
		createdByPlatform[group.Platform] = group
		require.Equal(t, supplierID, *group.SupplierProfileID)
		require.Equal(t, StatusActive, group.Status)
		require.Equal(t, SubscriptionTypeSubscription, group.SubscriptionType)
		require.True(t, group.IsExclusive)
		require.Equal(t, 1.0, group.RateMultiplier)
		require.Equal(t, "Public intro", group.Description)
	}
	require.Equal(t, "Acme Anthropic", createdByPlatform[PlatformAnthropic].Name)
	require.Equal(t, "Acme Gemini", createdByPlatform[PlatformGemini].Name)
	require.NotContains(t, createdByPlatform, PlatformAntigravity)
	require.NotContains(t, createdByPlatform, PlatformOpenAI)
}

func TestSupplierPlatformChoices(t *testing.T) {
	s := &SupplierService{}
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI, PlatformGemini} {
		models, err := s.ListDefaultModels(platform, AccountTypeAPIKey)
		require.NoError(t, err)
		require.NotEmpty(t, models)
	}
	_, err := s.ListDefaultModels(PlatformAntigravity, AccountTypeOAuth)
	require.ErrorIs(t, err, ErrSupplierAccountInvalid)
	_, err = requiredCredentialKeys(PlatformAntigravity, AccountTypeOAuth, nil)
	require.ErrorIs(t, err, ErrSupplierAccountInvalid)
}

var _ SupplierAccountRepository = (*supplierApprovalAccountRepo)(nil)
var _ SupplierRepository = (*supplierApprovalSupplierRepo)(nil)
var _ GroupRepository = (*supplierApprovalGroupRepo)(nil)

func (r *supplierApprovalGroupRepo) Create(ctx context.Context, group *Group) error {
	cp := *group
	r.created = append(r.created, cp)
	return nil
}
func (r *supplierApprovalGroupRepo) GetByIDLite(context.Context, int64) (*Group, error) {
	return nil, nil
}
func (r *supplierApprovalGroupRepo) Update(context.Context, *Group) error { return nil }
func (r *supplierApprovalGroupRepo) Delete(context.Context, int64) error  { return nil }
func (r *supplierApprovalGroupRepo) DeleteCascade(context.Context, int64) ([]int64, error) {
	return nil, nil
}
func (r *supplierApprovalGroupRepo) List(context.Context, pagination.PaginationParams) ([]Group, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *supplierApprovalGroupRepo) ListWithFilters(context.Context, pagination.PaginationParams, string, string, string, *bool) ([]Group, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *supplierApprovalGroupRepo) ListActive(context.Context) ([]Group, error) {
	return append([]Group(nil), r.active...), nil
}
func (r *supplierApprovalGroupRepo) ExistsByName(context.Context, string) (bool, error) {
	return false, nil
}
func (r *supplierApprovalGroupRepo) GetAccountCount(context.Context, int64) (int64, int64, error) {
	return 0, 0, nil
}
func (r *supplierApprovalGroupRepo) DeleteAccountGroupsByGroupID(context.Context, int64) (int64, error) {
	return 0, nil
}
func (r *supplierApprovalGroupRepo) GetAccountIDsByGroupIDs(context.Context, []int64) ([]int64, error) {
	return nil, nil
}
func (r *supplierApprovalGroupRepo) BindAccountsToGroup(context.Context, int64, []int64) error {
	return nil
}
func (r *supplierApprovalGroupRepo) UpdateSortOrders(context.Context, []GroupSortOrderUpdate) error {
	return nil
}
