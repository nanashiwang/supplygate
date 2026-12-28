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

func TestSupplyOperationsAttribution(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	repo := &supplierRepository{sql: tx}
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	admin := workspaceUser(t, tx, "operator")
	key := workspaceInsertID(t, tx, `INSERT INTO api_keys(user_id,key,name) VALUES ($1,$2,'key')`, admin, fmt.Sprintf("report-%d", admin))
	tag := fmt.Sprintf("OPS_%d%%", admin)
	provider := func(n string) (int64, int64) {
		uid := workspaceUser(t, tx, n)
		return uid, workspaceInsertID(t, tx, `INSERT INTO supplier_profiles(user_id,company_name,status) VALUES ($1,$2,'approved')`, uid, tag+n)
	}
	user, a := provider("alice")
	_, b := provider("bob")
	_, empty := provider("new")
	account := func(s int64, n, status string) int64 {
		return workspaceInsertID(t, tx, `INSERT INTO accounts(supplier_id,owner_type,platform,type,name,approval_status,status,schedulable)
            VALUES ($1,'supplier','openai','apikey',$2,$3,'active',true)`, s, n, status)
	}
	a1, a2, b1 := account(a, "one", "approved"), account(a, "two", "approved"), account(b, "third", "approved")
	account(a, "four", "pending")
	account(empty, "new", "returned")
	exec("UPDATE accounts SET deleted_at=NOW() WHERE id=$1", a2)
	exec("UPDATE accounts SET supplier_edit_request_status='pending' WHERE id=$1", b1)
	exec("INSERT INTO supplier_account_pricing_revisions(account_id,supplier_id) VALUES ($1,$2),($3,$4)", a1, a, b1, b)
	zone, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	start := time.Date(2025, 12, 1, 0, 0, 0, 0, zone)
	end := start.AddDate(0, 0, 1)
	logCall := func(s, acct int64, at time.Time, price, mult any, model string) {
		exec(`INSERT INTO usage_logs(user_id,api_key_id,account_id,supplier_id,model,created_at,input_tokens,output_tokens,cache_creation_tokens,cache_read_tokens,
     total_cost,actual_cost,account_stats_cost,account_rate_multiplier,account_owner_type)
     VALUES($1,$2,$3,$4,$5,$6,10,20,30,40,5,4,$7,$8,'supplier')`, admin, key, acct, s, model, at, price, mult)
	}
	logCall(a, a1, start, 2, 0.5, "model1")
	logCall(a, a2, end.Add(-time.Second), nil, nil, "model2")
	logCall(b, b1, start.Add(time.Hour), 1, 1.5, "model1")
	logCall(b, b1, start.Add(-time.Second), 99, nil, "model2")
	logCall(b, b1, end, 100, nil, "model2")
	stmt, err := repo.UpsertDraftSettlementStatement(ctx, &service.SupplierSettlementStatement{SupplierID: a, PeriodStart: start, PeriodEnd: start.AddDate(0, 1, 0), CreatedBy: admin})
	require.NoError(t, err)
	exec("UPDATE supplier_settlement_statements SET status='paid',payable_amount=7,adjustment_amount=1 WHERE id=$1", stmt.ID)
	exec("INSERT INTO supplier_settlement_payments(statement_id,supplier_id,paid_amount,paid_at,created_by) VALUES($1,$2,7,NOW(),$3)", stmt.ID, a, admin)
	exec(`INSERT INTO supplier_settlement_statements(supplier_id,period_start,period_end,status,payable_amount,created_by)
 VALUES($1,$2,$3,'confirmed',30,$4),($1,$2,$3,'voided',99,$4)`, b, start, start.AddDate(0, 1, 0), admin)
	f := service.SupplyReportFilter{Start: start, End: end, Month: start, Search: tag, Page: 1, PageSize: 1}
	r, err := repo.SupplyReport(ctx, f)
	require.NoError(t, err)
	require.Equal(t, service.SupplySummary{
		SupplyAmounts: service.SupplyAmounts{Requests: 3, Tokens: 300, Standard: 15, Official: 15, Charged: 12, Supply: 7.5},
		Providers:     3, Active: 2, Accounts: 4, Available: 2, Pending: 3, Confirmed: 1, Outstanding: 30, Paid: 7,
	}, r.Summary)
	require.Len(t, r.Items, 1)
	require.Equal(t, user, r.Items[0].UserID)
	require.Equal(t, a, r.Items[0].SupplierID)
	require.Equal(t, stmt.UsageAmount, r.Items[0].Supply)
	require.Equal(t, "paid", r.Items[0].StatementStatus)
	require.Len(t, r.Trend, 24)
	require.Equal(t, 1.0, r.Trend[0].Supply)
	require.Equal(t, 1.5, r.Trend[1].Supply)
	require.Equal(t, 5.0, r.Trend[23].Supply)
	d, err := repo.SupplyDetail(ctx, a, f)
	require.NoError(t, err)
	require.Equal(t, int64(2), d.Total)
	require.Len(t, d.Calls, 1)
	require.Equal(t, a2, d.Calls[0].AccountID)
	require.Equal(t, key, d.Calls[0].KeyID)
	require.Len(t, d.Accounts, 3)
	require.Zero(t, d.Accounts[2].Requests)
	require.True(t, d.Accounts[0].Withdrawn)
	require.Equal(t, "model2", d.Models[0].Name)
	f.Page = 2
	d, err = repo.SupplyDetail(ctx, a, f)
	require.NoError(t, err)
	require.Equal(t, a1, d.Calls[0].AccountID)
	r, err = repo.SupplyReport(ctx, f)
	require.NoError(t, err)
	require.Equal(t, b, r.Items[0].SupplierID)
	f.UserID = user
	f.Page = 1
	f.End = end.AddDate(0, 0, 1)
	r, err = repo.SupplyReport(ctx, f)
	require.NoError(t, err)
	require.Equal(t, int64(1), r.Summary.Providers)
	require.Len(t, r.Trend, 2)
	require.Equal(t, "2025-12-01", r.Trend[0].Bucket)
	require.Zero(t, r.Trend[1].Requests)
	f.UserID = admin
	r, err = repo.SupplyReport(ctx, f)
	require.NoError(t, err)
	require.Empty(t, r.Items)
	require.Zero(t, r.Summary)
	_, err = repo.SupplyDetail(ctx, -1, f)
	require.ErrorIs(t, err, service.ErrSupplierProfileNotFound)
}

