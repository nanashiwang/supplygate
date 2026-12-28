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

func TestSupplySubmissionAndWithdrawalAreAtomic(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	accounts := newAccountRepositoryWithSQL(client, integrationDB, nil)
	suppliers := NewSupplierRepository(client, integrationDB)
	owner := mustCreateUser(t, client, &service.User{})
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
		ApprovalStatus: service.AccountApprovalStatusApproved, Schedulable: true, GroupIDs: []int64{group.ID},
		Concurrency: 1, Priority: 50,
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

	approved, err := accounts.GetByID(ctx, grant.ID)
	require.NoError(t, err)
	require.True(t, approved.Schedulable)
	require.Equal(t, []int64{group.ID}, approved.GroupIDs)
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

func TestSupplyBatchRollbackAndRenewalIsolation(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	store := newAccountRepositoryWithSQL(client, integrationDB, nil)
	suppliers := NewSupplierRepository(client, integrationDB)
	owner := mustCreateUser(t, client, &service.User{})
	require.NoError(t, suppliers.CreateWorkspaceIfMissing(ctx, owner.ID))
	profile, err := suppliers.GetProfileByUserID(ctx, owner.ID)
	require.NoError(t, err)
	group, err := client.Group.Create().SetName(fmt.Sprintf("batch-%d", profile.ID)).
		SetPlatform(service.PlatformOpenAI).SetStatus(service.StatusActive).SetSubscriptionType(service.SubscriptionTypeStandard).Save(ctx)
	require.NoError(t, err)
	load := func(id int64) *service.Account {
		a, e := store.GetByID(ctx, id)
		require.NoError(t, e)
		return a
	}
	create := func(name string) *service.Account {
		a := &service.Account{Name: name, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
			OwnerType: service.AccountOwnerTypeSupplier, SupplierID: &profile.ID, Status: service.StatusActive,
			ApprovalStatus: service.AccountApprovalStatusApproved, Concurrency: 1, Priority: 50,
			Credentials: map[string]any{"test": true}, SupportedModels: []string{"test-model"}}
		require.NoError(t, store.SubmitSupply(ctx, a, nil))
		return load(a.ID)
	}
	first, second := create("a"), create("b")
	first.GroupIDs = []int64{group.ID}
	first.Schedulable = true
	second.Schedulable = true
	second.GroupIDs = []int64{-1}
	require.ErrorIs(t, store.ChangeSupplyPool(ctx, []*service.Account{first, second}), service.ErrSupplierDefaultGroupMissing)
	unchanged := load(first.ID)
	require.False(t, unchanged.Schedulable)
	require.Empty(t, unchanged.GroupIDs)
	second.GroupIDs = first.GroupIDs
	require.NoError(t, store.ChangeSupplyPool(ctx, []*service.Account{first, second}))
	active := load(first.ID)
	require.True(t, active.Schedulable)
	require.Equal(t, first.GroupIDs, active.GroupIDs)
	stale := *active
	active.Schedulable = false
	require.NoError(t, store.ChangeSupplyPool(ctx, []*service.Account{active}))
	now := time.Now()
	stale.SupplierTestedAt = &now
	require.ErrorIs(t, store.RenewSupplyAPI(ctx, &stale), service.ErrSupplyReviewChanged)
	renew := load(first.ID)
	until := now.Add(time.Hour).Truncate(time.Second)
	renew.SupplierTestedAt = &now
	renew.SupplierTestedModels = []string{"test-model"}
	renew.ExpiresAt = &until
	renew.Extra = map[string]any{"supply_authorized_at": now.Format(time.RFC3339)}
	renew.Schedulable = true
	renew.Priority = 666
	require.NoError(t, store.RenewSupplyAPI(ctx, renew))
	final := load(first.ID)
	require.False(t, final.Schedulable)
	require.Equal(t, 50, final.Priority)
	require.Equal(t, []int64{group.ID}, final.GroupIDs)
	require.Equal(t, until.Unix(), final.ExpiresAt.Unix())
}

func TestSupplyPriceSnapshotAndPendingDraft(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	owner := mustCreateUser(t, client, &service.User{})
	admin := mustCreateUser(t, client, &service.User{Role: service.RoleAdmin})
	suppliers := NewSupplierRepository(client, integrationDB)
	require.NoError(t, suppliers.CreateWorkspaceIfMissing(ctx, owner.ID))
	profile, err := suppliers.GetProfileByUserID(ctx, owner.ID)
	require.NoError(t, err)
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: admin.ID, Key: fmt.Sprintf("usage-test-%d", admin.ID), Name: "price test"})
	account := mustCreateAccount(t, client, &service.Account{Name: fmt.Sprintf("price-test-%d", admin.ID)})
	usage := newUsageLogRepositoryWithSQL(client, integrationDB)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	draft := &service.SupplierSettlementStatement{SupplierID: profile.ID, PeriodStart: start, PeriodEnd: start.AddDate(0, 1, 0), CreatedBy: admin.ID}
	// The draft commits outside a test transaction. Its created_by foreign key
	// would prevent subsequent suites from resetting their user fixtures.
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DELETE FROM supplier_settlement_statements WHERE supplier_id = $1", profile.ID)
		require.NoError(t, err)
	})
	record := func(source string) int64 {
		zero := 0.0
		u := &service.UsageLog{UserID: admin.ID, APIKeyID: key.ID, AccountID: account.ID, SupplierID: &profile.ID,
			AccountOwnerType: service.AccountOwnerTypeSupplier, RequestID: fmt.Sprintf("snapshot-%s-%d", source, key.ID), Model: "test",
			InputTokens: 1_000_000, TotalCost: 99, AccountStatsCost: &zero, CreatedAt: start.Add(time.Hour),
			SupplierPricing: &service.SupplierPriceSnapshot{Source: source, Model: "test", Platform: "openai", Input: &zero}}
		ok, err := usage.Create(ctx, u)
		require.NoError(t, err)
		require.True(t, ok)
		got, err := usage.GetByID(ctx, u.ID)
		require.NoError(t, err)
		require.Equal(t, source, got.SupplierPricing.Source)
		require.Zero(t, *got.AccountStatsCost)
		return u.ID
	}
	record("unified")
	first, err := suppliers.UpsertDraftSettlementStatement(ctx, draft)
	require.NoError(t, err)
	require.Zero(t, first.UsageAmount)
	id := record("pending")
	_, err = suppliers.UpsertDraftSettlementStatement(ctx, draft)
	require.ErrorIs(t, err, service.ErrSupplierPricingPending)
	_, err = suppliers.ConfirmSettlementStatement(ctx, first.ID, admin.ID, 0, "")
	require.Error(t, err)
	repriced, err := suppliers.RepricePendingAndDraft(ctx, draft, func(log *service.UsageLog) error {
		require.Equal(t, id, log.ID)
		cost := 4.0
		log.SupplierPricing.Source = "unified"
		log.SupplierPricing.ReviewedBy = admin.ID
		log.AccountStatsCost = &cost
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 4.0, repriced.UsageAmount)
	got, err := usage.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, admin.ID, got.SupplierPricing.ReviewedBy)
	_, err = suppliers.ConfirmSettlementStatement(ctx, repriced.ID, admin.ID, 0, "")
	require.NoError(t, err)
}

