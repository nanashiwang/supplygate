//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func workspaceInsertID(t *testing.T, tx *sql.Tx, insert string, args ...any) int64 {
	t.Helper()
	var id int64
	require.NoError(t, tx.QueryRowContext(context.Background(), insert+" RETURNING id", args...).Scan(&id))
	return id
}

func workspaceUser(t *testing.T, tx *sql.Tx, name string) int64 {
	t.Helper()
	return workspaceInsertID(t, tx, `INSERT INTO users(email,password_hash,role) VALUES($1,'test','user')`,
		fmt.Sprintf("%s-%d@example.test", name, time.Now().UnixNano()))
}

func TestTicketThreadAccessAndPagination(t *testing.T) {
	tx := testTx(t)
	ctx := context.Background()
	repo := &ticketRepository{db: tx}
	user := service.TicketActor{UserID: workspaceUser(t, tx, "author")}
	other := service.TicketActor{UserID: workspaceUser(t, tx, "other")}
	admin := service.TicketActor{UserID: workspaceUser(t, tx, "admin"), Admin: true}
	id, err := repo.Create(ctx, user.UserID, "Subject", "Initial message")
	require.NoError(t, err)
	page := pagination.PaginationParams{Page: 1, PageSize: 10}
	found, total, err := repo.List(ctx, other, "", page)
	require.NoError(t, err)
	require.Empty(t, found)
	require.Zero(t, total)
	_, err = repo.Messages(ctx, other, id, 0)
	require.ErrorIs(t, err, service.ErrTicketNotFound)
	require.ErrorIs(t, repo.Reply(ctx, other, id, "private"), service.ErrTicketNotFound)
	require.NoError(t, repo.Reply(ctx, admin, id, "Response"))
	require.NoError(t, repo.SetStatus(ctx, id, "accepted"))
	found, total, err = repo.List(ctx, user, "accepted", page)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, found, 1)
	require.Empty(t, found[0].Email)
	found, _, err = repo.List(ctx, admin, "accepted", page)
	require.NoError(t, err)
	require.NotEmpty(t, found)
	require.Contains(t, found[0].Email, "@example.test")
	for n := 0; n < 49; n++ {
		require.NoError(t, repo.Reply(ctx, user, id, fmt.Sprint(n)))
	}
	messages, err := repo.Messages(ctx, user, id, 0)
	require.NoError(t, err)
	require.Len(t, messages, 50)
	require.True(t, messages[49].FromAdmin)
	require.Equal(t, "Response", messages[49].Body)
	previous, err := repo.Messages(ctx, admin, id, messages[49].ID)
	require.NoError(t, err)
	require.Len(t, previous, 1)
	require.Equal(t, "Initial message", previous[0].Body)
	require.False(t, previous[0].FromAdmin)
}

