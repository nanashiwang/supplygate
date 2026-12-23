package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const supplierOfficialCostExpr = "CASE WHEN u.supplier_pricing->>'source'='catalog' AND u.supplier_pricing->>'official_usd' IS NOT NULL THEN COALESCE((u.supplier_pricing->>'official_usd')::numeric, u.total_cost) ELSE u.total_cost END"

func (r *supplierRepository) GetSupplierPayoutPasswordHash(ctx context.Context, supplierID int64) (string, error) {
	var hash string
	err := scanSingleRow(ctx, r.sql, `SELECT COALESCE(payout_password_hash, '') FROM supplier_profiles WHERE id = $1`, []any{supplierID}, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", service.ErrSupplierProfileNotFound
	}
	return hash, err
}

func (r *supplierRepository) SetSupplierPayoutPasswordHash(ctx context.Context, supplierID int64, hash string) error {
	res, err := r.sql.ExecContext(ctx, `UPDATE supplier_profiles SET payout_password_hash = $2, updated_at = NOW() WHERE id = $1`, supplierID, hash)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err == nil && affected == 0 {
		return service.ErrSupplierProfileNotFound
	}
	return err
}

func (r *supplierRepository) GetSupplierFinanceRawData(ctx context.Context, supplierID int64) (*service.SupplierFinanceRawData, error) {
	return getSupplierFinanceRawDataWith(ctx, r.sql, supplierID)
}

