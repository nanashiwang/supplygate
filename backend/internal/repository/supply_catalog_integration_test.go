//go:build integration

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSupplyCatalogAtomicRevision(t *testing.T) {
	ctx := t.Context()
	client := testEntTx(t).Client()
	repo := &settingRepository{client: client}
	_, _, err := repo.ReadSupplyCatalog(ctx, time.Time{})
	require.ErrorIs(t, err, service.ErrSettingNotFound)
	saved, err := repo.StoreSupplyCatalog(ctx, "", "first")
	require.NoError(t, err)
	require.True(t, saved)
	raw, version, err := repo.ReadSupplyCatalog(ctx, time.Time{})
	require.NoError(t, err)
	require.Equal(t, "first", raw)
	require.False(t, version.IsZero())
	cached, current, err := repo.ReadSupplyCatalog(ctx, version)
	require.NoError(t, err)
	require.Empty(t, cached)
	require.True(t, current.Equal(version))
	for _, stale := range []string{"", "other"} {
		saved, err = repo.StoreSupplyCatalog(ctx, stale, "stale")
		require.NoError(t, err)
		require.False(t, saved)
	}
	saved, err = repo.StoreSupplyCatalog(ctx, "first", "second")
	require.NoError(t, err)
	require.True(t, saved)
	raw, current, err = repo.ReadSupplyCatalog(ctx, version)
	require.NoError(t, err)
	require.Equal(t, "second", raw)
	require.True(t, current.After(version))
}

func TestSupplierRequestAndAcknowledgeOfflinePayout(t *testing.T) {
	ctx := t.Context()
	tx := testTx(t)
	repo := &supplierRepository{sql: tx}
	operator := workspaceUser(t, tx, "operator")
	owner := workspaceUser(t, tx, "owner")
	supplier := workspaceInsertID(t, tx, `INSERT INTO supplier_profiles(user_id,company_name,status) VALUES ($1,'A','approved')`, owner)
	id := workspaceInsertID(t, tx, `INSERT INTO supplier_settlement_statements(supplier_id,period_start,period_end,status,usage_amount,payable_amount,created_by)
		VALUES($1,now()-interval '1 month',now(),'confirmed',3.1415926535,3.1415926535,$2)`, supplier, operator)
	require.ErrorIs(t, repo.RequestSupplierPayout(ctx, id, supplier+1, "foreign"), service.ErrSupplierSettlementLocked)
	require.NoError(t, repo.RequestSupplierPayout(ctx, id, supplier, "sealed"))
	require.ErrorIs(t, repo.RequestSupplierPayout(ctx, id, supplier, "again"), service.ErrSupplierSettlementLocked)
	require.ErrorIs(t, repo.AcknowledgeSupplierPayout(ctx, id, supplier), service.ErrSupplierSettlementLocked)
	sid, details, err := repo.GetSupplierPayout(ctx, id)
	require.NoError(t, err)
	require.Equal(t, supplier, sid)
	require.Equal(t, "sealed", details)
	all, _, err := repo.ListSettlementStatements(ctx, pagination.PaginationParams{Page: 1, PageSize: 10}, service.SupplierSettlementListFilters{SupplierID: supplier, VisibleToSupplier: true})
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.NotNil(t, all[0].PayoutRequestedAt)
	require.Nil(t, all[0].ReceivedAt)
	_, err = repo.MarkSettlementStatementPaid(ctx, id, operator, service.SupplierSettlementPaymentInput{PaidAmount: 3})
	require.ErrorIs(t, err, service.ErrSupplierSettlementLocked)
	paid, err := repo.MarkSettlementStatementPaid(ctx, id, operator, service.SupplierSettlementPaymentInput{PaidAmount: all[0].PayableAmount, PaymentReference: "private-fixture"})
	require.NoError(t, err)
	require.Equal(t, service.SupplierSettlementStatusPaid, paid.Status)
	_, _, err = repo.GetSupplierPayout(ctx, id)
	require.ErrorIs(t, err, service.ErrSupplierSettlementNotFound)
	require.ErrorIs(t, repo.AcknowledgeSupplierPayout(ctx, id, supplier+1), service.ErrSupplierSettlementLocked)
	require.NoError(t, repo.AcknowledgeSupplierPayout(ctx, id, supplier))
	require.ErrorIs(t, repo.AcknowledgeSupplierPayout(ctx, id, supplier), service.ErrSupplierSettlementLocked)
	final, err := repo.GetSettlementStatementByID(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, final.ReceivedAt)
}