// The repository must still reject stale status transitions if two operators
// had the same page open when the first update was accepted.
func TestSupplySettlementStateTransitions(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	repo := &supplierRepository{sql: tx}
	uid := workspaceUser(t, tx, "actions")
	sid := workspaceInsertID(t, tx, "INSERT INTO supplier_profiles(user_id,company_name,status) VALUES ($1,'actions','approved')", uid)
	month := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	fresh := func() *service.SupplierSettlementStatement {
		t.Helper()
		bill, err := repo.UpsertDraftSettlementStatement(ctx, &service.SupplierSettlementStatement{SupplierID: sid, PeriodStart: month, PeriodEnd: month.AddDate(0, 1, 0), CreatedBy: uid})
		require.NoError(t, err)
		require.Equal(t, uid, bill.Supplier.UserID)
		return bill
	}
	payment := service.SupplierSettlementPaymentInput{PaidAmount: 5, PaymentReference: "offline-test"}
	first := fresh()
	_, err := repo.MarkSettlementStatementPaid(ctx, first.ID, uid, payment)
	require.ErrorIs(t, err, service.ErrSupplierSettlementLocked)
	_, err = repo.VoidSettlementStatement(ctx, first.ID, uid)
	require.NoError(t, err)
	_, err = repo.VoidSettlementStatement(ctx, first.ID, uid)
	require.ErrorIs(t, err, service.ErrSupplierSettlementLocked)
	_, err = repo.ConfirmSettlementStatement(ctx, first.ID, uid, 5, "test")
	require.ErrorIs(t, err, service.ErrSupplierSettlementLocked)
	second := fresh()
	require.NotEqual(t, first.ID, second.ID)
	confirmed, err := repo.ConfirmSettlementStatement(ctx, second.ID, uid, 5, "test")
	require.NoError(t, err)
	require.Equal(t, 5.0, confirmed.PayableAmount)
	_, err = repo.ConfirmSettlementStatement(ctx, second.ID, uid, 6, "late")
	require.ErrorIs(t, err, service.ErrSupplierSettlementLocked)
	paid, err := repo.MarkSettlementStatementPaid(ctx, second.ID, uid, payment)
	require.NoError(t, err)
	require.Equal(t, service.SupplierSettlementStatusPaid, paid.Status)
	require.Equal(t, 5.0, paid.Payment.PaidAmount)
	_, err = repo.MarkSettlementStatementPaid(ctx, second.ID, uid, payment)
	require.ErrorIs(t, err, service.ErrSupplierSettlementLocked)
	_, err = repo.VoidSettlementStatement(ctx, second.ID, uid)
	require.ErrorIs(t, err, service.ErrSupplierSettlementLocked)
	var count int
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM supplier_settlement_payments WHERE supplier_id=$1", sid).Scan(&count))
	require.Equal(t, 1, count)
}