func TestAntigravitySupplyLastProxySlot(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	accounts := newAccountRepositoryWithSQL(client, integrationDB, nil)
	owners := NewSupplierRepository(client, integrationDB)
	owner := mustCreateUser(t, client, &service.User{})
	require.NoError(t, owners.CreateWorkspaceIfMissing(ctx, owner.ID))
	profile, err := owners.GetProfileByUserID(ctx, owner.ID)
	require.NoError(t, err)
	p := mustCreateProxy(t, client, &service.Proxy{Name: "ag-system", Host: "192.0.2.40"})
	require.NoError(t, client.Proxy.UpdateOneID(p.ID).SetUsedAccountCount(service.MaxSystemProxyLifetimeUses-1).Exec(ctx))
	type result struct {
		a   *service.Account
		err error
	}
	done := make(chan result, 2)
	start := make(chan struct{})
	for i := range 2 {
		go func() {
			a := &service.Account{
				Name: fmt.Sprintf("Antigravity-%d", i), Platform: service.PlatformAntigravity, Type: service.AccountTypeOAuth,
				OwnerType: service.AccountOwnerTypeSupplier, SupplierID: &profile.ID, Status: service.StatusActive,
				ApprovalStatus: service.AccountApprovalStatusApproved, Concurrency: 1, Priority: 50, ProxyID: &p.ID, Proxy: p,
				Credentials:     map[string]any{"base_url": "https://cloudcode-pa.googleapis.com", "supply_authorization_v1": "sealed"},
				SupportedModels: []string{"gemini-4-argon"}, Extra: map[string]any{"supply_mode": "subscription", "supply_channel": "Antigravity", "supply_proxy_mode": "system"},
			}
			<-start
			done <- result{a, accounts.SubmitSupply(ctx, a, nil)}
		}()
	}
	close(start)
	first, second := <-done, <-done
	if first.err != nil {
		first, second = second, first
	}
	require.NoError(t, first.err)
	require.ErrorIs(t, second.err, service.ErrSupplySystemProxyFull)
	saved, err := accounts.LoadSupplyOAuth(ctx, first.a.ID)
	require.NoError(t, err)
	require.NotNil(t, saved.Proxy)
	require.Equal(t, p.URL(), saved.Proxy.URL())
	require.Equal(t, service.MaxSystemProxyLifetimeUses, saved.Proxy.UsedAccountCount)
	now := time.Now()
	saved.SupplierTestedAt = &now
	require.NoError(t, accounts.RenewSupplyAPI(ctx, saved))
}