func TestSupplyCatalogUsageDetailsAreScoped(t *testing.T) {
	ctx := t.Context()
	tx := testTx(t)
	repo := &supplierRepository{sql: tx}
	owner := workspaceUser(t, tx, "usage")
	supplier := workspaceInsertID(t, tx, `INSERT INTO supplier_profiles(user_id,company_name,status) VALUES ($1,'A','approved')`, owner)
	key := workspaceInsertID(t, tx, `INSERT INTO api_keys(user_id,key,name) VALUES ($1,'supplier-catalog-key','caller')`, owner)
	account := workspaceInsertID(t, tx, `INSERT INTO accounts(supplier_id,owner_type,platform,type,name,approval_status,status,schedulable)
		VALUES ($1,'supplier','openai','apikey','Provider A','approved','active',true)`, supplier)
	_, err := tx.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,supplier_id,model,total_cost,actual_cost,account_stats_cost,account_rate_multiplier,supplier_pricing,account_owner_type)
		VALUES ($1,$2,$3,$4,'fictional',10,3,3,1,'{"source":"catalog","model":"fictional","supply_mode":"subscription","channel":"Archive","discount":0.3,"official_usd":10}','supplier')`, owner, key, account, supplier)
	require.NoError(t, err)
	p := pagination.PaginationParams{Page: 1, PageSize: 10}
	f := service.SupplierReportFilter{Start: time.Now().Add(-time.Hour), End: time.Now().Add(time.Hour), Search: "Provider", SupplyMode: "subscription"}
	logs, page, err := repo.ListRecentUsage(ctx, supplier, p, f)
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total)
	require.Len(t, logs, 1)
	require.Equal(t, 3.0, logs[0].ActualCost)
	require.Equal(t, "Archive", logs[0].SupplierPricing.Channel)
	for _, foreign := range []int64{supplier + 1, supplier} {
		if foreign == supplier {
			f.SupplyMode = "api"
		}
		rows, _, err := repo.ListRecentUsage(ctx, foreign, p, f)
		require.NoError(t, err)
		require.Empty(t, rows)
	}
}

func TestSupplyCatalogDebitsAndEarningsCommitTogether(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	billing := NewUsageBillingRepository(client, integrationDB)
	suppliers := NewSupplierRepository(client, integrationDB)
	owner := mustCreateUser(t, client, &service.User{})
	require.NoError(t, suppliers.CreateWorkspaceIfMissing(ctx, owner.ID))
	profile, err := suppliers.GetProfileByUserID(ctx, owner.ID)
	require.NoError(t, err)
	user := mustCreateUser(t, client, &service.User{Balance: 10})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Name: "billing", Key: "sample-" + uuid.NewString()})
	account := mustCreateAccount(t, client, &service.Account{
		Name: "supplier-" + uuid.NewString(), OwnerType: service.AccountOwnerTypeSupplier, SupplierID: &profile.ID,
		Type: service.AccountTypeAPIKey, ApprovalStatus: service.AccountApprovalStatusApproved,
	})
	id := uuid.NewString()
	// Billing creates its own transaction. Remove the committed test call so
	// the dashboard tests see exactly their own usage and active users.
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DELETE FROM usage_logs WHERE request_id=$1 AND api_key_id=$2", id, key.ID)
		require.NoError(t, err)
		_, err = integrationDB.Exec("DELETE FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2", id, key.ID)
		require.NoError(t, err)
	})
	amount, unit := 0.375, 1.0
	row := &service.UsageLog{
		RequestID: id, Model: "demo", UserID: user.ID, APIKeyID: key.ID, AccountID: account.ID, SupplierID: &profile.ID,
		AccountOwnerType: service.AccountOwnerTypeSupplier, AccountStatsCost: &amount, AccountRateMultiplier: &unit,
		ActualCost: amount, TotalCost: 1, RateMultiplier: amount, InputTokens: 10,
		SupplierPricing: &service.SupplierPriceSnapshot{Source: "catalog", SupplyMode: "api", Channel: "sample", Model: "demo", Discount: amount, OfficialUSD: 1, Revision: 2},
	}
	cmd := &service.UsageBillingCommand{
		RequestID: id, UserID: user.ID, APIKeyID: key.ID, AccountID: account.ID, AccountType: account.Type,
		Model: row.Model, InputTokens: row.InputTokens, BalanceCost: amount, SupplierUsage: row,
	}
	check := func(expected float64, count int) {
		t.Helper()
		var balance, credited float64
		var rows int
		require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", user.ID).Scan(&balance))
		require.Equal(t, expected, balance)
		require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(account_stats_cost),0)
			FROM usage_logs WHERE request_id=$1 AND supplier_id=$2 AND supplier_pricing->>'source'='catalog'`, id, profile.ID).Scan(&rows, &credited))
		require.Equal(t, count, rows)
		require.Equal(t, 10-expected, credited)
	}
	// Force the usage insert to fail after billing effects have run.
	row.InputCost = 1e12
	_, err = billing.Apply(ctx, cmd)
	require.Error(t, err)
	check(10, 0)
	row.InputCost = 1
	first, err := billing.Apply(ctx, cmd)
	require.NoError(t, err)
	require.True(t, first.Applied)
	check(9.625, 1)
	replay, err := billing.Apply(ctx, cmd)
	require.NoError(t, err)
	require.False(t, replay.Applied)
	check(9.625, 1)
}