func TestSupplyUsageDashboard(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	repo := &supplierRepository{sql: tx}
	owner := workspaceUser(t, tx, "dashboard")
	operator := workspaceUser(t, tx, "caller")
	key := workspaceInsertID(t, tx, "INSERT INTO api_keys(user_id,key,name) VALUES($1,$2,'key')", operator, fmt.Sprintf("caller-%d", operator))
	sid := workspaceInsertID(t, tx, "INSERT INTO supplier_profiles(user_id,company_name) VALUES($1,'provider')", owner)
	other := workspaceInsertID(t, tx, "INSERT INTO supplier_profiles(user_id,company_name) VALUES($1,'other')", operator)
	account := func(supplier int64, name string) int64 {
		return workspaceInsertID(t, tx, `INSERT INTO accounts(supplier_id,owner_type,platform,type,name)
			VALUES ($1,'supplier','openai','oauth',$2)`, supplier, name)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f := service.SupplyReportFilter{Start: start, End: start.AddDate(0, 0, 1), Month: start, Page: 1, PageSize: 2}
	call := func(id int64, model string, pricing any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,supplier_id,model,requested_model,created_at,
			total_cost,actual_cost,account_stats_cost,account_rate_multiplier,supplier_pricing,account_owner_type,input_tokens)
			VALUES ($1,$2,$3,$4,'routed',$5,$6,2,1,0.5,1,$7,'supplier',11)`, operator, key, id, sid, model, start, pricing)
		require.NoError(t, err)
	}
	for i := 0; i < 11; i++ {
		call(account(sid, "same name"), fmt.Sprintf("model-%02d", i), nil)
	}
	id := account(sid, "target")
	call(id, "alias", `{"source":"catalog","platform":"gemini","supply_mode":"api","model":"quoted","official_usd":20,"reviewed_by":1}`)
	call(id, "second", nil)
	call(account(other, "private name"), "second", `{"source":"pending"}`)
	d, err := repo.SupplyDetail(ctx, sid, f)
	require.NoError(t, err)
	require.Len(t, d.Accounts, 13)
	require.Len(t, d.Models, 13)
	require.Len(t, d.Pools, 3)
	require.Len(t, d.Calls, 2)
	require.Equal(t, service.SupplyAmounts{Requests: 14, Tokens: 154, Standard: 28, Official: 46, Charged: 14, Supply: 7, PendingRequests: 1}, d.Summary)
	require.Equal(t, id, d.Accounts[0].AccountID)
	require.Equal(t, 22.0, d.Accounts[0].Official)
	require.Empty(t, d.Accounts[0].Pool, "do not assign a mixed account to one pool")
	require.Equal(t, "openai:subscription", d.Pools[0].Name)
	require.Equal(t, int64(12), d.Pools[0].Requests)
	require.Equal(t, "unknown", d.Pools[2].Name)
	require.Empty(t, d.Calls[0].AccountName)
	require.True(t, d.Calls[0].Pending)
	require.Equal(t, "quoted", d.Models[0].Name)
	for _, rows := range [][]service.SupplyBreakdown{d.Pools, d.Accounts, d.Models} {
		var sum float64
		for _, row := range rows {
			require.NotEqual(t, "private name", row.Name)
			sum += row.Official
		}
		require.Equal(t, d.Summary.Official, sum)
	}
	reportFilter := f
	reportFilter.UserID = owner
	r, err := repo.SupplyReport(ctx, reportFilter)
	require.NoError(t, err)
	require.Equal(t, d.Summary, r.Summary.SupplyAmounts)
	require.Equal(t, d.Summary, r.Items[0].SupplyAmounts)
	require.Equal(t, d.Summary, r.Trend[0].SupplyAmounts)

	f.SupplyDrilldown = service.SupplyDrilldown{AccountID: id, Pool: "gemini:api", Model: "quoted"}
	d, err = repo.SupplyDetail(ctx, sid, f)
	require.NoError(t, err)
	require.Len(t, d.Calls, 1)
	require.Equal(t, 20.0, d.Calls[0].Official)
	require.Equal(t, "gemini:api", d.Calls[0].Pool)
	require.Equal(t, "quoted", d.Calls[0].Model)
	require.Equal(t, d.Summary, d.Accounts[0].SupplyAmounts)
	f.Model = "second"
	d, err = repo.SupplyDetail(ctx, sid, f)
	require.NoError(t, err)
	require.Zero(t, d.Total)
	require.Empty(t, d.Accounts)
	require.Empty(t, d.Calls)
}
