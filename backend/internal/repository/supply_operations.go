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
 SELECT u.supplier_id, to_char(u.created_at AT TIME ZONE $6::text, $7) bucket,
   MAX(u.created_at) last_used, COUNT(*) requests, SUM(` + supplyTokensSQL + `) tokens,
   SUM(` + supplierOfficialCostExpr + `) official, COUNT(*) FILTER(WHERE supplier_pricing->>'source'='pending') pending_requests,
   SUM(total_cost) standard, SUM(actual_cost) charged, SUM(` + supplierSettlementCostExpr + `) supply
 FROM usage_logs u JOIN providers p ON p.supplier_id=u.supplier_id
 WHERE u.created_at >= $3 AND u.created_at < $4 AND u.supplier_id IS NOT NULL
 GROUP BY u.supplier_id, bucket
), totals AS (
 SELECT supplier_id, MAX(last_used) last_used, SUM(requests) requests,
   SUM(tokens) tokens, SUM(official) official, SUM(pending_requests) pending_requests,
   SUM(standard) standard, SUM(charged) charged, SUM(supply) supply
 FROM buckets GROUP BY supplier_id
), report AS (
 SELECT p.*, t.last_used, COALESCE(t.requests,0) requests, COALESCE(t.tokens,0) tokens,
   COALESCE(t.official,0) official, COALESCE(t.pending_requests,0) pending_requests,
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
   SUM(requests) requests, SUM(tokens) tokens, SUM(official) official, SUM(pending_requests) pending_requests,
   SUM(standard) standard, SUM(charged) charged, SUM(supply) supply,
   COUNT(*) FILTER(WHERE statement_status='draft') drafts,
   COUNT(*) FILTER(WHERE statement_status='confirmed') confirmed,
   SUM(payable) FILTER(WHERE statement_status='confirmed') outstanding, SUM(paid) paid
 FROM report
), trend AS (
 SELECT bucket, SUM(requests) requests, SUM(tokens) tokens, SUM(official) official, SUM(pending_requests) pending_requests,
   SUM(standard) standard,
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
// Prefer the pricing snapshot. Only use a still-owned account to fill gaps
// in legacy logs, following EffectiveAccountPoolScope for pre-catalog accounts.
// GROUPING SETS computes all three independent totals before paging the calls.
const supplyDetailSQL = `
WITH owned AS (
 SELECT id, name, deleted_at, platform,
   CASE WHEN extra->>'supply_mode' IN ('api','subscription') THEN extra->>'supply_mode'
        WHEN type IN ('oauth','setup-token') THEN 'subscription' ELSE 'api' END AS mode
 FROM accounts WHERE supplier_id=$1 AND owner_type='supplier'
), metered AS (
 SELECT u.id,u.created_at,u.request_id,u.account_id,u.api_key_id key_id,
   COALESCE(NULLIF(u.supplier_pricing->>'model',''),NULLIF(u.requested_model,''),u.model) AS model,
   COALESCE(NULLIF(u.supplier_pricing->>'platform',''),a.platform) AS platform,
   COALESCE(NULLIF(u.supplier_pricing->>'supply_mode',''),a.mode) AS supply_mode,
   u.supplier_pricing->>'channel' AS channel, (u.supplier_pricing->>'discount')::numeric AS discount,
   u.supplier_pricing->>'source'='pending' AS pending,
   ` + supplyTokensSQL + ` tokens, ` + supplierOfficialCostExpr + ` official,
   total_cost standard, actual_cost charged, ` + supplierSettlementCostExpr + ` supply
 FROM usage_logs u LEFT JOIN owned a ON a.id=u.account_id
 WHERE u.supplier_id=$1 AND u.created_at >= $2 AND u.created_at < $3
   AND ($6::bigint=0 OR u.account_id=$6)
), labeled AS (
 SELECT *, COALESCE(platform || ':' || supply_mode, 'unknown') AS pool FROM metered
), traffic AS (
 SELECT * FROM labeled WHERE ($7::text='' OR pool=$7) AND ($8::text='' OR model=$8)
), grouped AS (
 SELECT account_id, model, pool, COUNT(*) requests, COUNT(*) FILTER(WHERE pending) pending_requests,
   SUM(tokens) tokens,SUM(official) official,SUM(standard) standard,SUM(charged) charged,SUM(supply) supply,
   CASE WHEN MIN(pool)=MAX(pool) THEN MIN(pool) END single_pool
 FROM traffic GROUP BY GROUPING SETS ((account_id),(model),(pool),())
), summary AS (
 SELECT * FROM grouped WHERE account_id IS NULL AND model IS NULL AND pool IS NULL
), by_account AS (
 SELECT COALESCE(g.account_id,a.id) account_id,COALESCE(a.name,'') name,
   (a.id IS NULL OR a.deleted_at IS NOT NULL) withdrawn,
   CASE WHEN g.account_id IS NULL THEN a.platform || ':' || a.mode ELSE g.single_pool END pool,
   g.requests,g.pending_requests,g.tokens,g.official,g.standard,g.charged,g.supply
 FROM (SELECT * FROM grouped WHERE account_id IS NOT NULL) g FULL JOIN owned a ON a.id=g.account_id
 WHERE g.account_id IS NOT NULL OR (a.deleted_at IS NULL AND ($6=0 OR a.id=$6) AND $7='' AND $8='')
), page AS (
 SELECT * FROM traffic ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5
), calls AS (
 SELECT p.*,COALESCE(a.name,'') account_name FROM page p LEFT JOIN owned a ON a.id=p.account_id
)
SELECT json_build_object('summary',(SELECT row_to_json(summary) FROM summary),
 'accounts',COALESCE((SELECT json_agg(r ORDER BY official DESC NULLS LAST,supply DESC,requests DESC,account_id) FROM by_account r),'[]'),
 'models',COALESCE((SELECT json_agg(m ORDER BY official DESC,supply DESC,requests DESC,name)
   FROM (SELECT model name, single_pool pool, requests,pending_requests,tokens,official,standard,charged,supply
         FROM grouped WHERE model IS NOT NULL) m),'[]'),
 'pools',COALESCE((SELECT json_agg(p ORDER BY official DESC,supply DESC,requests DESC,name)
   FROM (SELECT pool name, requests,pending_requests,tokens,official,standard,charged,supply
         FROM grouped WHERE pool IS NOT NULL) p),'[]'),
 'calls',COALESCE((SELECT json_agg(c ORDER BY created_at DESC,id DESC) FROM calls c),'[]'))::text
FROM supplier_profiles WHERE id=$1`

func (r *supplierRepository) SupplyDetail(ctx context.Context, supplierID int64, f service.SupplyReportFilter) (*service.SupplyDetail, error) {
	args := []any{supplierID, f.Start, f.End, f.PageSize, (f.Page - 1) * f.PageSize, f.AccountID, f.Pool, f.Model}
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
	result.Total = result.Summary.Requests
	return &result, nil
}
