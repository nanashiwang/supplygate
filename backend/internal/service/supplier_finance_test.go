package service

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

type financeRepoStub struct {
	SupplierRepository
	profile       *SupplierProfile
	raw           *SupplierFinanceRawData
	passwordHash  string
	createdW      *SupplierWithdrawal
	createErr     error
	transferInput AdminBalanceTransferInput
}

func (r *financeRepoStub) GetProfileByUserID(_ context.Context, userID int64) (*SupplierProfile, error) {
	if r.profile == nil || r.profile.UserID != userID {
		return nil, ErrSupplierProfileNotFound
	}
	cp := *r.profile
	return &cp, nil
}

func (r *financeRepoStub) GetSupplierFinanceRawData(_ context.Context, _ int64) (*SupplierFinanceRawData, error) {
	return r.raw, nil
}

func (r *financeRepoStub) GetSupplierPayoutPasswordHash(_ context.Context, _ int64) (string, error) {
	return r.passwordHash, nil
}

func (r *financeRepoStub) SetSupplierPayoutPasswordHash(_ context.Context, _ int64, hash string) error {
	r.passwordHash = hash
	return nil
}

func (r *financeRepoStub) CreateSupplierWithdrawal(_ context.Context, _ int64, w *SupplierWithdrawal, _ float64) (*SupplierWithdrawal, error) {
	if r.createErr != nil {
		return nil, r.createErr
	}
	cp := *w
	cp.ID = 99
	r.createdW = &cp
	return &cp, nil
}

func (r *financeRepoStub) CreateSupplierBalanceTransfer(_ context.Context, in AdminBalanceTransferInput, _ int64) ([]SupplierBalanceTransfer, error) {
	r.transferInput = in
	return []SupplierBalanceTransfer{{ID: 1, Amount: in.Amount, Kind: in.Kind, Note: in.Note}}, nil
}

func TestFloorToCentAndFinanceOverviewBalance(t *testing.T) {
	require.Equal(t, 0.0, FloorToCent(-5.2))
	require.Equal(t, 0.0, FloorToCent(0))
	require.Equal(t, 12.34, FloorToCent(12.349))
	require.Equal(t, 10.10, FloorToCent(10.10))

	loc := timezone.Location()
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, loc)
	todayMorning := time.Date(2026, 12, 23, 9, 0, 0, 0, loc)
	yesterday := time.Date(2026, 12, 22, 18, 0, 0, 0, loc)

	raw := &SupplierFinanceRawData{
		HasPayoutPassword: true,
		Statements: []SupplierSettlementStatement{
			{ID: 1, Status: SupplierSettlementStatusConfirmed, PayableAmount: 485.74},
			{ID: 2, Status: SupplierSettlementStatusPaid, PayableAmount: 100.00, Payment: &SupplierSettlementPayment{PaidAmount: 100.00}},
		},
		RealtimeDays: []SupplierRealtimeSettlementDay{
			{Date: "2026-12-23", OfficialCost: 50, AccruedAmount: 25.129, Status: "accrued"},
		},
		Transfers: []SupplierBalanceTransfer{
			{ID: 1, Amount: 60.43, Kind: BalanceTransferKindTransfer},
		},
		Withdrawals: []SupplierWithdrawal{
			{ID: 10, Amount: 400.00, Status: WithdrawalStatusPaid, CreatedAt: yesterday},
			// Paid today deducts balance, and does NOT block additional requests on the same day.
			{ID: 14, Amount: 20.00, Status: WithdrawalStatusPaid, CreatedAt: todayMorning},
			// Rejected today does NOT deduct balance.
			{ID: 11, Amount: 50.00, Status: WithdrawalStatusRejected, CreatedAt: todayMorning},
			// Cancelled today does NOT deduct balance.
			{ID: 12, Amount: 20.00, Status: WithdrawalStatusCancelled, CreatedAt: todayMorning},
		},
	}

	ov := computeFinanceOverview(raw, now)
	// Raw = (485.74 + 100) + 25.129 + 60.43 - (400 + 20 + 100) = 151.299
	require.InDelta(t, 151.299, ov.RawBalance, 1e-9)
	require.Equal(t, 151.29, ov.WithdrawableBalance)
	require.False(t, ov.HasPendingWithdrawal)
	require.False(t, ov.TodayWithdrawalUsed)
	require.True(t, ov.HasPayoutPassword)

	// Adding a pending withdrawal today deducts balance and marks pending (still no daily limit).
	raw.Withdrawals = append(raw.Withdrawals, SupplierWithdrawal{
		ID: 13, Amount: 51.29, Status: WithdrawalStatusPending, CreatedAt: todayMorning,
	})
	ov2 := computeFinanceOverview(raw, now)
	require.InDelta(t, 100.009, ov2.RawBalance, 1e-9)
	require.Equal(t, 100.00, ov2.WithdrawableBalance)
	require.True(t, ov2.HasPendingWithdrawal)
	require.False(t, ov2.TodayWithdrawalUsed)
	require.Equal(t, 51.29, ov2.PendingWithdrawalUSD)
}

