package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The counts and account list use exactly the same classification. In particular,
// an approved but temporarily limited account should not count as available.
const poolStateSQL = `CASE
    WHEN approval_status <> 'approved' THEN approval_status
    WHEN status IN ('expired', 'error') OR expires_at <= NOW() THEN 'invalid'
    WHEN temp_unschedulable_until > NOW() OR rate_limit_reset_at > NOW()
        OR overload_until > NOW() THEN 'limited'
    WHEN status = 'active' AND schedulable THEN 'available'
    ELSE 'paused' END`

func (r *supplierRepository) Workload(ctx context.Context, supplierID int64) (*service.SupplierWorkload, error) {
	now := timezone.Now()
	result := &service.SupplierWorkload{ObservedAt: now, Timezone: timezone.Name()}
	// Return a stable set of rows even before a supplier adds their first account.
	loads := make(map[string]*service.SupplierPlatformLoad)
	for _, platform := range service.SupplierPlatforms() {
		result.Platforms = append(result.Platforms, service.SupplierPlatformLoad{Platform: platform})
	}
	for i := range result.Platforms {
		loads[result.Platforms[i].Platform] = &result.Platforms[i]
	}
	if err := r.readPoolCounts(ctx, supplierID, loads, &result.Total); err != nil {
		return nil, err
	}
	if err := r.readLoadWindows(ctx, supplierID, now, loads, &result.Total); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *supplierRepository) readPoolCounts(ctx context.Context, supplierID int64, loads map[string]*service.SupplierPlatformLoad, total *service.SupplierPlatformLoad) error {
	rows, err := r.sql.QueryContext(ctx, `
		SELECT platform, `+poolStateSQL+` AS state, COUNT(*)
		FROM accounts
		WHERE supplier_id = $1 AND owner_type = $2 AND deleted_at IS NULL
		GROUP BY 1, 2`, supplierID, service.AccountOwnerTypeSupplier)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var platform, state string
		var count int64
		if err := rows.Scan(&platform, &state, &count); err != nil {
			return err
		}
		for _, item := range []*service.SupplierPlatformLoad{total, loads[platform]} {
			if item == nil {
				continue
			}
			switch state {
			case service.AccountApprovalStatusPending:
				item.Pending += count
			case service.AccountApprovalStatusRejected:
				item.Rejected += count
			case service.AccountApprovalStatusReturned:
				item.Returned += count
			default:
				item.Accounts += count
				switch state {
				case "available":
					item.Available += count
				case "limited":
					item.Limited += count
				case "invalid":
					item.Invalid += count
				}
			}
		}
	}
	return rows.Err()
}

