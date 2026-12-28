package repository

import (
	"context"
	"errors"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	dbproxy "github.com/Wei-Shaw/sub2api/ent/proxy"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Keep the account change, proxy lock and lifetime counter in one transaction.
// Cache updates must only publish committed bindings.
func (r *accountRepository) writeProxyBinding(ctx context.Context, ids []int64, write func(*accountRepository) error) error {
	tx, err := r.client.Tx(ctx)
	if errors.Is(err, dbent.ErrTxStarted) {
		return write(r)
	}
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	accounts := newAccountRepositoryWithSQL(client, client, nil)
	if err := write(accounts); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.syncSchedulerAccountSnapshots(ctx, ids)
	return nil
}

func (r *accountRepository) Create(ctx context.Context, a *service.Account) error {
	if a.IsAntigravitySubscriptionFallback() {
		if err := r.vault.ProtectAntigravityFallback(a); err != nil {
			return err
		}
	}
	if a == nil || a.ProxyID == nil || accountShouldClearProxy(a.Status, a.ApprovalStatus) {
		return r.create(ctx, a)
	}
	return r.writeProxyBinding(ctx, nil, func(accounts *accountRepository) error {
		if err := accounts.lockProxyBindings(ctx, *a.ProxyID, []*service.Account{a}, nil); err != nil {
			return err
		}
		return accounts.create(ctx, a)
	})
}

func (r *accountRepository) Update(ctx context.Context, a *service.Account) error {
	if a == nil || a.ProxyID == nil || accountShouldClearProxy(a.Status, a.ApprovalStatus) {
		return r.update(ctx, a)
	}
	return r.writeProxyBinding(ctx, []int64{a.ID}, func(accounts *accountRepository) error {
		current, err := accounts.client.Account.Query().Where(dbaccount.IDEQ(a.ID)).ForUpdate().
			Select(dbaccount.FieldProxyID, dbaccount.FieldPlatform).Only(ctx)
		if err != nil {
			return translatePersistenceError(err, service.ErrAccountNotFound, nil)
		}
		if current.ProxyID == nil || *current.ProxyID != *a.ProxyID || current.Platform != a.Platform || a.ProxyKeyReplaced {
			if err := accounts.lockProxyBindings(ctx, *a.ProxyID, []*service.Account{a}, nil); err != nil {
				return err
			}
		}
		return accounts.update(ctx, a)
	})
}

func (r *accountRepository) BulkUpdate(ctx context.Context, ids []int64, updates service.AccountBulkUpdate) (int64, error) {
	_, editKey := updates.Credentials["api_key"]
	if len(ids) == 0 || (updates.ProxyID == nil && !editKey) || (updates.ProxyID != nil && *updates.ProxyID <= 0) || (updates.Status != nil && *updates.Status == service.StatusDisabled) {
		return r.bulkUpdate(ctx, ids, updates)
	}
	var changed int64
	err := r.writeProxyBinding(ctx, ids, func(accounts *accountRepository) error {
		query := accounts.client.Account.Query().Where(dbaccount.IDIn(ids...), dbaccount.DeletedAtIsNil()).
			Order(dbent.Asc(dbaccount.FieldID)).ForUpdate()
		fields := []string{dbaccount.FieldID, dbaccount.FieldPlatform}
		if editKey {
			fields = append(fields, dbaccount.FieldType, dbaccount.FieldCredentials, dbaccount.FieldProxyID)
			query.WithProxy(func(p *dbent.ProxyQuery) { p.Select(dbproxy.FieldID, dbproxy.FieldName) })
		}
		rows, err := query.Select(fields...).All(ctx)
		if err != nil {
			return err
		}
		targets := make([]*service.Account, 0, len(rows))
		for _, row := range rows {
			// A credentials-only bulk edit must not silently give a new key the
			// old key's system IP. Moving to a different IP is checked below.
			if editKey && row.Type == service.AccountTypeAPIKey && row.Edges.Proxy != nil &&
				(updates.ProxyID == nil || *updates.ProxyID == row.Edges.Proxy.ID) && !service.IsSupplierScopedProxyName(row.Edges.Proxy.Name) {
				oldKey, _ := row.Credentials["api_key"].(string)
				newKey, _ := updates.Credentials["api_key"].(string)
				if strings.TrimSpace(oldKey) != strings.TrimSpace(newKey) {
					return service.ErrSupplySystemProxyFull
				}
			}
			targets = append(targets, &service.Account{ID: row.ID, Platform: row.Platform})
		}
		if updates.ProxyID != nil {
			if err := accounts.lockProxyBindings(ctx, *updates.ProxyID, targets, nil); err != nil {
				return err
			}
		}
		changed, err = accounts.bulkUpdate(ctx, ids, updates)
		return err
	})
	if err != nil {
		return 0, err
	}
	return changed, nil
}

// Check the final state while holding the same proxy row lock across admin
// writes, supplier submissions and renewals. A same-key renewal takes no slot.
func (r *accountRepository) lockProxyBindings(ctx context.Context, proxyID int64, targets []*service.Account, expected *service.Proxy) error {
	row, err := r.client.Proxy.Query().Where(dbproxy.IDEQ(proxyID), dbproxy.StatusEQ(service.StatusActive), dbproxy.DeletedAtIsNil()).ForUpdate().Only(ctx)
	if dbent.IsNotFound(err) {
		return service.ErrSupplySystemProxyFull
	}
	if err != nil {
		return err
	}
	p := proxyEntityToService(row)
	if expected != nil && (p.URL() != expected.URL() || p.Name != expected.Name) {
		return service.ErrSupplyReviewChanged
	}
	if service.IsSupplierScopedProxyName(p.Name) {
		return nil
	}

	bound, err := r.client.Account.Query().Where(dbaccount.ProxyIDEQ(proxyID), dbaccount.DeletedAtIsNil(),
		dbaccount.StatusNEQ(service.StatusDisabled), dbaccount.ApprovalStatusNotIn(service.AccountApprovalStatusReturned, service.AccountApprovalStatusRejected)).
		Select(dbaccount.FieldID, dbaccount.FieldPlatform).All(ctx)
	if err != nil {
		return err
	}
	owners := make(map[int64]string, len(bound))
	occupied := make(map[string]int)
	for _, a := range bound {
		vendor := service.ProxyVendor(a.Platform)
		owners[a.ID] = vendor
		occupied[vendor]++
	}
	uses := max(p.UsedAccountCount, int64(len(bound)))
	var additions []string
	for _, a := range targets {
		vendor := service.ProxyVendor(a.Platform)
		if previous, ok := owners[a.ID]; ok {
			if previous == vendor {
				if a.ProxyKeyReplaced {
					return service.ErrSupplySystemProxyFull
				}
				continue
			}
		}
		if vendor == "" || occupied[vendor] != 0 || uses >= service.MaxSystemProxyLifetimeUses {
			return service.ErrSupplySystemProxyFull
		}
		uses++
		occupied[vendor]++
		additions = append(additions, vendor)
	}
	if len(additions) == 0 {
		return nil
	}
	_, err = claimProxyVendors(ctx, r.sql, p.Host, additions)
	return err
}
