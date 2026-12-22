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
	for _, platform := range []string{service.PlatformAntigravity, service.PlatformAnthropic, service.PlatformOpenAI, service.PlatformGemini} {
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