func (r *supplierRepository) readLoadWindows(ctx context.Context, supplierID int64, now time.Time, loads map[string]*service.SupplierPlatformLoad, total *service.SupplierPlatformLoad) error {
	today := timezone.StartOfDay(now)
	// Collapse all usage older than an hour into one row per platform. Retain
	// attributed costs even when an account has since been removed.
	rows, err := r.sql.QueryContext(ctx, `
		SELECT COALESCE(a.platform, ''),
			GREATEST(-1, FLOOR(EXTRACT(EPOCH FROM (u.created_at - $4::timestamptz)) / 60))::int AS bucket,
			COUNT(*), SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens),
			COUNT(*) FILTER (WHERE u.created_at >= $2),
			COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens) FILTER (WHERE u.created_at >= $2), 0),
			COALESCE(SUM(`+supplierSettlementCostExpr+`) FILTER (WHERE u.created_at >= $2), 0),
			COALESCE(SUM(`+supplierSettlementCostExpr+`) FILTER (WHERE u.created_at < $2), 0),
			COALESCE(SUM(duration_ms) FILTER (WHERE u.created_at >= $2), 0),
			COUNT(duration_ms) FILTER (WHERE u.created_at >= $2)
		FROM usage_logs u LEFT JOIN accounts a ON a.id = u.account_id AND a.supplier_id = u.supplier_id
		WHERE u.supplier_id = $1 AND u.created_at >= $3 AND u.created_at < $5
		GROUP BY 1, 2`, supplierID, today, today.AddDate(0, 0, -1), now.Add(-time.Hour), now)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	samples := make(map[*service.SupplierPlatformLoad]int64)
	for rows.Next() {
		var platform string
		var bucket int
		var requests, tokens, todayRequests, todayTokens, duration, n int64
		var amount, yesterday float64
		if err := rows.Scan(&platform, &bucket, &requests, &tokens, &todayRequests, &todayTokens, &amount, &yesterday, &duration, &n); err != nil {
			return err
		}
		for _, item := range []*service.SupplierPlatformLoad{total, loads[platform]} {
			if item == nil {
				continue
			}
			item.TodayRequests += todayRequests
			item.TodayTokens += todayTokens
			item.TodayAmount += amount
			item.YesterdayAmount += yesterday
			item.AverageMS += float64(duration)
			samples[item] += n
			if bucket >= 0 && bucket < len(item.Requests) {
				item.Requests[bucket] += requests
				item.Tokens[bucket] += tokens
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for item, count := range samples {
		if count > 0 {
			item.AverageMS /= float64(count)
		}
		for i := 55; i < 60; i++ {
			item.RPM += float64(item.Requests[i])
			item.TPM += float64(item.Tokens[i])
		}
		item.RPM /= 5
		item.TPM /= 5
	}
	return nil
}

func (r *supplierRepository) UsageReport(ctx context.Context, supplierID int64, filter service.SupplierReportFilter) ([]service.SupplierReportPoint, error) {
	format := "YYYY-MM-DD"
	if filter.Granularity == "hour" {
		format = "YYYY-MM-DD HH24:00"
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT TO_CHAR(u.created_at AT TIME ZONE $4, $5) AS date, COUNT(*),
			SUM(input_tokens), SUM(output_tokens),
			SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens),
			SUM(CASE WHEN u.supplier_pricing->>'source'='catalog' AND u.supplier_pricing->>'reviewed_by' IS NOT NULL
				THEN COALESCE((u.supplier_pricing->>'official_usd')::numeric,u.total_cost) ELSE u.total_cost END), SUM(`+supplierSettlementCostExpr+`), COUNT(DISTINCT u.account_id)
		FROM usage_logs u LEFT JOIN accounts a ON a.id = u.account_id AND a.supplier_id = u.supplier_id
		WHERE u.supplier_id = $1 AND u.created_at >= $2 AND u.created_at < $3
		  AND ($6 = '' OR COALESCE(u.supplier_pricing->>'platform',a.platform) = $6)
		  AND ($8 = '' OR COALESCE(u.supplier_pricing->>'supply_mode','api') = $8)
		  AND ($7 = '' OR strpos(lower(a.name), lower($7)) > 0 OR u.account_id::text = regexp_replace($7, '^#', ''))
		GROUP BY 1 ORDER BY 1`, supplierID, filter.Start, filter.End, timezone.Name(), format, filter.Platform, filter.Search, filter.SupplyMode)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]service.SupplierReportPoint, 0)
	for rows.Next() {
		var point service.SupplierReportPoint
		if err := rows.Scan(&point.Date, &point.Requests, &point.InputTokens, &point.OutputTokens, &point.TotalTokens, &point.Cost, &point.Settlement, &point.ActiveAccounts); err != nil {
			return nil, err
		}
		result = append(result, point)
	}
	return result, rows.Err()
}

func (r *supplierRepository) AccountsSummary(ctx context.Context, supplierID int64, filter service.SupplierPoolFilter) (*service.SupplierAccountsSummary, error) {
	summary := &service.SupplierAccountsSummary{
		ByAccount: make(map[int64]service.SupplierAccountUsageSummary),
	}

	rows, err := r.sql.QueryContext(ctx, `
		SELECT approval_status, schedulable, `+poolStateSQL+` AS state, COUNT(*)
		FROM accounts
		WHERE supplier_id = $1
		  AND owner_type = $2
		  AND deleted_at IS NULL
		  AND ($3 = '' OR platform = $3)
		  AND ($4 = '' OR COALESCE(extra->>'supply_mode', 'api') = $4)
		GROUP BY 1, 2, 3`,
		supplierID, service.AccountOwnerTypeSupplier, filter.Platform, filter.SupplyMode,
	)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var approval, state string
		var schedulable bool
		var count int64
		if err := rows.Scan(&approval, &schedulable, &state, &count); err != nil {
			_ = rows.Close()
			return nil, err
		}
		summary.Total += count
		if approval == service.AccountApprovalStatusApproved {
			summary.InPool += count
			if schedulable {
				summary.Dispatch += count
			} else {
				summary.Candidate += count
			}
		}
		switch state {
		case "available":
			summary.Available += count
		case "limited":
			summary.Limited += count
		case "invalid":
			summary.Invalid += count
		case "paused":
			summary.Paused += count
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	usageRows, err := r.sql.QueryContext(ctx, `
		SELECT
			u.account_id,
			COUNT(*) AS requests,
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0) AS total_tokens,
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0) AS official_cost,
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0) AS settled_amount
		FROM usage_logs u
		WHERE u.supplier_id = $1
		  AND COALESCE(u.supplier_pricing->>'source', '') <> 'pending'
		GROUP BY u.account_id`,
		supplierID,
	)
	if err != nil {
		return nil, err
	}
	for usageRows.Next() {
		var row service.SupplierAccountUsageSummary
		if err := usageRows.Scan(&row.AccountID, &row.Requests, &row.TotalTokens, &row.OfficialCost, &row.SettledAmount); err != nil {
			_ = usageRows.Close()
			return nil, err
		}
		summary.ByAccount[row.AccountID] = row
	}
	if err := usageRows.Close(); err != nil {
		return nil, err
	}
	if err := usageRows.Err(); err != nil {
		return nil, err
	}
	return summary, nil
}

func (r *supplierRepository) BillBreakdown(ctx context.Context, supplierID int64, filter service.SupplierReportFilter) (*service.SupplierBillBreakdown, error) {
	tz := timezone.Name()
	out := &service.SupplierBillBreakdown{
		StartDate: filter.Start.In(timezone.Location()).Format(time.DateOnly),
		EndDate:   filter.End.AddDate(0, 0, -1).In(timezone.Location()).Format(time.DateOnly),
		Timezone:  tz,
		Daily:     make([]service.SupplierReportPoint, 0),
		ByAccount: make([]service.SupplierBillAccountRow, 0),
		ByChannel: make([]service.SupplierBillChannelRow, 0),
		ByModel:   make([]service.SupplierBillModelRow, 0),
	}

	const billWhere = `
		FROM usage_logs u
		LEFT JOIN accounts a ON a.id = u.account_id AND a.supplier_id = u.supplier_id
		WHERE u.supplier_id = $1
		  AND u.created_at >= $2
		  AND u.created_at < $3
		  AND ($4 = '' OR COALESCE(u.supplier_pricing->>'platform', a.platform) = $4)
		  AND ($5 = '' OR COALESCE(u.supplier_pricing->>'supply_mode', 'api') = $5)
		  AND ($6 = '' OR strpos(lower(COALESCE(a.name, '')), lower($6)) > 0 OR u.account_id::text = regexp_replace($6, '^#', ''))`
	baseArgs := []any{supplierID, filter.Start, filter.End, filter.Platform, filter.SupplyMode, filter.Search}

	// 1. Period summary with exact distinct active account count.
	if err := scanSingleRow(ctx, r.sql, `
		SELECT
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0),
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0),
			COUNT(*),
			COUNT(DISTINCT u.account_id),
			COALESCE(SUM(u.input_tokens), 0),
			COALESCE(SUM(u.output_tokens), 0),
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0)
		`+billWhere, baseArgs,
		&out.Summary.OfficialCost,
		&out.Summary.SettledAmount,
		&out.Summary.Requests,
		&out.Summary.ActiveAccounts,
		&out.Summary.InputTokens,
		&out.Summary.OutputTokens,
		&out.Summary.TotalTokens,
	); err != nil {
		return nil, err
	}

	// 2. Daily breakdown in platform settlement timezone.
	dailyRows, err := r.sql.QueryContext(ctx, `
		SELECT
			TO_CHAR(u.created_at AT TIME ZONE $7, 'YYYY-MM-DD') AS date,
			COUNT(*),
			COALESCE(SUM(u.input_tokens), 0),
			COALESCE(SUM(u.output_tokens), 0),
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0),
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0),
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0),
			COUNT(DISTINCT u.account_id)
		`+billWhere+`
		GROUP BY 1
		ORDER BY 1 ASC`, append(append([]any{}, baseArgs...), tz)...)
	if err != nil {
		return nil, err
	}
	for dailyRows.Next() {
		var p service.SupplierReportPoint
		if err := dailyRows.Scan(&p.Date, &p.Requests, &p.InputTokens, &p.OutputTokens, &p.TotalTokens, &p.Cost, &p.Settlement, &p.ActiveAccounts); err != nil {
			_ = dailyRows.Close()
			return nil, err
		}
		out.Daily = append(out.Daily, p)
	}
	if err := dailyRows.Close(); err != nil {
		return nil, err
	}
	if err := dailyRows.Err(); err != nil {
		return nil, err
	}

	// 3. By account breakdown.
	accountRows, err := r.sql.QueryContext(ctx, `
		SELECT
			u.account_id,
			COALESCE(a.name, '') AS account_name,
			COALESCE(NULLIF(MAX(u.supplier_pricing->>'platform'), ''), MAX(a.platform), '') AS platform,
			COALESCE(NULLIF(MAX(u.supplier_pricing->>'supply_mode'), ''), 'api') AS supply_mode,
			COALESCE(NULLIF(MAX(u.supplier_pricing->>'channel'), ''), '') AS channel,
			COUNT(*),
			COALESCE(SUM(u.input_tokens), 0),
			COALESCE(SUM(u.output_tokens), 0),
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0),
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0) AS official_cost,
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0) AS settled_amount,
			BOOL_OR(a.id IS NULL OR a.deleted_at IS NOT NULL) AS withdrawn
		`+billWhere+`
		GROUP BY u.account_id, a.name
		ORDER BY official_cost DESC, settled_amount DESC, u.account_id ASC`, baseArgs...)
	if err != nil {
		return nil, err
	}
	for accountRows.Next() {
		var row service.SupplierBillAccountRow
		if err := accountRows.Scan(
			&row.AccountID, &row.AccountName, &row.Platform, &row.SupplyMode, &row.Channel,
			&row.Requests, &row.InputTokens, &row.OutputTokens, &row.TotalTokens,
			&row.OfficialCost, &row.SettledAmount, &row.Withdrawn,
		); err != nil {
			_ = accountRows.Close()
			return nil, err
		}
		out.ByAccount = append(out.ByAccount, row)
	}
	if err := accountRows.Close(); err != nil {
		return nil, err
	}
	if err := accountRows.Err(); err != nil {
		return nil, err
	}

	// 4. By channel / vendor breakdown.
	channelRows, err := r.sql.QueryContext(ctx, `
		SELECT
			COALESCE(NULLIF(u.supplier_pricing->>'platform', ''), a.platform, '') AS platform,
			COALESCE(NULLIF(u.supplier_pricing->>'supply_mode', ''), 'api') AS supply_mode,
			COALESCE(NULLIF(u.supplier_pricing->>'channel', ''), '') AS channel,
			COUNT(DISTINCT u.account_id),
			COUNT(*),
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0),
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0) AS official_cost,
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0) AS settled_amount
		`+billWhere+`
		GROUP BY 1, 2, 3
		ORDER BY official_cost DESC, settled_amount DESC`, baseArgs...)
	if err != nil {
		return nil, err
	}
	for channelRows.Next() {
		var row service.SupplierBillChannelRow
		if err := channelRows.Scan(
			&row.Platform, &row.SupplyMode, &row.Channel, &row.ActiveAccounts,
			&row.Requests, &row.TotalTokens, &row.OfficialCost, &row.SettledAmount,
		); err != nil {
			_ = channelRows.Close()
			return nil, err
		}
		out.ByChannel = append(out.ByChannel, row)
	}
	if err := channelRows.Close(); err != nil {
		return nil, err
	}
	if err := channelRows.Err(); err != nil {
		return nil, err
	}

	// 5. By model breakdown.
	modelRows, err := r.sql.QueryContext(ctx, `
		SELECT
			COALESCE(NULLIF(u.supplier_pricing->>'model', ''), NULLIF(u.requested_model, ''), u.model) AS model,
			COALESCE(NULLIF(MAX(u.supplier_pricing->>'platform'), ''), MAX(a.platform), '') AS platform,
			COUNT(*),
			COALESCE(SUM(u.input_tokens), 0),
			COALESCE(SUM(u.output_tokens), 0),
			COALESCE(SUM(u.input_tokens + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens), 0),
			COALESCE(SUM(`+supplierOfficialCostExpr+`), 0) AS official_cost,
			COALESCE(SUM(`+supplierSettlementCostExpr+`), 0) AS settled_amount
		`+billWhere+`
		GROUP BY 1
		ORDER BY official_cost DESC, settled_amount DESC, model ASC`, baseArgs...)
	if err != nil {
		return nil, err
	}
	for modelRows.Next() {
		var row service.SupplierBillModelRow
		if err := modelRows.Scan(
			&row.Model, &row.Platform, &row.Requests, &row.InputTokens, &row.OutputTokens, &row.TotalTokens,
			&row.OfficialCost, &row.SettledAmount,
		); err != nil {
			_ = modelRows.Close()
			return nil, err
		}
		out.ByModel = append(out.ByModel, row)
	}
	if err := modelRows.Close(); err != nil {
		return nil, err
	}
	if err := modelRows.Err(); err != nil {
		return nil, err
	}

	return out, nil
}
