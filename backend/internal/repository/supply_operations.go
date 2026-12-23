package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const supplyTokensSQL = "input_tokens::bigint + output_tokens + cache_creation_tokens + cache_read_tokens"

// Aggregate BEFORE joining the three sources. A provider can have several live
// accounts, a monthly statement and traffic from many different key owners.
// Only the supplier snapshot in the usage log owns historical usage.
const supplyReportSQL = `
WITH providers AS (
 SELECT s.id supplier_id, s.user_id, u.login_name, u.username, u.email, s.company_name company
 FROM supplier_profiles s JOIN users u ON u.id=s.user_id
 WHERE ($1::bigint=0 OR s.user_id=$1) AND (
    $2::text='' OR s.user_id::text=$2 OR strpos(lower(u.login_name),lower($2))>0
    OR strpos(lower(u.username),lower($2))>0
    OR strpos(lower(u.email),lower($2))>0 OR strpos(lower(s.company_name),lower($2))>0
 )
), inventory AS (
 SELECT a.supplier_id, COUNT(*) accounts,
   COUNT(*) FILTER(WHERE (` + poolStateSQL + `)='available') available,
   COUNT(*) FILTER(WHERE a.approval_status='pending' OR a.supplier_edit_request_status='pending'
     OR (a.approval_status='approved' AND EXISTS (
       SELECT 1 FROM supplier_account_pricing_revisions r WHERE r.account_id=a.id AND r.status='pending'
     ))) pending
 FROM accounts a JOIN providers p ON p.supplier_id=a.supplier_id
 WHERE a.deleted_at IS NULL AND a.owner_type='supplier'
 GROUP BY a.supplier_id
), buckets AS (
 SELECT l.supplier_id, to_char(l.created_at AT TIME ZONE $6::text, $7) bucket,
   MAX(l.created_at) last_used, COUNT(*) requests, SUM(` + supplyTokensSQL + `) tokens,
   SUM(total_cost) standard, SUM(actual_cost) charged, SUM(` + supplierSettlementCostExpr + `) supply
 FROM usage_logs l JOIN providers p ON p.supplier_id=l.supplier_id
 WHERE l.created_at >= $3 AND l.created_at < $4 AND l.supplier_id IS NOT NULL
 GROUP BY l.supplier_id, bucket
), totals AS (
 SELECT supplier_id, MAX(last_used) last_used, SUM(requests) requests,
   SUM(tokens) tokens, SUM(standard) standard, SUM(charged) charged, SUM(supply) supply
 FROM buckets GROUP BY supplier_id
), report AS (
 SELECT p.*, t.last_used, COALESCE(t.requests,0) requests, COALESCE(t.tokens,0) tokens,
   COALESCE(t.standard,0) standard, COALESCE(t.charged,0) charged, COALESCE(t.supply,0) supply,
   COALESCE(i.accounts,0) accounts, COALESCE(i.available,0) available, COALESCE(i.pending,0) pending,
   COALESCE(b.status,'') statement_status, COALESCE(b.payable_amount,0) payable,
   COALESCE(m.paid_amount,0) paid
 FROM providers p
 LEFT JOIN inventory i USING(supplier_id) LEFT JOIN totals t USING(supplier_id)
 LEFT JOIN supplier_settlement_statements b ON b.supplier_id=p.supplier_id
   AND b.period_start=$5 AND b.status<>'voided'
 LEFT JOIN supplier_settlement_payments m ON m.statement_id=b.id
), summary AS (
 SELECT COUNT(*) providers, COUNT(*) FILTER(WHERE requests>0) active,
   SUM(accounts) accounts, SUM(available) available, SUM(pending) pending,
   SUM(requests) requests, SUM(tokens) tokens, SUM(standard) standard, SUM(charged) charged, SUM(supply) supply,
   COUNT(*) FILTER(WHERE statement_status='draft') drafts,
   COUNT(*) FILTER(WHERE statement_status='confirmed') confirmed,
   SUM(payable) FILTER(WHERE statement_status='confirmed') outstanding, SUM(paid) paid
 FROM report
), trend AS (
 SELECT bucket, SUM(requests) requests, SUM(tokens) tokens, SUM(standard) standard,
   SUM(charged) charged, SUM(supply) supply FROM buckets GROUP BY bucket
), page AS (
 SELECT * FROM report ORDER BY supply DESC, requests DESC, pending DESC, supplier_id DESC LIMIT $8 OFFSET $9
)
SELECT json_build_object('summary',(SELECT row_to_json(summary) FROM summary),
 'items',COALESCE((SELECT json_agg(page ORDER BY supply DESC,requests DESC,pending DESC,supplier_id DESC) FROM page),'[]'),
 'trend',COALESCE((SELECT json_agg(trend) FROM trend),'[]'))::text`