func TestBalanceLedgerReconciliationMatchesOverview(t *testing.T) {
	loc := timezone.Location()
	t1 := time.Date(2026, 12, 16, 20, 11, 0, 0, loc)
	t2 := time.Date(2026, 12, 16, 20, 30, 0, 0, loc)
	t3 := time.Date(2026, 12, 17, 5, 22, 0, 0, loc)
	t4 := time.Date(2026, 12, 17, 14, 17, 0, 0, loc)
	t5 := time.Date(2026, 12, 17, 15, 0, 0, 0, loc)
	t6 := time.Date(2026, 12, 17, 16, 0, 0, 0, loc)

	raw := &SupplierFinanceRawData{
		DailyUsages: []SupplierDailyUsageBucket{
			{Day: "2026-12-16", LastAt: t1, OfficialCost: 1000, SettledAmount: 707.59, RequestCount: 120},
		},
		Statements: []SupplierSettlementStatement{
			{
				ID: 6069, Status: SupplierSettlementStatusConfirmed,
				PeriodStart: time.Date(2026, 12, 16, 0, 0, 0, 0, loc),
				PeriodEnd:   time.Date(2026, 12, 17, 0, 0, 0, 0, loc),
				UsageAmount: 707.59, AdjustmentAmount: 10.00, AdjustmentReason: "补差调整",
				PayableAmount: 717.59, ConfirmedAt: &t3,
			},
		},
		StatementCovered: map[int64]float64{6069: 707.59},
		Transfers: []SupplierBalanceTransfer{
			{
				ID: 1, Amount: 60.43, Kind: BalanceTransferKindTransfer, Note: "奖励划转", CreatedAt: t4,
				Counterparty: &SupplierProfile{ID: 99, User: &User{LoginName: "alice"}},
			},
		},
		Withdrawals: []SupplierWithdrawal{
			{ID: 2655, Amount: 707.59, Status: WithdrawalStatusPaid, CreatedAt: t2},
			{ID: 2700, Amount: 50.00, Status: WithdrawalStatusRejected, RejectReason: "地址有误", CreatedAt: t5, ReviewedAt: &t6},
		},
	}

	events := buildBalanceLedgerEvents(raw, loc)
	require.Len(t, events, 6)

	// Final running balance must match overview raw balance: 717.59 + 60.43 - 707.59 = 70.43
	ov := computeFinanceOverview(raw, t6)
	last := events[len(events)-1]
	require.InDelta(t, ov.RawBalance, last.BalanceAfter, 1e-9)
	require.InDelta(t, 70.43, last.BalanceAfter, 1e-9)

	// Paginate over Dec 17 only: opening balance = balance after Dec 16 events (707.59 - 707.59 = 0.00)
	start := time.Date(2026, 12, 17, 0, 0, 0, 0, loc)
	end := time.Date(2026, 12, 17, 0, 0, 0, 0, loc)
	res := paginateBalanceLedger(events, start, end, "", pagination.PaginationParams{Page: 1, PageSize: 20})
	require.InDelta(t, 0.0, res.Summary.OpeningBalance, 1e-9)
	require.InDelta(t, 10.0, res.Summary.SettlementTotal, 1e-9)
	require.InDelta(t, 60.43, res.Summary.TransferTotal, 1e-9)
	require.InDelta(t, 0.0, res.Summary.WithdrawalTotal, 1e-9) // -50 + 50 refund = 0
	require.InDelta(t, 70.43, res.Summary.ClosingBalance, 1e-9)
	require.Equal(t, int64(4), res.Total)
	// Confirm newest first ordering
	require.Equal(t, "withdraw_rejected", res.Items[0].Subtype)
	// Reconciliation identity always holds
	reconciled := res.Summary.OpeningBalance + res.Summary.SettlementTotal + res.Summary.TransferTotal + res.Summary.WithdrawalTotal
	require.Less(t, math.Abs(reconciled-res.Summary.ClosingBalance), 1e-9)
}

func TestCreateMyWithdrawalValidationAndPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("pay123456"), bcrypt.MinCost)
	require.NoError(t, err)
	repo := &financeRepoStub{
		profile:      &SupplierProfile{ID: 7, UserID: 42},
		passwordHash: string(hash),
	}
	svc := NewSupplierService(repo, nil, nil, nil, nil, nil)
	ctx := context.Background()

	// Below min amount
	_, err = svc.CreateMyWithdrawal(ctx, 42, SupplierWithdrawalCreateInput{
		Amount: 9.99, PayeeMethod: WithdrawalMethodBinanceUID, PayeeAccount: "12345678", ConfirmPayeeAccount: "12345678", PayoutPassword: "pay123456",
	})
	require.ErrorIs(t, err, ErrSupplierWithdrawalBelowMin)

	// More than 2 decimal places
	_, err = svc.CreateMyWithdrawal(ctx, 42, SupplierWithdrawalCreateInput{
		Amount: 10.123, PayeeMethod: WithdrawalMethodBinanceUID, PayeeAccount: "12345678", ConfirmPayeeAccount: "12345678", PayoutPassword: "pay123456",
	})
	require.Error(t, err)

	// Invalid TRC20 address
	_, err = svc.CreateMyWithdrawal(ctx, 42, SupplierWithdrawalCreateInput{
		Amount: 20, PayeeMethod: WithdrawalMethodUSDTTRC20, PayeeAccount: "0x1234", ConfirmPayeeAccount: "0x1234", PayoutPassword: "pay123456",
	})
	require.Error(t, err)

	// Mismatched confirmation address
	_, err = svc.CreateMyWithdrawal(ctx, 42, SupplierWithdrawalCreateInput{
		Amount: 20, PayeeMethod: WithdrawalMethodBinanceUID, PayeeAccount: "12345678", ConfirmPayeeAccount: "87654321", PayoutPassword: "pay123456",
	})
	require.ErrorIs(t, err, ErrSupplierWithdrawalAccountMismatch)

	// Wrong payout password
	_, err = svc.CreateMyWithdrawal(ctx, 42, SupplierWithdrawalCreateInput{
		Amount: 20, PayeeMethod: WithdrawalMethodBinanceUID, PayeeAccount: "12345678", ConfirmPayeeAccount: "12345678", PayoutPassword: "wrongpassword",
	})
	require.ErrorIs(t, err, ErrSupplierPayoutPasswordInvalid)

	// Valid submission
	w, err := svc.CreateMyWithdrawal(ctx, 42, SupplierWithdrawalCreateInput{
		Amount: 25.50, PayeeMethod: WithdrawalMethodBinanceUID, PayeeAccount: "1248778657", ConfirmPayeeAccount: "1248778657", PayeeNickname: "alice", PayoutPassword: "pay123456",
	})
	require.NoError(t, err)
	require.Equal(t, int64(99), w.ID)
	require.Equal(t, 25.50, w.Amount)
	require.Equal(t, "alice", w.PayeeNickname)

	// Unset payout password rejected
	repo.passwordHash = ""
	_, err = svc.CreateMyWithdrawal(ctx, 42, SupplierWithdrawalCreateInput{
		Amount: 25.50, PayeeMethod: WithdrawalMethodBinanceUID, PayeeAccount: "1248778657", ConfirmPayeeAccount: "1248778657", PayoutPassword: "pay123456",
	})
	require.ErrorIs(t, err, ErrSupplierPayoutPasswordNotSet)
}

func TestAdminCreateBalanceTransferValidation(t *testing.T) {
	repo := &financeRepoStub{}
	svc := NewSupplierService(repo, nil, nil, nil, nil, nil)
	ctx := context.Background()

	// Self transfer rejected
	_, err := svc.AdminCreateBalanceTransfer(ctx, AdminBalanceTransferInput{
		Kind: BalanceTransferKindTransfer, FromSupplierID: 5, ToSupplierID: 5, Amount: 10, Note: "test",
	}, 1)
	require.ErrorIs(t, err, ErrSupplierTransferInvalid)

	// Empty note rejected
	_, err = svc.AdminCreateBalanceTransfer(ctx, AdminBalanceTransferInput{
		Kind: BalanceTransferKindAdjustment, SupplierID: 5, Amount: 10, Note: "   ",
	}, 1)
	require.Error(t, err)

	// Valid adjustment (negative allowed)
	rows, err := svc.AdminCreateBalanceTransfer(ctx, AdminBalanceTransferInput{
		Kind: BalanceTransferKindAdjustment, SupplierID: 5, Amount: -12.50, Note: "冲正调整",
	}, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, -12.50, repo.transferInput.Amount)
}