func getSupplierFinanceRawDataWith(ctx context.Context, q sqlExecutor, supplierID int64) (*service.SupplierFinanceRawData, error) {
	raw := &service.SupplierFinanceRawData{
		StatementCovered: make(map[int64]float64),
	}

	var hash string
	if err := scanSingleRow(ctx, q, `SELECT COALESCE(payout_password_hash, '') FROM supplier_profiles WHERE id = $1`, []any{supplierID}, &hash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrSupplierProfileNotFound
		}
		return nil, err
	}
	raw.HasPayoutPassword = hash != ""

	tz := timezone.Name()

	// 1. Load all non-voided settlement statements (including draft for realtime status tagging).
	stmtRows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM supplier_settlement_statements s
		JOIN supplier_profiles sp ON sp.id = s.supplier_id
		LEFT JOIN users u ON u.id = sp.user_id
		LEFT JOIN supplier_settlement_payments p ON p.statement_id = s.id
		WHERE s.supplier_id = $1 AND s.status <> $2
		ORDER BY s.period_start DESC, s.id DESC
	`, supplierSettlementStatementColumns), supplierID, service.SupplierSettlementStatusVoided)
	if err != nil {
		return nil, err
	}
	for stmtRows.Next() {
		item, err := scanSupplierSettlementStatement(stmtRows)
		if err != nil {
			_ = stmtRows.Close()
			return nil, err
		}
		raw.Statements = append(raw.Statements, *item)
	}
	if err := stmtRows.Close(); err != nil {
		return nil, err
	}
	if err := stmtRows.Err(); err != nil {
		return nil, err
	}

	// 2. Compute covered usage_logs sum for each confirmed/paid statement.
	coveredRows, err := q.QueryContext(ctx, `
		SELECT s.id, COALESCE(SUM(`+supplierSettlementCostExpr+`), 0)
		FROM supplier_settlement_statements s
		LEFT JOIN usage_logs u
		  ON u.supplier_id = s.supplier_id
		 AND u.created_at >= s.period_start
		 AND u.created_at < s.period_end
		 AND COALESCE(u.supplier_pricing->>'source', '') <> 'pending'
		WHERE s.supplier_id = $1 AND s.status IN ('confirmed', 'paid')
		GROUP BY s.id
	`, supplierID)
	if err != nil {
		return nil, err
	}
	for coveredRows.Next() {
		var stID int64
		var sum float64
		if err := coveredRows.Scan(&stID, &sum); err != nil {
			_ = coveredRows.Close()
			return nil, err
		}
		raw.StatementCovered[stID] = sum
	}
	if err := coveredRows.Close(); err != nil {
		return nil, err
	}
	if err := coveredRows.Err(); err != nil {
		return nil, err
	}

	// 3. Load all daily settled usage buckets (for balance ledger chronological events).
	dailyRows, err := q.QueryContext(ctx, `
		SELECT TO_CHAR(u.created_at AT TIME ZONE $2, 'YYYY-MM-DD') AS day,
			MAX(u.created_at) AS last_at,
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0) AS official_cost,
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0) AS settled_amount,
			COUNT(*) AS request_count,
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0) AS total_tokens
		FROM usage_logs u
		WHERE u.supplier_id = $1 AND COALESCE(u.supplier_pricing->>'source', '') <> 'pending'
		GROUP BY 1
		ORDER BY 1 ASC
	`, supplierID, tz)
	if err != nil {
		return nil, err
	}
	for dailyRows.Next() {
		var b service.SupplierDailyUsageBucket
		if err := dailyRows.Scan(&b.Day, &b.LastAt, &b.OfficialCost, &b.SettledAmount, &b.RequestCount, &b.TotalTokens); err != nil {
			_ = dailyRows.Close()
			return nil, err
		}
		raw.DailyUsages = append(raw.DailyUsages, b)
	}
	if err := dailyRows.Close(); err != nil {
		return nil, err
	}
	if err := dailyRows.Err(); err != nil {
		return nil, err
	}

	// 4. Load realtime unbilled settlement days (usage NOT covered by any confirmed/paid statement).
	rtRows, err := q.QueryContext(ctx, `
		SELECT TO_CHAR(u.created_at AT TIME ZONE $2, 'YYYY-MM-DD') AS day,
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0) AS official_cost,
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0) AS accrued_amount,
			COUNT(*) AS request_count,
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0) AS total_tokens,
			BOOL_OR(EXISTS (
				SELECT 1 FROM supplier_settlement_statements ds
				WHERE ds.supplier_id = $1 AND ds.status = 'draft'
				  AND u.created_at >= ds.period_start AND u.created_at < ds.period_end
			)) AS has_draft
		FROM usage_logs u
		WHERE u.supplier_id = $1
		  AND COALESCE(u.supplier_pricing->>'source', '') <> 'pending'
		  AND NOT EXISTS (
			SELECT 1 FROM supplier_settlement_statements cs
			WHERE cs.supplier_id = $1
			  AND cs.status IN ('confirmed', 'paid')
			  AND u.created_at >= cs.period_start
			  AND u.created_at < cs.period_end
		  )
		GROUP BY 1
		ORDER BY 1 DESC
	`, supplierID, tz)
	if err != nil {
		return nil, err
	}
	for rtRows.Next() {
		var d service.SupplierRealtimeSettlementDay
		var hasDraft bool
		if err := rtRows.Scan(&d.Date, &d.OfficialCost, &d.AccruedAmount, &d.RequestCount, &d.TotalTokens, &hasDraft); err != nil {
			_ = rtRows.Close()
			return nil, err
		}
		if hasDraft {
			d.Status = "draft_pending"
		} else {
			d.Status = "accrued"
		}
		raw.RealtimeDays = append(raw.RealtimeDays, d)
	}
	if err := rtRows.Close(); err != nil {
		return nil, err
	}
	if err := rtRows.Err(); err != nil {
		return nil, err
	}

	// 5. Load all withdrawals for this supplier.
	wRows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM supplier_withdrawals w
		JOIN supplier_profiles sp ON sp.id = w.supplier_id
		LEFT JOIN users u ON u.id = sp.user_id
		WHERE w.supplier_id = $1
		ORDER BY w.created_at DESC, w.id DESC
	`, supplierWithdrawalColumns), supplierID)
	if err != nil {
		return nil, err
	}
	for wRows.Next() {
		item, err := scanSupplierWithdrawal(wRows)
		if err != nil {
			_ = wRows.Close()
			return nil, err
		}
		raw.Withdrawals = append(raw.Withdrawals, *item)
	}
	if err := wRows.Close(); err != nil {
		return nil, err
	}
	if err := wRows.Err(); err != nil {
		return nil, err
	}

	// 6. Load all balance transfers/adjustments for this supplier.
	trRows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM supplier_balance_transfers t
		JOIN supplier_profiles sp ON sp.id = t.supplier_id
		LEFT JOIN users u ON u.id = sp.user_id
		LEFT JOIN supplier_profiles cp ON cp.id = t.counterparty_supplier_id
		LEFT JOIN users cpu ON cpu.id = cp.user_id
		WHERE t.supplier_id = $1
		ORDER BY t.created_at DESC, t.id DESC
	`, supplierBalanceTransferColumns), supplierID)
	if err != nil {
		return nil, err
	}
	for trRows.Next() {
		item, err := scanSupplierBalanceTransfer(trRows)
		if err != nil {
			_ = trRows.Close()
			return nil, err
		}
		raw.Transfers = append(raw.Transfers, *item)
	}
	if err := trRows.Close(); err != nil {
		return nil, err
	}
	if err := trRows.Err(); err != nil {
		return nil, err
	}

	return raw, nil
}

func (r *supplierRepository) ListPeriodAccountBreakdown(ctx context.Context, supplierID int64, start, end time.Time) ([]service.SupplierPeriodAccountItem, error) {
	rows, err := r.sql.QueryContext(ctx, `
		SELECT
			u.account_id,
			COALESCE(a.name, '') AS account_name,
			COALESCE(NULLIF(MAX(u.supplier_pricing->>'platform'), ''), MAX(a.platform), '') AS platform,
			COALESCE(NULLIF(MAX(u.supplier_pricing->>'supply_mode'), ''), '') AS supply_mode,
			COALESCE(NULLIF(MAX(u.supplier_pricing->>'channel'), ''), '') AS channel,
			COUNT(*) AS request_count,
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0) AS total_tokens,
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0) AS official_cost,
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0) AS settled_amount,
			BOOL_OR(a.id IS NULL OR a.deleted_at IS NOT NULL) AS withdrawn
		FROM usage_logs u
		LEFT JOIN accounts a ON a.id = u.account_id AND a.supplier_id = u.supplier_id
		WHERE u.supplier_id = $1
		  AND u.created_at >= $2
		  AND u.created_at < $3
		  AND COALESCE(u.supplier_pricing->>'source', '') <> 'pending'
		GROUP BY u.account_id, a.name
		ORDER BY settled_amount DESC, request_count DESC, u.account_id ASC
	`, supplierID, start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.SupplierPeriodAccountItem, 0)
	for rows.Next() {
		var item service.SupplierPeriodAccountItem
		if err := rows.Scan(
			&item.AccountID,
			&item.AccountName,
			&item.Platform,
			&item.SupplyMode,
			&item.Channel,
			&item.RequestCount,
			&item.TotalTokens,
			&item.OfficialCost,
			&item.SettledAmount,
			&item.Withdrawn,
		); err != nil {
			return nil, err
		}
		if item.OfficialCost > 0 {
			rate := item.SettledAmount / item.OfficialCost
			item.EffectiveRate = &rate
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const supplierWithdrawalColumns = `
	w.id, w.supplier_id, w.amount, w.payee_method, w.payee_account, w.payee_nickname,
	w.status, w.transfer_proof, w.reject_reason, w.admin_note,
	w.reviewed_by, w.reviewed_at, w.paid_at, w.cancelled_at, w.created_at, w.updated_at,
	sp.user_id, sp.company_name, sp.contact_email, u.email, u.login_name, u.username
