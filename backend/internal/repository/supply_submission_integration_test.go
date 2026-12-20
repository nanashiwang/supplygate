//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSupplySubmissionAndReviewAreAtomic(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	accounts := newAccountRepositoryWithSQL(client, integrationDB, nil)
	suppliers := NewSupplierRepository(client, integrationDB)
	owner := mustCreateUser(t, client, &service.User{})
	operator := mustCreateUser(t, client, &service.User{Role: service.RoleAdmin})
	require.NoError(t, suppliers.CreateWorkspaceIfMissing(ctx, owner.ID))
	require.NoError(t, suppliers.CreateWorkspaceIfMissing(ctx, owner.ID))
	profile, err := suppliers.GetProfileByUserID(ctx, owner.ID)
	require.NoError(t, err)
	require.Equal(t, service.SupplierStatusApproved, profile.Status)
	user, err := client.User.Get(ctx, owner.ID)
	require.NoError(t, err)
	require.Equal(t, service.RoleUser, user.Role)
	group, err := client.Group.Create().SetName(fmt.Sprintf("supply-%d", profile.ID)).
		SetSupplierProfileID(profile.ID).SetPlatform(service.PlatformOpenAI).
		SetStatus(service.StatusActive).SetSubscriptionType(service.SubscriptionTypeSubscription).Save(ctx)
	require.NoError(t, err)

	grant := &service.Account{
		Name: "submission", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		OwnerType: service.AccountOwnerTypeSupplier, SupplierID: &profile.ID, Status: service.StatusActive,
		ApprovalStatus: service.AccountApprovalStatusPending, Concurrency: 1, Priority: 50,
		Credentials: map[string]any{"test": true}, SupportedModels: []string{"test-model"},
	}
	pricing := &service.SupplierAccountPricingRevision{
		SupplierID: profile.ID, RevisionKind: service.SupplierPricingRevisionKindInitial,
		Status: service.SupplierPricingRevisionStatusPending, Pricing: []service.ChannelModelPricing{},
	}
	require.NoError(t, accounts.SubmitSupply(ctx, grant, pricing))
	require.Equal(t, grant.ID, pricing.AccountID)
	require.Positive(t, pricing.ID)
	reviewQueue, err := suppliers.AdminPoolPricing(ctx, []int64{grant.ID})
	require.NoError(t, err)
	require.Len(t, reviewQueue[grant.ID], 1)
	require.Equal(t, pricing.ID, reviewQueue[grant.ID][0].ID)
	otherOwner, err := suppliers.PoolPricing(ctx, profile.ID+1, []int64{grant.ID})
	require.NoError(t, err)
	require.Empty(t, otherOwner)

	original, err := accounts.GetByID(ctx, grant.ID)
	require.NoError(t, err)
	stale := *original
	now := time.Now()
	original.ApprovalStatus = service.AccountApprovalStatusApproved
	original.ApprovedBy, original.ApprovedAt = &operator.ID, &now
	original.Schedulable = true
	original.GroupIDs = []int64{group.ID}
	// Failure after the account and mapping writes must leave both untouched.
	broken := *original
	require.Error(t, accounts.ReviewSupply(ctx, &broken, pricing.ID+1000000000))
	after, err := accounts.GetByID(ctx, grant.ID)
	require.NoError(t, err)
	require.False(t, after.Schedulable)
	require.Empty(t, after.GroupIDs)
	require.Equal(t, service.AccountApprovalStatusPending, after.ApprovalStatus)
	require.NoError(t, accounts.ReviewSupply(ctx, original, pricing.ID))
	approved, err := accounts.GetByID(ctx, grant.ID)
	require.NoError(t, err)
	require.True(t, approved.Schedulable)
	require.Equal(t, []int64{group.ID}, approved.GroupIDs)
	revision, err := suppliers.GetPricingRevisionByID(ctx, pricing.ID)
	require.NoError(t, err)
	require.Equal(t, service.SupplierPricingRevisionStatusApproved, revision.Status)
	require.NotNil(t, revision.EffectiveAt)
	stale.ApprovalStatus = service.AccountApprovalStatusRejected
	stale.ApprovedBy, stale.ApprovedAt = &operator.ID, &now
	require.ErrorIs(t, accounts.ReviewSupply(ctx, &stale, pricing.ID), service.ErrSupplyReviewChanged)
	require.ErrorIs(t, accounts.WithdrawSupply(ctx, grant.ID, profile.ID+1), service.ErrSupplierAccountDenied)
	require.NoError(t, accounts.WithdrawSupply(ctx, grant.ID, profile.ID))
	var wiped bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT deleted_at IS NOT NULL AND NOT schedulable
		AND credentials = '{}'::jsonb AND NOT EXISTS (SELECT 1 FROM account_groups WHERE account_id=$1)
		FROM accounts WHERE id=$1`, grant.ID).Scan(&wiped))
	require.True(t, wiped)
}

func TestSupplierOAuthRenewalMustNotRestoreWithdrawnGrant(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	accounts := newAccountRepositoryWithSQL(client, integrationDB, nil)
	owners := NewSupplierRepository(client, integrationDB)
	owner := mustCreateUser(t, client, &service.User{})
	require.NoError(t, owners.CreateWorkspaceIfMissing(ctx, owner.ID))
	profile, err := owners.GetProfileByUserID(ctx, owner.ID)
	require.NoError(t, err)
	credentials := func(blob string) map[string]any {
		return map[string]any{
			"base_url": "https://generativelanguage.googleapis.com", "supply_quota_project": "test-project",
			"oauth_type": "ai_studio", "supply_authorization_v1": blob,
		}
	}
	grant := &service.Account{
		Name: "Gemini project", Platform: service.PlatformGemini, Type: service.AccountTypeOAuth,
		OwnerType: service.AccountOwnerTypeSupplier, SupplierID: &profile.ID, Status: service.StatusActive,
		ApprovalStatus: service.AccountApprovalStatusApproved, Concurrency: 1, Priority: 50, Schedulable: true,
		Credentials: credentials("before"), SupportedModels: []string{"gemini-test"},
		Extra: map[string]any{"supply_kind": "oauth"},
	}
	require.NoError(t, accounts.Create(ctx, grant))
	active, err := accounts.LoadSupplyOAuth(ctx, grant.ID)
	require.NoError(t, err)
	require.Equal(t, grant.SupportedModels, active.SupportedModels)
	require.Equal(t, "test-project", buildSchedulerMetadataAccount(*active).Credentials["supply_quota_project"])
	require.ErrorIs(t, accounts.RenewSupplyOAuth(ctx, grant.ID, profile.ID+1, "before", credentials("foreign")), service.ErrSupplyReviewChanged)
	require.NoError(t, accounts.RenewSupplyOAuth(ctx, grant.ID, profile.ID, "before", credentials("after")))
	require.ErrorIs(t, accounts.RenewSupplyOAuth(ctx, grant.ID, profile.ID, "before", credentials("stale")), service.ErrSupplyReviewChanged)
	active, err = accounts.LoadSupplyOAuth(ctx, grant.ID)
	require.NoError(t, err)
	require.Equal(t, "after", active.Credentials["supply_authorization_v1"])
	require.NoError(t, accounts.WithdrawSupply(ctx, grant.ID, profile.ID))
	require.ErrorIs(t, accounts.RenewSupplyOAuth(ctx, grant.ID, profile.ID, "after", credentials("withdrawn")), service.ErrSupplyReviewChanged)
	_, err = accounts.LoadSupplyOAuth(ctx, grant.ID)
	require.ErrorIs(t, err, service.ErrAccountNotFound)
	var wiped bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT credentials = '{}'::jsonb AND deleted_at IS NOT NULL FROM accounts WHERE id=$1", grant.ID).Scan(&wiped))
	require.True(t, wiped)
}
