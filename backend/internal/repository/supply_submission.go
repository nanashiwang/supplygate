package repository

import (
	"context"
	"encoding/json"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	dbaccountgroup "github.com/Wei-Shaw/sub2api/ent/accountgroup"
	dbgroup "github.com/Wei-Shaw/sub2api/ent/group"
	dbproxy "github.com/Wei-Shaw/sub2api/ent/proxy"
	dbsupplier "github.com/Wei-Shaw/sub2api/ent/supplierprofile"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// A connection, its initial price and its routing scope must become visible
// together. Keep cache writes outside the transaction and outbox writes inside.
func (r *accountRepository) saveSupply(ctx context.Context, a *service.Account, previous string, save func(*accountRepository, *supplierRepository) error) error {
	if a == nil || a.SupplierID == nil || a.OwnerType != service.AccountOwnerTypeSupplier {
		return service.ErrSupplierAccountDenied
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	if a.ApprovalStatus != service.AccountApprovalStatusRejected {
		_, err := client.SupplierProfile.Query().Where(
			dbsupplier.IDEQ(*a.SupplierID),
			dbsupplier.Or(dbsupplier.StatusEQ(service.SupplierStatusApproved),
				dbsupplier.And(dbsupplier.StatusEQ(service.SupplierStatusPending), dbsupplier.AccountSubmissionEnabledEQ(true))),
		).ForShare().OnlyID(ctx)
		if dbent.IsNotFound(err) {
			return service.ErrSupplierAccountDenied
		}
		if err != nil {
			return err
		}
	}
	if a.ID != 0 {
		// Recheck ownership and state under lock, including the version read
		// by the reviewer. A concurrent withdrawal or resubmission wins.
		_, err := client.Account.Query().Where(
			dbaccount.IDEQ(a.ID), dbaccount.SupplierIDEQ(*a.SupplierID),
			dbaccount.OwnerTypeEQ(service.AccountOwnerTypeSupplier), dbaccount.DeletedAtIsNil(),
			dbaccount.ApprovalStatusEQ(previous), dbaccount.UpdatedAtEQ(a.UpdatedAt),
		).ForUpdate().OnlyID(ctx)
		if dbent.IsNotFound(err) {
			return service.ErrSupplyReviewChanged
		}
		if err != nil {
			return err
		}
	}
	accounts := newAccountRepositoryWithSQL(client, client, nil)
	if a.IsSupplyAntigravity() && a.ProxyID != nil {
		if err := accounts.lockAntigravitySupplyProxy(ctx, a); err != nil {
			return err
		}
	}
	if err := save(accounts, &supplierRepository{client: client, sql: client}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.syncSchedulerAccountSnapshot(ctx, a.ID)
	return nil
}

// Serialize competing supplier submissions on the selected proxy row until
// the account and its lifetime usage counter have both been written.
func (r *accountRepository) lockAntigravitySupplyProxy(ctx context.Context, a *service.Account) error {
	row, err := r.client.Proxy.Query().Where(dbproxy.IDEQ(*a.ProxyID), dbproxy.StatusEQ(service.StatusActive), dbproxy.DeletedAtIsNil()).ForUpdate().Only(ctx)
	if dbent.IsNotFound(err) {
		return service.ErrSupplyReviewChanged
	}
	if err != nil {
		return err
	}
	p := proxyEntityToService(row)
	if a.Proxy == nil || p.URL() != a.Proxy.URL() || p.Name != a.Proxy.Name {
		return service.ErrSupplyReviewChanged
	}
	if service.IsSupplierScopedProxyName(p.Name) {
		return nil
	}
	if a.ID != 0 && !a.ProxyKeyReplaced {
		oldID, err := queryAccountProxyID(ctx, r.sql, a.ID)
		if err != nil {
			return err
		}
		if oldID != nil && *oldID == p.ID {
			return nil
		}
	}
	count, err := r.client.Account.Query().Where(dbaccount.ProxyIDEQ(p.ID), dbaccount.DeletedAtIsNil()).Count(ctx)
	if err != nil {
		return err
	}
	if max(p.UsedAccountCount, int64(count)) >= service.MaxSystemProxyLifetimeUses {
		return service.ErrSupplySystemProxyFull
	}
	return nil
}

func (r *accountRepository) SubmitSupply(ctx context.Context, a *service.Account, pricing *service.SupplierAccountPricingRevision) error {
	return r.saveSupply(ctx, a, service.AccountApprovalStatusReturned, func(accounts *accountRepository, suppliers *supplierRepository) error {
		if pricing != nil && pricing.SupplierID != *a.SupplierID {
			return service.ErrSupplierAccountDenied
		}
		if a.ApprovalStatus != service.AccountApprovalStatusPending && a.ApprovalStatus != service.AccountApprovalStatusApproved {
			return service.ErrSupplierAccountDenied
		}
		if a.ApprovalStatus == service.AccountApprovalStatusPending && (a.Schedulable || len(a.GroupIDs) != 0) {
			return service.ErrSupplierAccountDenied
		}
		if a.ID == 0 {
			if err := accounts.Create(ctx, a); err != nil {
				return err
			}
		} else {
			if err := accounts.Update(ctx, a); err != nil {
				return err
			}
			if _, err := accounts.client.AccountGroup.Delete().Where(dbaccountgroup.AccountIDEQ(a.ID)).Exec(ctx); err != nil {
				return err
			}
			// A returned application may still have a pending quote. Preserve
			// its history and release the single pending slot for the new one.
			if _, err := accounts.sql.ExecContext(ctx, `UPDATE supplier_account_pricing_revisions
				SET status = $2, review_note = '已由重新提交的报价替代', updated_at = NOW()
				WHERE account_id = $1 AND status = $3`, a.ID, service.SupplierPricingRevisionStatusRejected, service.SupplierPricingRevisionStatusPending); err != nil {
				return err
			}
		}
		// 若直通调度池且带有目标统一分组，在事务内绑定分组并同步调度快照。
		if a.ApprovalStatus == service.AccountApprovalStatusApproved && len(a.GroupIDs) > 0 {
			for i, groupID := range a.GroupIDs {
				if groupID <= 0 {
					continue
				}
				if err := accounts.client.AccountGroup.Create().SetAccountID(a.ID).SetGroupID(groupID).SetPriority(i + 1).Exec(ctx); err != nil {
					return err
				}
			}
		}
		if pricing == nil {
			return nil
		}
		pricing.AccountID = a.ID
		return suppliers.CreatePricingRevision(ctx, pricing)
	})
}

// Read the current authorization and proxy together. The scheduler may still
// hold a snapshot from before a withdrawal or proxy change.
func (r *accountRepository) LoadSupplyOAuth(ctx context.Context, id int64) (*service.Account, error) {
	row, err := r.client.Account.Query().Where(
		dbaccount.IDEQ(id), dbaccount.DeletedAtIsNil(), dbaccount.OwnerTypeEQ(service.AccountOwnerTypeSupplier),
		dbaccount.PlatformIn(service.PlatformGemini, service.PlatformAntigravity), dbaccount.TypeEQ(service.AccountTypeOAuth),
		dbaccount.ApprovalStatusEQ(service.AccountApprovalStatusApproved),
	).WithProxy().Only(ctx)
	if err != nil {
		return nil, translatePersistenceError(err, service.ErrAccountNotFound, nil)
	}
	account := accountEntityToService(row)
	if row.Edges.Proxy != nil {
		account.Proxy = proxyEntityToService(row.Edges.Proxy)
	}
	account.AttachSupplyVault(r.vault)
	return account, nil
}

// Only replace the encrypted material read before contacting the provider.
// A withdrawal, expiry or another refresh makes the compare-and-swap fail.
func (r *accountRepository) RenewSupplyOAuth(ctx context.Context, id, supplierID int64, expected string, credentials map[string]any) error {
	if expected == "" || credentials["supply_authorization_v1"] == nil {
		return service.ErrSupplierAccountDenied
	}
	n, err := r.client.Account.Update().Where(
		dbaccount.IDEQ(id), dbaccount.SupplierIDEQ(supplierID), dbaccount.DeletedAtIsNil(),
		dbaccount.OwnerTypeEQ(service.AccountOwnerTypeSupplier), dbaccount.PlatformIn(service.PlatformGemini, service.PlatformAntigravity),
		dbaccount.TypeEQ(service.AccountTypeOAuth), dbaccount.ApprovalStatusEQ(service.AccountApprovalStatusApproved),
		dbaccount.StatusEQ(service.StatusActive), dbaccount.SchedulableEQ(true),
		dbaccount.Or(dbaccount.ExpiresAtIsNil(), dbaccount.ExpiresAtGT(time.Now())),
		func(sel *entsql.Selector) {
			sel.Where(sqljson.ValueEQ(dbaccount.FieldCredentials, expected, sqljson.Path("supply_authorization_v1")))
		},
	).SetCredentials(credentials).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return service.ErrSupplyReviewChanged
	}
	r.syncSchedulerAccountSnapshot(ctx, id)
	return nil
}

// ChangeSupplyPool receives unique IDs ordered by the service. Locking in that
// order prevents overlapping batches from locking accounts in opposite orders.
func (r *accountRepository) ChangeSupplyPool(ctx context.Context, changes []*service.Account) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	accounts := newAccountRepositoryWithSQL(client, client, nil)
	for _, a := range changes {
		if a == nil || a.SupplierID == nil {
			return service.ErrSupplierAccountDenied
		}
		current, err := client.Account.Query().Where(
			dbaccount.IDEQ(a.ID), dbaccount.OwnerTypeEQ(service.AccountOwnerTypeSupplier),
			dbaccount.SupplierIDEQ(*a.SupplierID), dbaccount.DeletedAtIsNil(),
			dbaccount.ApprovalStatusEQ(service.AccountApprovalStatusApproved),
			dbaccount.UpdatedAtEQ(a.UpdatedAt),
		).ForUpdate().Only(ctx)
		if dbent.IsNotFound(err) {
			return service.ErrSupplyReviewChanged
		}
		if err != nil {
			return err
		}
		before, err := accounts.loadAccountGroupIDs(ctx, a.ID)
		if err != nil {
			return err
		}
		update := client.Account.UpdateOneID(a.ID).SetSchedulable(a.Schedulable)
		if a.Schedulable {
			if (current.Type != service.AccountTypeAPIKey && !accountEntityToService(current).IsSupplyOAuth()) || current.Status != service.StatusActive ||
				(current.ExpiresAt != nil && !current.ExpiresAt.After(time.Now())) {
				return service.ErrSupplyReviewChanged
			}
			groups, err := client.Group.Query().Where(dbgroup.IDIn(a.GroupIDs...), dbgroup.DeletedAtIsNil(),
				dbgroup.PlatformEQ(current.Platform), dbgroup.StatusEQ(service.StatusActive)).ForShare().IDs(ctx)
			if err != nil {
				return err
			}
			if len(groups) == 0 || len(groups) != len(a.GroupIDs) {
				return service.ErrSupplierDefaultGroupMissing
			}
			if _, err := client.AccountGroup.Delete().Where(dbaccountgroup.AccountIDEQ(a.ID)).Exec(ctx); err != nil {
				return err
			}
			for i, id := range a.GroupIDs {
				if err := client.AccountGroup.Create().SetAccountID(a.ID).SetGroupID(id).SetPriority(i + 1).Exec(ctx); err != nil {
					return err
				}
			}
			update.SetPriority(a.Priority).SetNillableRateMultiplier(a.RateMultiplier).SetNillableApprovedBy(a.ApprovedBy)
		}
		if err := update.Exec(ctx); err != nil {
			return err
		}
		if err := enqueueSchedulerOutbox(ctx, client, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, buildSchedulerGroupPayload(append(before, a.GroupIDs...))); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, a := range changes {
		r.syncSchedulerAccountSnapshot(ctx, a.ID)
	}
	return nil
}

// RenewSupplyAPI changes only the fields covered by the owner's new consent.
// A renewal can park a conditional offer but never start dispatch, change a
// group or override the operator's priority, multiplier or cooldown.
func (r *accountRepository) RenewSupplyAPI(ctx context.Context, a *service.Account) error {
	return r.saveSupply(ctx, a, service.AccountApprovalStatusApproved, func(accounts *accountRepository, _ *supplierRepository) error {
		project := a.IsSupplyOAuth() && a.SupplyMode() == service.SupplyModeSubscription
		if (a.Type != service.AccountTypeAPIKey && !project) || a.SupplierTestedAt == nil || (a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now())) {
			return service.ErrSupplyReviewChanged
		}
		oldProxyID, err := queryAccountProxyID(ctx, accounts.sql, a.ID)
		if err != nil {
			return err
		}
		update := accounts.client.Account.UpdateOneID(a.ID).Where(dbaccount.TypeEQ(a.Type), dbaccount.PlatformEQ(a.Platform)).
			SetCredentials(a.Credentials).SetSupportedModels(a.SupportedModels).SetSupplierTestedModels(a.SupplierTestedModels).
			SetSupplierTestedAt(*a.SupplierTestedAt).SetAutoPauseOnExpired(true)
		if a.ProxyID != nil {
			update.SetProxyID(*a.ProxyID)
		} else {
			update.ClearProxyID()
		}
		if a.SupplyMode() != "" && !a.Schedulable {
			update.SetSchedulable(false)
		}
		if a.ExpiresAt != nil {
			update.SetExpiresAt(*a.ExpiresAt)
		}
		if err := update.Exec(ctx); err != nil {
			return err
		}
		if a.ProxyID != nil && *a.ProxyID > 0 && (oldProxyID == nil || *oldProxyID != *a.ProxyID || a.ProxyKeyReplaced) {
			if err := recordProxyBindingUsage(ctx, accounts.sql, *a.ProxyID, 1); err != nil {
				return err
			}
		}
		if oldProxyID != nil && *oldProxyID > 0 && (a.ProxyID == nil || *oldProxyID != *a.ProxyID) {
			if err := retireExhaustedSystemProxyIfIdle(ctx, accounts.sql, *oldProxyID); err != nil {
				return err
			}
		}
		patch := map[string]any{"supply_authorized_at": a.Extra["supply_authorized_at"]}
		if mode, ok := a.Extra["supply_proxy_mode"].(string); ok && mode != "" {
			patch["supply_proxy_mode"] = mode
		}
		if info, ok := a.Extra["supply_proxy"]; ok && info != nil {
			patch["supply_proxy"] = info
			patchJSON, err := json.Marshal(patch)
			if err != nil {
				return err
			}
			if _, err := accounts.sql.ExecContext(ctx, "UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb) || $2::jsonb WHERE id=$1", a.ID, string(patchJSON)); err != nil {
				return err
			}
		} else {
			patchJSON, err := json.Marshal(patch)
			if err != nil {
				return err
			}
			if _, err := accounts.sql.ExecContext(ctx, "UPDATE accounts SET extra=(COALESCE(extra,'{}'::jsonb) - 'supply_proxy') || $2::jsonb WHERE id=$1", a.ID, string(patchJSON)); err != nil {
				return err
			}
		}
		return enqueueSchedulerOutbox(ctx, accounts.sql, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, buildSchedulerGroupPayload(a.GroupIDs))
	})
}
