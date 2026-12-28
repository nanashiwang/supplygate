package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// claimProxyVendors runs inside the account or endpoint transaction. The
// conditional upsert also serializes distinct proxy rows for the same IP.
func claimProxyVendors(ctx context.Context, exec sqlExecutor, host string, vendors []string) (int64, error) {
	if len(vendors) == 0 {
		var count int64
		err := scanSingleRow(ctx, exec, "SELECT COALESCE((SELECT used_count FROM system_proxy_ip_usage WHERE ip_key = system_proxy_ip_key($1)), 0)", []any{host}, &count)
		return count, err
	}
	if int64(len(vendors)) > service.MaxSystemProxyLifetimeUses {
		return 0, service.ErrSupplySystemProxyFull
	}
	seen := make(map[string]bool, len(vendors))
	for _, vendor := range vendors {
		if vendor == "" || seen[vendor] {
			return 0, service.ErrSupplySystemProxyFull
		}
		seen[vendor] = true
	}
	var count int64
	err := scanSingleRow(ctx, exec, `
		INSERT INTO system_proxy_ip_usage AS h (ip_key, used_vendors, used_count)
		VALUES (system_proxy_ip_key($1), $2::text[], cardinality($2::text[]))
		ON CONFLICT (ip_key) DO UPDATE
		SET used_vendors = h.used_vendors || EXCLUDED.used_vendors,
		    used_count = h.used_count + EXCLUDED.used_count
		WHERE NOT h.history_incomplete
		  AND NOT (h.used_vendors && EXCLUDED.used_vendors)
		  AND h.used_count + EXCLUDED.used_count <= $3
		RETURNING used_count`, []any{host, pq.Array(vendors), service.MaxSystemProxyLifetimeUses}, &count)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrSupplySystemProxyFull
	}
	return count, err
}

func (r *proxyRepository) attachVendorHistory(ctx context.Context, proxies []service.ProxyWithAccountCount) error {
	ids := make([]int64, 0, len(proxies))
	byID := make(map[int64]*service.ProxyWithAccountCount, len(proxies))
	for i := range proxies {
		p := &proxies[i]
		if !service.IsSupplierScopedProxyName(p.Name) {
			ids = append(ids, p.ID)
			byID[p.ID] = p
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT p.id, system_proxy_ip_key(p.host), COALESCE(h.used_vendors, '{}'),
		       COALESCE(h.used_count, 0), COALESCE(h.history_incomplete, false)
		FROM proxies p
		LEFT JOIN system_proxy_ip_usage h ON h.ip_key = system_proxy_ip_key(p.host)
		WHERE p.id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, count int64
		var key string
		var used pq.StringArray
		var incomplete bool
		if err := rows.Scan(&id, &key, &used, &count, &incomplete); err != nil {
			return err
		}
		p := byID[id]
		p.UsageKey = key
		p.UsedAccountCount = max(p.UsedAccountCount, count)
		p.UsedVendors = used
		p.HistoryIncomplete = incomplete
	}
	return rows.Err()
}