`

func scanSupplierWithdrawal(scanner supplierSettlementScanner) (*service.SupplierWithdrawal, error) {
	var item service.SupplierWithdrawal
	var reviewedBy sql.NullInt64
	var reviewedAt, paidAt, cancelledAt sql.NullTime
	var supplierUserID int64
	var company, contactEmail, userEmail, loginName, username sql.NullString

	if err := scanner.Scan(
		&item.ID,
		&item.SupplierID,
		&item.Amount,
		&item.PayeeMethod,
		&item.PayeeAccount,
		&item.PayeeNickname,
		&item.Status,
		&item.TransferProof,
		&item.RejectReason,
		&item.AdminNote,
		&reviewedBy,
		&reviewedAt,
		&paidAt,
		&cancelledAt,
		&item.CreatedAt,
		&item.UpdatedAt,
		&supplierUserID,
		&company,
		&contactEmail,
		&userEmail,
		&loginName,
		&username,
	); err != nil {
		return nil, err
	}
	item.ReviewedBy = nullableInt64Ptr(reviewedBy)
	item.ReviewedAt = nullableTimePtr(reviewedAt)
	item.PaidAt = nullableTimePtr(paidAt)
	item.CancelledAt = nullableTimePtr(cancelledAt)
	item.Supplier = &service.SupplierProfile{
		ID:           item.SupplierID,
		UserID:       supplierUserID,
		CompanyName:  company.String,
		ContactEmail: contactEmail.String,
	}
	if userEmail.Valid || loginName.Valid || username.Valid {
		item.Supplier.User = &service.User{
			ID:        supplierUserID,
			Email:     userEmail.String,
			LoginName: loginName.String,
			Username:  username.String,
		}
	}
	return &item, nil
}

func (r *supplierRepository) getWithdrawalByIDWith(ctx context.Context, q sqlQueryer, id int64) (*service.SupplierWithdrawal, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM supplier_withdrawals w
		JOIN supplier_profiles sp ON sp.id = w.supplier_id
		LEFT JOIN users u ON u.id = sp.user_id
		WHERE w.id = $1
		LIMIT 1
	`, supplierWithdrawalColumns), id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrSupplierWithdrawalNotFound
	}
	item, err := scanSupplierWithdrawal(rows)
	if err != nil {
		return nil, err
	}
	return item, rows.Err()
}