func TestSupplierWorkspaceOwnPoolLoadAndSettlement(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	repo := &supplierRepository{sql: tx}
	userID := workspaceUser(t, tx, "reports")
	supplierID := workspaceInsertID(t, tx, `INSERT INTO supplier_profiles(user_id,company_name,status) VALUES ($1,'A','approved')`, userID)
	keyID := workspaceInsertID(t, tx, `INSERT INTO api_keys(user_id,key,name) VALUES ($1,$2,'fixture')`, userID, fmt.Sprintf("workspace-%d", userID))
	addAccount := func(name, platform, approval string) int64 {
		return workspaceInsertID(t, tx, `INSERT INTO accounts(supplier_id,owner_type,platform,type,name,approval_status,status,schedulable)
            VALUES ($1,'supplier',$2,'apikey',$3,$4,'active',true)`, supplierID, platform, name, approval)
	}
	openai := addAccount("Primary", "openai", "approved")
	anthropic := addAccount("Secondary", "anthropic", "approved")
	addAccount("New", "openai", "pending")
	addAccount("Revise", "gemini", "returned")
	_, err := tx.ExecContext(ctx, `UPDATE accounts SET rate_limit_reset_at=NOW()+INTERVAL '1 hour' WHERE id=$1`, anthropic)
	require.NoError(t, err)
	snapshot, err := repo.Workload(ctx, supplierID)
	require.NoError(t, err)
	var platforms []string
	for _, row := range snapshot.Platforms {
		platforms = append(platforms, row.Platform)
	}
	require.Equal(t, []string{"anthropic", "openai", "gemini"}, platforms)
	require.Equal(t, int64(2), snapshot.Total.Accounts)
	require.Equal(t, int64(1), snapshot.Total.Available)
	require.Equal(t, int64(1), snapshot.Total.Limited)
	require.Equal(t, int64(1), snapshot.Total.Pending)
	require.Equal(t, int64(1), snapshot.Total.Returned)

	now := time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)
	addUsage := func(account int64, at time.Time, cost any) {
		_, err := tx.ExecContext(ctx, `INSERT INTO usage_logs
            (user_id,api_key_id,account_id,supplier_id,model,created_at,input_tokens,output_tokens,cache_creation_tokens,cache_read_tokens,total_cost,account_stats_cost,account_rate_multiplier,duration_ms,account_owner_type)
            VALUES ($1,$2,$3,$4,'fixture',$5,10,20,30,40,5,$6,0.5,120,'supplier')`, userID, keyID, account, supplierID, at, cost)
		require.NoError(t, err)
	}
	addUsage(openai, now.Add(-30*time.Second), 2)
	addUsage(anthropic, now.Add(-2*time.Minute), nil)
	addUsage(openai, now.Add(-61*time.Minute), 4)
	addUsage(openai, now.AddDate(0, 0, -1), 10)
	total := service.SupplierPlatformLoad{}
	loads := map[string]*service.SupplierPlatformLoad{"openai": {}, "anthropic": {}}
	require.NoError(t, repo.readLoadWindows(ctx, supplierID, now, loads, &total))
	require.Equal(t, int64(3), total.TodayRequests)
	require.Equal(t, int64(300), total.TodayTokens)
	require.InDelta(t, 5.5, total.TodayAmount, 1e-8)
	require.InDelta(t, 5, total.YesterdayAmount, 1e-8)
	require.Equal(t, int64(1), total.Requests[59])
	require.Equal(t, int64(1), total.Requests[58])
	require.InDelta(t, 0.4, total.RPM, 1e-8)
	require.InDelta(t, 40, total.TPM, 1e-8)
	require.InDelta(t, 120, total.AverageMS, 1e-8)
	require.Equal(t, int64(2), loads["openai"].TodayRequests)
	filter := service.SupplierReportFilter{Start: now.Add(-12 * time.Hour), End: now.Add(12 * time.Hour)}
	points, err := repo.UsageReport(ctx, supplierID, filter)
	require.NoError(t, err)
	require.Len(t, points, 1)
	require.Equal(t, total.TodayRequests, points[0].Requests)
	require.Equal(t, total.TodayTokens, points[0].TotalTokens)
	require.Equal(t, int64(2), points[0].ActiveAccounts)
	require.InDelta(t, total.TodayAmount, points[0].Settlement, 1e-8)
	filter.Granularity = "hour"
	filter.Platform = "openai"
	filter.Search = fmt.Sprintf("#%d", openai)
	points, err = repo.UsageReport(ctx, supplierID, filter)
	require.NoError(t, err)
	require.Len(t, points, 2)
	require.Equal(t, "2026-01-03 11:00", points[1].Date)
	points, err = repo.UsageReport(ctx, supplierID+1, filter)
	require.NoError(t, err)
	require.Empty(t, points)

	_, err = tx.ExecContext(ctx, `INSERT INTO supplier_account_pricing_revisions(account_id,supplier_id,status,effective_at,submit_note)
        VALUES ($1,$2,'approved',NOW()-INTERVAL '1 day','current'),($1,$2,'approved',NOW()-INTERVAL '2 days','old'),
               ($1,$2,'approved',NOW()+INTERVAL '1 day','next'),($1,$2,'approved',NOW()+INTERVAL '2 days','later'),
               ($1,$2,'pending',NULL,''),($3,$2,'pending',NULL,'')`, openai, supplierID, anthropic)
	require.NoError(t, err)
	pricing, err := repo.PoolPricing(ctx, supplierID, []int64{openai})
	require.NoError(t, err)
	require.Len(t, pricing, 1)
	require.Len(t, pricing[openai], 3)
	require.Equal(t, "pending", pricing[openai][0].Status)
	require.Equal(t, "next", pricing[openai][1].SubmitNote)
	require.Equal(t, "current", pricing[openai][2].SubmitNote)
	pricing, err = repo.PoolPricing(ctx, supplierID+1, []int64{openai})
	require.NoError(t, err)
	require.Empty(t, pricing)
}