func (r *supplierRepository) SupplyReport(ctx context.Context, f service.SupplyReportFilter) (*service.SupplyReport, error) {
	hourly := f.Start.AddDate(0, 0, 1).Equal(f.End)
	sqlFormat, format := "YYYY-MM-DD", time.DateOnly
	if hourly {
		sqlFormat, format = "HH24:00", "15:00"
	}
	zone := f.Start.Location().String()
	if zone == "Local" {
		// Before app timezone initialization use the local offset (UTC in CI).
		zone = f.Start.Format("-07:00")
		if zone[0] == '+' {
			zone = "-" + zone[1:]
		} else {
			zone = "+" + zone[1:]
		} // PostgreSQL POSIX offsets
	}
	args := []any{f.UserID, f.Search, f.Start, f.End, f.Month, zone, sqlFormat, f.PageSize, (f.Page - 1) * f.PageSize}
	var raw string
	if err := scanSingleRow(ctx, r.sql, supplyReportSQL, args, &raw); err != nil {
		return nil, err
	}
	var result service.SupplyReport
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	// Keep quiet intervals visible and preserve chronological ordering.
	points := make(map[string]service.SupplyPoint, len(result.Trend))
	for _, pt := range result.Trend {
		points[pt.Bucket] = pt
	}
	result.Trend = nil
	for t := f.Start; t.Before(f.End); {
		label := t.Format(format)
		pt := points[label]
		pt.Bucket = label
		result.Trend = append(result.Trend, pt)
		if hourly {
			// Both occurrences of a repeated local hour share the same SQL bucket.
			t = t.Add(time.Hour)
			if t.Before(f.End) && t.Format(format) == label {
				t = t.Add(time.Hour)
			}
		} else {
			t = t.AddDate(0, 0, 1)
		}
	}
	return &result, nil
}

// Only identifiers and metering fields are exposed. No credentials, key
// material, prompts or customer IPs are needed to reconcile a call.
const supplyDetailSQL = `
WITH traffic AS (
 SELECT id,created_at,request_id,account_id,api_key_id key_id,model,
   supplier_pricing->>'supply_mode' AS supply_mode, supplier_pricing->>'channel' AS channel,
   (supplier_pricing->>'discount')::numeric AS discount, supplier_pricing->>'source'='pending' AS pending,
   ` + supplyTokensSQL + ` tokens, total_cost standard, actual_cost charged, ` + supplierSettlementCostExpr + ` supply
 FROM usage_logs WHERE supplier_id=$1 AND created_at >= $2 AND created_at < $3
), by_account AS (
 SELECT account_id,COUNT(*) requests,SUM(tokens) tokens,SUM(standard) standard,
   SUM(charged) charged,SUM(supply) supply
 FROM traffic GROUP BY account_id ORDER BY supply DESC, requests DESC, account_id LIMIT 10
), ranked_accounts AS (
 SELECT b.*,COALESCE(a.name,'') name,(a.id IS NULL OR a.deleted_at IS NOT NULL) withdrawn
 FROM by_account b LEFT JOIN accounts a ON a.id=b.account_id AND a.supplier_id=$1
), by_model AS (
 SELECT model name,COUNT(*) requests,SUM(tokens) tokens,SUM(standard) standard,
   SUM(charged) charged,SUM(supply) supply
 FROM traffic GROUP BY model ORDER BY supply DESC, requests DESC, model LIMIT 10
), page AS (
 SELECT * FROM traffic ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5
), calls AS (
 SELECT p.*,COALESCE(a.name,'') account_name
 FROM page p LEFT JOIN accounts a ON a.id=p.account_id AND a.supplier_id=$1
)
SELECT json_build_object('total',(SELECT count(*) FROM traffic),
 'accounts',COALESCE((SELECT json_agg(r ORDER BY supply DESC,requests DESC,account_id) FROM ranked_accounts r),'[]'),
 'models',COALESCE((SELECT json_agg(m ORDER BY supply DESC,requests DESC,name) FROM by_model m),'[]'),
 'calls',COALESCE((SELECT json_agg(c ORDER BY created_at DESC,id DESC) FROM calls c),'[]'))::text
FROM supplier_profiles WHERE id=$1`

func (r *supplierRepository) SupplyDetail(ctx context.Context, supplierID int64, f service.SupplyReportFilter) (*service.SupplyDetail, error) {
	args := []any{supplierID, f.Start, f.End, f.PageSize, (f.Page - 1) * f.PageSize}
	var raw string
	if err := scanSingleRow(ctx, r.sql, supplyDetailSQL, args, &raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrSupplierProfileNotFound
		}
		return nil, err
	}
	var result service.SupplyDetail
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	return &result, nil
}
