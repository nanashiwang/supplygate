package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func queryAccountProxyID(ctx context.Context, exec sqlExecutor, accountID int64) (*int64, error) {
	if exec == nil || accountID <= 0 {
		return nil, nil
	}
	rows, err := exec.QueryContext(ctx, "SELECT proxy_id FROM accounts WHERE id = $1 AND deleted_at IS NULL", accountID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var proxyID sql.NullInt64
	if err := rows.Scan(&proxyID); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !proxyID.Valid || proxyID.Int64 <= 0 {
		return nil, nil
	}
	id := proxyID.Int64
	return &id, nil
}

// recordProxyBindingUsage increments the cumulative lifetime usage counter for
// proxyID when valid account(s)/key(s) bind to it.
func recordProxyBindingUsage(ctx context.Context, exec sqlExecutor, proxyID int64, delta int64) error {
	if exec == nil || proxyID <= 0 || delta <= 0 {
		return nil
	}
	_, err := exec.ExecContext(
		ctx,
		`UPDATE proxies p SET used_account_count = GREATEST(used_account_count + $2, (
			SELECT used_count FROM system_proxy_ip_usage
			WHERE ip_key = system_proxy_ip_key(p.host) AND p.name !~ '^供号#[0-9]+ · '
		)), updated_at = NOW() WHERE id = $1 AND deleted_at IS NULL`,
		proxyID,
		delta,
	)
	return err
}

// retireExhaustedSystemProxyIfIdle automatically disables an active platform
// system proxy once it has reached MaxSystemProxyLifetimeUses (3) and every
// active account previously bound to it has been released.
func retireExhaustedSystemProxyIfIdle(ctx context.Context, exec sqlExecutor, proxyID int64) error {
	if exec == nil || proxyID <= 0 {
		return nil
	}
	rows, err := exec.QueryContext(
		ctx,
		"SELECT name, status, used_account_count FROM proxies WHERE id = $1 AND deleted_at IS NULL",
		proxyID,
	)
	if err != nil {
		return err
	}
	var (
		name      string
		status    string
		usedCount int64
		found     bool
	)
	if rows.Next() {
		if scanErr := rows.Scan(&name, &status, &usedCount); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		found = true
	}
	if closeErr := rows.Close(); closeErr != nil {
		return closeErr
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found || status != service.StatusActive || service.IsSupplierScopedProxyName(name) || usedCount < service.MaxSystemProxyLifetimeUses {
		return nil
	}

	// Single conditional UPDATE prevents racing with a concurrent bind.
	_, err = exec.ExecContext(ctx, `
		UPDATE proxies p
		SET status = $2,
		    updated_at = NOW()
		WHERE p.id = $1
		  AND p.deleted_at IS NULL
		  AND p.status = $3
		  AND p.used_account_count >= $4
		  AND NOT EXISTS (
		      SELECT 1
		      FROM accounts a
		      WHERE a.proxy_id = p.id
		        AND a.deleted_at IS NULL
		        AND a.status <> $2
		        AND a.approval_status NOT IN ($5, $6)
		  )
	`,
		proxyID,
		service.StatusDisabled,
		service.StatusActive,
		service.MaxSystemProxyLifetimeUses,
		service.AccountApprovalStatusReturned,
		service.AccountApprovalStatusRejected,
	)
	return err
}