func (r *supplierRepository) CreateSupplierWithdrawal(ctx context.Context, supplierID int64, w *service.SupplierWithdrawal, todayStart, todayEnd time.Time, minAmount float64) (*service.SupplierWithdrawal, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()

	// Serialize all balance-mutating operations per supplier.
	var lockedID int64
	if err := scanSingleRow(ctx, client, `SELECT id FROM supplier_profiles WHERE id = $1 FOR UPDATE`, []any{supplierID}, &lockedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrSupplierProfileNotFound
		}
		return nil, err
	}

	var pendingCount int64
	if err := scanSingleRow(ctx, client, `SELECT COUNT(*) FROM supplier_withdrawals WHERE supplier_id = $1 AND status = $2`, []any{supplierID, service.WithdrawalStatusPending}, &pendingCount); err != nil {
		return nil, err
	}
	if pendingCount > 0 {
		return nil, service.ErrSupplierWithdrawalPendingExists
	}

	var todayCount int64
	if err := scanSingleRow(ctx, client, `
		SELECT COUNT(*) FROM supplier_withdrawals
		WHERE supplier_id = $1
		  AND status IN ($2, $3)
		  AND created_at >= $4 AND created_at < $5
	`, []any{supplierID, service.WithdrawalStatusPending, service.WithdrawalStatusPaid, todayStart, todayEnd}, &todayCount); err != nil {
		return nil, err
	}
	if todayCount > 0 {
		return nil, service.ErrSupplierWithdrawalDailyLimit
	}

	raw, err := getSupplierFinanceRawDataWith(ctx, client, supplierID)
	if err != nil {
		return nil, err
	}
	var confirmedTotal, realtimeTotal, transferTotal, activeWithdrawn, legacyPaid float64
	for _, st := range raw.Statements {
		if st.Status == service.SupplierSettlementStatusConfirmed || st.Status == service.SupplierSettlementStatusPaid {
			confirmedTotal += st.PayableAmount
		}
		if st.Payment != nil {
			legacyPaid += st.Payment.PaidAmount
		}
	}
	for _, d := range raw.RealtimeDays {
		realtimeTotal += d.AccruedAmount
	}
	for _, tr := range raw.Transfers {
		transferTotal += tr.Amount
	}
	for _, existing := range raw.Withdrawals {
		if existing.Status == service.WithdrawalStatusPending || existing.Status == service.WithdrawalStatusPaid {
			activeWithdrawn += existing.Amount
		}
	}
	rawBalance := confirmedTotal + realtimeTotal + transferTotal - activeWithdrawn - legacyPaid
	withdrawable := service.FloorToCent(rawBalance)

	if w.Amount < minAmount {
		return nil, service.ErrSupplierWithdrawalBelowMin
	}
	if w.Amount > withdrawable+1e-9 {
		return nil, service.ErrSupplierWithdrawalInsufficient
	}

	var id int64
	err = scanSingleRow(ctx, client, `
		INSERT INTO supplier_withdrawals (
			supplier_id, amount, payee_method, payee_account, payee_nickname, status
		) VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`, []any{supplierID, w.Amount, w.PayeeMethod, w.PayeeAccount, w.PayeeNickname, service.WithdrawalStatusPending}, &id)
	if err != nil {
		if strings.Contains(err.Error(), "idx_supplier_withdrawals_one_pending") {
			return nil, service.ErrSupplierWithdrawalPendingExists
		}
		return nil, err
	}

	created, err := r.getWithdrawalByIDWith(ctx, client, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

func (r *supplierRepository) ListSupplierWithdrawals(ctx context.Context, params pagination.PaginationParams, filters service.SupplierWithdrawalListFilters) ([]service.SupplierWithdrawal, *pagination.PaginationResult, int64, error) {
	clauses := make([]string, 0, 2)
	args := make([]any, 0, 4)
	add := func(clause string, arg any) {
		args = append(args, arg)
		clauses = append(clauses, fmt.Sprintf(clause, len(args)))
	}
	if filters.SupplierID > 0 {
		add("w.supplier_id = $%d", filters.SupplierID)
	}
	if filters.Status != "" {
		add("w.status = $%d", filters.Status)
	}
	where := ""
	if len(clauses) > 0 {
		where = "WHERE " + strings.Join(clauses, " AND ")
	}

	var total int64
	if err := scanSingleRow(ctx, r.sql, `SELECT COUNT(*) FROM supplier_withdrawals w `+where, args, &total); err != nil {
		return nil, nil, 0, err
	}

	var pendingCount int64
	if filters.SupplierID > 0 {
		_ = scanSingleRow(ctx, r.sql, `SELECT COUNT(*) FROM supplier_withdrawals WHERE supplier_id = $1 AND status = 'pending'`, []any{filters.SupplierID}, &pendingCount)
	} else {
		_ = scanSingleRow(ctx, r.sql, `SELECT COUNT(*) FROM supplier_withdrawals WHERE status = 'pending'`, nil, &pendingCount)
	}

	query := fmt.Sprintf(`
		SELECT %s
		FROM supplier_withdrawals w
		JOIN supplier_profiles sp ON sp.id = w.supplier_id
		LEFT JOIN users u ON u.id = sp.user_id
		%s
		ORDER BY w.created_at DESC, w.id DESC
		LIMIT $%d OFFSET $%d
	`, supplierWithdrawalColumns, where, len(args)+1, len(args)+2)
	args = append(args, params.Limit(), params.Offset())

	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.SupplierWithdrawal, 0)
	for rows.Next() {
		item, err := scanSupplierWithdrawal(rows)
		if err != nil {
			return nil, nil, 0, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, 0, err
	}
	return items, paginationResultFromTotal(total, params), pendingCount, nil
}

func (r *supplierRepository) CancelSupplierWithdrawal(ctx context.Context, id, supplierID int64) (*service.SupplierWithdrawal, error) {
	var updatedID int64
	err := scanSingleRow(ctx, r.sql, `
		UPDATE supplier_withdrawals
		SET status = $3, cancelled_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND supplier_id = $2 AND status = $4
		RETURNING id
	`, []any{id, supplierID, service.WithdrawalStatusCancelled, service.WithdrawalStatusPending}, &updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrSupplierWithdrawalLocked
	}
	if err != nil {
		return nil, err
	}
	return r.getWithdrawalByIDWith(ctx, r.sql, updatedID)
}

func (r *supplierRepository) MarkSupplierWithdrawalPaid(ctx context.Context, id, reviewerID int64, input service.AdminWithdrawalPayInput) (*service.SupplierWithdrawal, error) {
	paidAt := time.Now()
	if input.PaidAt != nil {
		paidAt = *input.PaidAt
	}
	var updatedID int64
	err := scanSingleRow(ctx, r.sql, `
		UPDATE supplier_withdrawals
		SET status = $2,
			transfer_proof = $3,
			admin_note = $4,
			reviewed_by = $5,
			reviewed_at = NOW(),
			paid_at = $6,
			updated_at = NOW()
		WHERE id = $1 AND status = $7
		RETURNING id
	`, []any{id, service.WithdrawalStatusPaid, input.TransferProof, input.AdminNote, reviewerID, paidAt, service.WithdrawalStatusPending}, &updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrSupplierWithdrawalLocked
	}
	if err != nil {
		return nil, err
	}
	return r.getWithdrawalByIDWith(ctx, r.sql, updatedID)
}

func (r *supplierRepository) RejectSupplierWithdrawal(ctx context.Context, id, reviewerID int64, reason string) (*service.SupplierWithdrawal, error) {
	var updatedID int64
	err := scanSingleRow(ctx, r.sql, `
		UPDATE supplier_withdrawals
		SET status = $2,
			reject_reason = $3,
			reviewed_by = $4,
			reviewed_at = NOW(),
			updated_at = NOW()
		WHERE id = $1 AND status = $5
		RETURNING id
	`, []any{id, service.WithdrawalStatusRejected, reason, reviewerID, service.WithdrawalStatusPending}, &updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrSupplierWithdrawalLocked
	}
	if err != nil {
		return nil, err
	}
	return r.getWithdrawalByIDWith(ctx, r.sql, updatedID)
}

const supplierBalanceTransferColumns = `
	t.id, t.supplier_id, t.counterparty_supplier_id, t.transfer_group_id, t.amount, t.kind, t.note, t.created_by, t.created_at,
	sp.user_id, sp.company_name, sp.contact_email, u.email, u.login_name, u.username,
	cp.user_id, cp.company_name, cp.contact_email, cpu.email, cpu.login_name, cpu.username
`

func scanSupplierBalanceTransfer(scanner supplierSettlementScanner) (*service.SupplierBalanceTransfer, error) {
	var item service.SupplierBalanceTransfer
	var cpSupplierID, cpUserID sql.NullInt64
	var supplierUserID int64
	var company, contactEmail, userEmail, loginName, username sql.NullString
	var cpCompany, cpContactEmail, cpUserEmail, cpLoginName, cpUsername sql.NullString

	if err := scanner.Scan(
		&item.ID,
		&item.SupplierID,
		&cpSupplierID,
		&item.TransferGroupID,
		&item.Amount,
		&item.Kind,
		&item.Note,
		&item.CreatedBy,
		&item.CreatedAt,
		&supplierUserID,
		&company,
		&contactEmail,
		&userEmail,
		&loginName,
		&username,
		&cpUserID,
		&cpCompany,
		&cpContactEmail,
		&cpUserEmail,
		&cpLoginName,
		&cpUsername,
	); err != nil {
		return nil, err
	}
	item.CounterpartySupplierID = nullableInt64Ptr(cpSupplierID)
	item.Supplier = &service.SupplierProfile{
		ID:           item.SupplierID,
		UserID:       supplierUserID,
		CompanyName:  company.String,
		ContactEmail: contactEmail.String,
	}
	if userEmail.Valid || loginName.Valid || username.Valid {
		item.Supplier.User = &service.User{
			ID:        supplierUserID,
			Email:     userEmail.String,
			LoginName: loginName.String,
			Username:  username.String,
		}
	}
	if cpSupplierID.Valid {
		item.Counterparty = &service.SupplierProfile{
			ID:           cpSupplierID.Int64,
			UserID:       cpUserID.Int64,
			CompanyName:  cpCompany.String,
			ContactEmail: cpContactEmail.String,
		}
		if cpUserEmail.Valid || cpLoginName.Valid || cpUsername.Valid {
			item.Counterparty.User = &service.User{
				ID:        cpUserID.Int64,
				Email:     cpUserEmail.String,
				LoginName: cpLoginName.String,
				Username:  cpUsername.String,
			}
		}
	}
	return &item, nil
}

func (r *supplierRepository) CreateSupplierBalanceTransfer(ctx context.Context, input service.AdminBalanceTransferInput, operatorID int64) ([]service.SupplierBalanceTransfer, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()

	var insertedIDs []int64
	if input.Kind == service.BalanceTransferKindTransfer {
		// Lock in deterministic ID order to avoid deadlocks.
		first, second := input.FromSupplierID, input.ToSupplierID
		if first > second {
			first, second = second, first
		}
		var tmp int64
		if err := scanSingleRow(ctx, client, `SELECT id FROM supplier_profiles WHERE id = $1 FOR UPDATE`, []any{first}, &tmp); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, service.ErrSupplierProfileNotFound
			}
			return nil, err
		}
		if err := scanSingleRow(ctx, client, `SELECT id FROM supplier_profiles WHERE id = $1 FOR UPDATE`, []any{second}, &tmp); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, service.ErrSupplierProfileNotFound
			}
			return nil, err
		}

		// Verify sender has sufficient withdrawable balance.
		raw, err := getSupplierFinanceRawDataWith(ctx, client, input.FromSupplierID)
		if err != nil {
			return nil, err
		}
		var confirmedTotal, realtimeTotal, transferTotal, activeWithdrawn, legacyPaid float64
		for _, st := range raw.Statements {
			if st.Status == service.SupplierSettlementStatusConfirmed || st.Status == service.SupplierSettlementStatusPaid {
				confirmedTotal += st.PayableAmount
			}
			if st.Payment != nil {
				legacyPaid += st.Payment.PaidAmount
			}
		}
		for _, d := range raw.RealtimeDays {
			realtimeTotal += d.AccruedAmount
		}
		for _, tr := range raw.Transfers {
			transferTotal += tr.Amount
		}
		for _, w := range raw.Withdrawals {
			if w.Status == service.WithdrawalStatusPending || w.Status == service.WithdrawalStatusPaid {
				activeWithdrawn += w.Amount
			}
		}
		senderBalance := math.Floor((confirmedTotal+realtimeTotal+transferTotal-activeWithdrawn-legacyPaid)*100+1e-9) / 100
		if input.Amount > senderBalance+1e-9 {
			return nil, service.ErrSupplierWithdrawalInsufficient
		}

		var buf [12]byte
		_, _ = rand.Read(buf[:])
		groupID := hex.EncodeToString(buf[:])

		var outID, inID int64
		if err := scanSingleRow(ctx, client, `
			INSERT INTO supplier_balance_transfers (supplier_id, counterparty_supplier_id, transfer_group_id, amount, kind, note, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, []any{input.FromSupplierID, input.ToSupplierID, groupID, -input.Amount, service.BalanceTransferKindTransfer, input.Note, operatorID}, &outID); err != nil {
			return nil, err
		}
		if err := scanSingleRow(ctx, client, `
			INSERT INTO supplier_balance_transfers (supplier_id, counterparty_supplier_id, transfer_group_id, amount, kind, note, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, []any{input.ToSupplierID, input.FromSupplierID, groupID, input.Amount, service.BalanceTransferKindTransfer, input.Note, operatorID}, &inID); err != nil {
			return nil, err
		}
		insertedIDs = []int64{outID, inID}
	} else {
		var tmp int64
		if err := scanSingleRow(ctx, client, `SELECT id FROM supplier_profiles WHERE id = $1 FOR UPDATE`, []any{input.SupplierID}, &tmp); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, service.ErrSupplierProfileNotFound
			}
			return nil, err
		}
		var adjID int64
		if err := scanSingleRow(ctx, client, `
			INSERT INTO supplier_balance_transfers (supplier_id, counterparty_supplier_id, transfer_group_id, amount, kind, note, created_by)
			VALUES ($1, NULL, '', $2, $3, $4, $5)
			RETURNING id
		`, []any{input.SupplierID, input.Amount, service.BalanceTransferKindAdjustment, input.Note, operatorID}, &adjID); err != nil {
			return nil, err
		}
		insertedIDs = []int64{adjID}
	}

	out := make([]service.SupplierBalanceTransfer, 0, len(insertedIDs))
	for _, id := range insertedIDs {
		rows, err := client.QueryContext(ctx, fmt.Sprintf(`
			SELECT %s
			FROM supplier_balance_transfers t
			JOIN supplier_profiles sp ON sp.id = t.supplier_id
			LEFT JOIN users u ON u.id = sp.user_id
			LEFT JOIN supplier_profiles cp ON cp.id = t.counterparty_supplier_id
			LEFT JOIN users cpu ON cpu.id = cp.user_id
			WHERE t.id = $1
		`, supplierBalanceTransferColumns), id)
		if err != nil {
			return nil, err
		}
		if rows.Next() {
			item, err := scanSupplierBalanceTransfer(rows)
			_ = rows.Close()
			if err != nil {
				return nil, err
			}
			out = append(out, *item)
		} else {
			_ = rows.Close()
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *supplierRepository) ListSupplierBalanceTransfers(ctx context.Context, params pagination.PaginationParams, filters service.SupplierBalanceTransferListFilters) ([]service.SupplierBalanceTransfer, *pagination.PaginationResult, error) {
	clauses := make([]string, 0, 2)
	args := make([]any, 0, 4)
	add := func(clause string, arg any) {
		args = append(args, arg)
		clauses = append(clauses, fmt.Sprintf(clause, len(args)))
	}
	if filters.SupplierID > 0 {
		add("t.supplier_id = $%d", filters.SupplierID)
	}
	if filters.Kind != "" {
		add("t.kind = $%d", filters.Kind)
	}
	where := ""
	if len(clauses) > 0 {
		where = "WHERE " + strings.Join(clauses, " AND ")
	}

	var total int64
	if err := scanSingleRow(ctx, r.sql, `SELECT COUNT(*) FROM supplier_balance_transfers t `+where, args, &total); err != nil {
		return nil, nil, err
	}

	query := fmt.Sprintf(`
		SELECT %s
		FROM supplier_balance_transfers t
		JOIN supplier_profiles sp ON sp.id = t.supplier_id
		LEFT JOIN users u ON u.id = sp.user_id
		LEFT JOIN supplier_profiles cp ON cp.id = t.counterparty_supplier_id
		LEFT JOIN users cpu ON cpu.id = cp.user_id
		%s
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $%d OFFSET $%d
	`, supplierBalanceTransferColumns, where, len(args)+1, len(args)+2)
	args = append(args, params.Limit(), params.Offset())

	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.SupplierBalanceTransfer, 0)
	for rows.Next() {
		item, err := scanSupplierBalanceTransfer(rows)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return items, paginationResultFromTotal(total, params), nil
}
