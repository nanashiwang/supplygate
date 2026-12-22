package repository

import (
	"context"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	dbaccountgroup "github.com/Wei-Shaw/sub2api/ent/accountgroup"
	dbgroup "github.com/Wei-Shaw/sub2api/ent/group"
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
	if err := save(accounts, &supplierRepository{client: client, sql: client}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.syncSchedulerAccountSnapshot(ctx, a.ID)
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

func (r *accountRepository) ReviewSupply(ctx context.Context, a *service.Account, pricingID int64) error {
	return r.saveSupply(ctx, a, service.AccountApprovalStatusPending, func(accounts *accountRepository, suppliers *supplierRepository) error {
		if a.ID == 0 || a.ApprovedBy == nil || a.ApprovedAt == nil {
			return service.ErrSupplyReviewChanged
		}
		var effectiveAt *time.Time
		status := service.SupplierPricingRevisionStatusRejected
		switch a.ApprovalStatus {
		case service.AccountApprovalStatusApproved:
			if pricingID <= 0 || len(a.GroupIDs) == 0 || (a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now())) {
				return service.ErrSupplyReviewChanged
			}
			uniqueGroupIDs := make([]int64, 0, len(a.GroupIDs))
			seenGroups := make(map[int64]struct{}, len(a.GroupIDs))
			for _, gid := range a.GroupIDs {
				if gid <= 0 {
					return service.ErrSupplyReviewChanged
				}
				if _, ok := seenGroups[gid]; ok {
					continue
				}
				seenGroups[gid] = struct{}{}
				uniqueGroupIDs = append(uniqueGroupIDs, gid)
			}
			validGroupIDs, err := accounts.client.Group.Query().Where(
				dbgroup.IDIn(uniqueGroupIDs...),
				dbgroup.PlatformEQ(a.Platform),
				dbgroup.StatusEQ(service.StatusActive),
				dbgroup.DeletedAtIsNil(),
			).ForShare().IDs(ctx)
			if err != nil {
				return err
			}
			if len(validGroupIDs) != len(uniqueGroupIDs) {
				return service.ErrSupplierDefaultGroupMissing
			}
			if _, err := accounts.client.AccountGroup.Delete().Where(dbaccountgroup.AccountIDEQ(a.ID)).Exec(ctx); err != nil {
				return err
			}
			for _, groupID := range uniqueGroupIDs {
				if err := accounts.client.AccountGroup.Create().SetAccountID(a.ID).SetGroupID(groupID).SetPriority(1).Exec(ctx); err != nil {
					return err
				}
			}
			a.GroupIDs = uniqueGroupIDs
			status = service.SupplierPricingRevisionStatusApproved
			effectiveAt = a.ApprovedAt
		case service.AccountApprovalStatusRejected:
			a.Schedulable = false
		default:
			return service.ErrSupplyReviewChanged
		}
		if err := accounts.Update(ctx, a); err != nil {
			return err
		}
		if pricingID == 0 {
			return nil // Legacy application without a quote can only be rejected.
		}
		revision, err := suppliers.ReviewPricingRevision(ctx, pricingID, status, *a.ApprovedBy, a.RejectReason, effectiveAt)
		if err != nil {
			return err
		}
		if revision.AccountID != a.ID || revision.SupplierID != *a.SupplierID || revision.RevisionKind != service.SupplierPricingRevisionKindInitial {
			return service.ErrSupplyReviewChanged
		}
		return nil
	})
}

// LoadSupplyOAuth intentionally skips group and proxy lookups. The scheduler
// may still hold an encrypted snapshot of a since-withdrawn authorization.
func (r *accountRepository) LoadSupplyOAuth(ctx context.Context, id int64) (*service.Account, error) {
	row, err := r.client.Account.Query().Where(
		dbaccount.IDEQ(id), dbaccount.DeletedAtIsNil(), dbaccount.OwnerTypeEQ(service.AccountOwnerTypeSupplier),
		dbaccount.PlatformEQ(service.PlatformGemini), dbaccount.TypeEQ(service.AccountTypeOAuth),
		dbaccount.ApprovalStatusEQ(service.AccountApprovalStatusApproved),
	).Only(ctx)
	if err != nil {
		return nil, translatePersistenceError(err, service.ErrAccountNotFound, nil)
	}
	account := accountEntityToService(row)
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
		dbaccount.OwnerTypeEQ(service.AccountOwnerTypeSupplier), dbaccount.PlatformEQ(service.PlatformGemini),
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
			if (current.Type != service.AccountTypeAPIKey && !accountEntityToService(current).IsSupplyProject()) || current.Status != service.StatusActive ||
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
		project := a.IsSupplyProject() && a.SupplyMode() == service.SupplyModeSubscription
		if (a.Type != service.AccountTypeAPIKey && !project) || a.SupplierTestedAt == nil || (a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now())) {
			return service.ErrSupplyReviewChanged
		}
		update := accounts.client.Account.UpdateOneID(a.ID).Where(dbaccount.TypeEQ(a.Type), dbaccount.PlatformEQ(a.Platform)).
			SetCredentials(a.Credentials).SetSupportedModels(a.SupportedModels).SetSupplierTestedModels(a.SupplierTestedModels).
			SetSupplierTestedAt(*a.SupplierTestedAt).SetAutoPauseOnExpired(true)
		if a.SupplyMode() != "" && !a.Schedulable {
			update.SetSchedulable(false)
		}
		if a.ExpiresAt != nil {
			update.SetExpiresAt(*a.ExpiresAt)
		}
		if err := update.Exec(ctx); err != nil {
			return err
		}
		if _, err := accounts.sql.ExecContext(ctx, "UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb) || jsonb_build_object('supply_authorized_at',$2::text) WHERE id=$1", a.ID, a.Extra["supply_authorized_at"]); err != nil {
			return err
		}
		return enqueueSchedulerOutbox(ctx, accounts.sql, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, buildSchedulerGroupPayload(a.GroupIDs))
	})
}
