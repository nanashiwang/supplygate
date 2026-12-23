package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"golang.org/x/crypto/bcrypt"
)

const (
	MinSupplierWithdrawalUSD = 10.00

	WithdrawalMethodUSDTTRC20  = "usdt_trc20"
	WithdrawalMethodUSDTBEP20  = "usdt_bep20"
	WithdrawalMethodUSDTERC20  = "usdt_erc20"
	WithdrawalMethodBinanceUID = "binance_uid"
	WithdrawalMethodOKXUID     = "okx_uid"

	WithdrawalStatusPending   = "pending"
	WithdrawalStatusPaid      = "paid"
	WithdrawalStatusRejected  = "rejected"
	WithdrawalStatusCancelled = "cancelled"

	BalanceTransferKindTransfer   = "transfer"
	BalanceTransferKindAdjustment = "adjustment"

	LedgerTypeSettlement = "settlement"
	LedgerTypeWithdrawal = "withdrawal"
	LedgerTypeTransfer   = "transfer"
)

var (
	ErrSupplierWithdrawalNotFound        = infraerrors.NotFound("SUPPLIER_WITHDRAWAL_NOT_FOUND", "提现记录不存在")
	ErrSupplierWithdrawalInvalid         = infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_INVALID", "请检查提现金额和收款信息")
	ErrSupplierWithdrawalBelowMin        = infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_BELOW_MIN", "单笔提现金额最少 $10.00")
	ErrSupplierWithdrawalInsufficient    = infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_INSUFFICIENT_BALANCE", "可提现余额不足")
	ErrSupplierWithdrawalPendingExists   = infraerrors.Conflict("SUPPLIER_WITHDRAWAL_PENDING_EXISTS", "同一时间只能有一笔待审核的提现，请等待处理或撤销后再试")
	ErrSupplierWithdrawalDailyLimit      = infraerrors.Conflict("SUPPLIER_WITHDRAWAL_DAILY_LIMIT", "每天仅可申请一次提现（按北京时间 0 点重置），撤销或驳回不计次数")
	ErrSupplierWithdrawalAccountMismatch = infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_ACCOUNT_MISMATCH", "两次填写的钱包地址或 UID 不一致")
	ErrSupplierPayoutPasswordNotSet      = infraerrors.BadRequest("SUPPLIER_PAYOUT_PASSWORD_NOT_SET", "请先设置提现密码后再申请提现")
	ErrSupplierPayoutPasswordInvalid     = infraerrors.BadRequest("SUPPLIER_PAYOUT_PASSWORD_INVALID", "提现密码错误")
	ErrSupplierWithdrawalLocked          = infraerrors.Conflict("SUPPLIER_WITHDRAWAL_LOCKED", "该提现记录当前状态不可操作")
	ErrSupplierTransferInvalid           = infraerrors.BadRequest("SUPPLIER_TRANSFER_INVALID", "请检查划转对象、金额和备注")
)

var (
	trc20AddressPattern = regexp.MustCompile(`^T[1-9A-HJ-NP-Za-km-z]{33}$`)
	evmAddressPattern   = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
	exchangeUIDPattern  = regexp.MustCompile(`^[0-9A-Za-z_-]{4,40}$`)
)

type SupplierRealtimeSettlementDay struct {
	Date          string  `json:"date"`
	OfficialCost  float64 `json:"official_cost"`
	AccruedAmount float64 `json:"accrued_amount"`
	RequestCount  int64   `json:"request_count"`
	TotalTokens   int64   `json:"total_tokens"`
	Status        string  `json:"status"` // "accrued" | "draft_pending"
}

type SupplierFinanceOverview struct {
	Timezone             string                          `json:"timezone"`
	UpdatedAt            time.Time                       `json:"updated_at"`
	RawBalance           float64                         `json:"raw_balance"`
	WithdrawableBalance  float64                         `json:"withdrawable_balance"`
	ConfirmedTotal       float64                         `json:"confirmed_total"`
	RealtimeTotal        float64                         `json:"realtime_total"`
	TransferTotal        float64                         `json:"transfer_total"`
	WithdrawnTotal       float64                         `json:"withdrawn_total"`
	PendingWithdrawalUSD float64                         `json:"pending_withdrawal_usd"`
	HasPendingWithdrawal bool                            `json:"has_pending_withdrawal"`
	TodayWithdrawalUsed  bool                            `json:"today_withdrawal_used"`
	HasPayoutPassword    bool                            `json:"has_payout_password"`
	MinWithdrawalUSD     float64                         `json:"min_withdrawal_usd"`
	RealtimeDays         []SupplierRealtimeSettlementDay `json:"realtime_days"`
}

type SupplierPeriodAccountItem struct {
	AccountID     int64    `json:"account_id"`
	AccountName   string   `json:"account_name"`
	Platform      string   `json:"platform"`
	SupplyMode    string   `json:"supply_mode"`
	Channel       string   `json:"channel"`
	RequestCount  int64    `json:"request_count"`
	TotalTokens   int64    `json:"total_tokens"`
	OfficialCost  float64  `json:"official_cost"`
	SettledAmount float64  `json:"settled_amount"`
	EffectiveRate *float64 `json:"effective_rate,omitempty"`
	Withdrawn     bool     `json:"withdrawn"`
}

type SupplierWithdrawal struct {
	ID            int64            `json:"id"`
	SupplierID    int64            `json:"supplier_id"`
	Amount        float64          `json:"amount"`
	PayeeMethod   string           `json:"payee_method"`
	PayeeAccount  string           `json:"payee_account"`
	PayeeNickname string           `json:"payee_nickname"`
	Status        string           `json:"status"`
	TransferProof string           `json:"transfer_proof"`
	RejectReason  string           `json:"reject_reason"`
	AdminNote     string           `json:"admin_note,omitempty"`
	ReviewedBy    *int64           `json:"reviewed_by,omitempty"`
	ReviewedAt    *time.Time       `json:"reviewed_at,omitempty"`
	PaidAt        *time.Time       `json:"paid_at,omitempty"`
	CancelledAt   *time.Time       `json:"cancelled_at,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
	Supplier      *SupplierProfile `json:"supplier,omitempty"`
}

type SupplierWithdrawalCreateInput struct {
	Amount              float64 `json:"amount"`
	PayeeMethod         string  `json:"payee_method"`
	PayeeAccount        string  `json:"payee_account"`
	ConfirmPayeeAccount string  `json:"confirm_payee_account"`
	PayeeNickname       string  `json:"payee_nickname"`
	PayoutPassword      string  `json:"payout_password"`
}

type SupplierWithdrawalListFilters struct {
	SupplierID int64
	Status     string
}

type AdminWithdrawalPayInput struct {
	TransferProof string     `json:"transfer_proof"`
	PaidAt        *time.Time `json:"paid_at"`
	AdminNote     string     `json:"admin_note"`
}

type AdminWithdrawalRejectInput struct {
	RejectReason string `json:"reject_reason"`
}

type SupplierPayoutPasswordInput struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
	ConfirmPassword string `json:"confirm_password"`
}

type SupplierBalanceTransfer struct {
	ID                     int64            `json:"id"`
	SupplierID             int64            `json:"supplier_id"`
	CounterpartySupplierID *int64           `json:"counterparty_supplier_id,omitempty"`
	TransferGroupID        string           `json:"transfer_group_id,omitempty"`
	Amount                 float64          `json:"amount"`
	Kind                   string           `json:"kind"`
	Note                   string           `json:"note"`
	CreatedBy              int64            `json:"created_by"`
	CreatedAt              time.Time        `json:"created_at"`
	Supplier               *SupplierProfile `json:"supplier,omitempty"`
	Counterparty           *SupplierProfile `json:"counterparty,omitempty"`
}

type AdminBalanceTransferInput struct {
	Kind           string  `json:"kind"` // "transfer" | "adjustment"
	FromSupplierID int64   `json:"from_supplier_id"`
	ToSupplierID   int64   `json:"to_supplier_id"`
	SupplierID     int64   `json:"supplier_id"`
	Amount         float64 `json:"amount"`
	Note           string  `json:"note"`
}

type SupplierBalanceTransferListFilters struct {
	SupplierID int64
	Kind       string
}

type SupplierDailyUsageBucket struct {
	Day           string
	LastAt        time.Time
	OfficialCost  float64
	SettledAmount float64
	RequestCount  int64
	TotalTokens   int64
}

type SupplierFinanceRawData struct {
	HasPayoutPassword bool
	DailyUsages       []SupplierDailyUsageBucket
	RealtimeDays      []SupplierRealtimeSettlementDay
	Statements        []SupplierSettlementStatement
	StatementCovered  map[int64]float64 // usage_logs settled sum inside each confirmed/paid statement period
	Withdrawals       []SupplierWithdrawal
	Transfers         []SupplierBalanceTransfer
}

type SupplierBalanceLedgerEntry struct {
	ID           string    `json:"id"`
	OccurredAt   time.Time `json:"occurred_at"`
	Type         string    `json:"type"`
	Subtype      string    `json:"subtype"`
	Delta        float64   `json:"delta"`
	BalanceAfter float64   `json:"balance_after"`
	Title        string    `json:"title"`
	Subtitle     string    `json:"subtitle"`
	RefID        int64     `json:"ref_id,omitempty"`
	RefStatus    string    `json:"ref_status,omitempty"`
	RefDate      string    `json:"ref_date,omitempty"`
	RefPeriod    string    `json:"ref_period,omitempty"`
	RefTotal     float64   `json:"ref_total,omitempty"`
	RefPreBooked float64   `json:"ref_pre_booked,omitempty"`
	Counterparty string    `json:"counterparty,omitempty"`
}

type SupplierBalanceLedgerSummary struct {
	StartDate       string  `json:"start_date"`
	EndDate         string  `json:"end_date"`
	OpeningBalance  float64 `json:"opening_balance"`
	SettlementTotal float64 `json:"settlement_total"`
	TransferTotal   float64 `json:"transfer_total"`
	WithdrawalTotal float64 `json:"withdrawal_total"`
	ClosingBalance  float64 `json:"closing_balance"`
}

type SupplierBalanceLedgerFilter struct {
	Type      string
	StartDate string
	EndDate   string
}

type SupplierBalanceLedgerResponse struct {
	Summary  SupplierBalanceLedgerSummary `json:"summary"`
	Items    []SupplierBalanceLedgerEntry `json:"items"`
	Total    int64                        `json:"total"`
	Page     int                          `json:"page"`
	PageSize int                          `json:"page_size"`
	Pages    int                          `json:"pages"`
}

type SupplierFinanceRepository interface {
	GetSupplierFinanceRawData(ctx context.Context, supplierID int64) (*SupplierFinanceRawData, error)
	ListPeriodAccountBreakdown(ctx context.Context, supplierID int64, start, end time.Time) ([]SupplierPeriodAccountItem, error)
	GetSupplierPayoutPasswordHash(ctx context.Context, supplierID int64) (string, error)
	SetSupplierPayoutPasswordHash(ctx context.Context, supplierID int64, hash string) error
	CreateSupplierWithdrawal(ctx context.Context, supplierID int64, w *SupplierWithdrawal, todayStart, todayEnd time.Time, minAmount float64) (*SupplierWithdrawal, error)
	ListSupplierWithdrawals(ctx context.Context, params pagination.PaginationParams, filters SupplierWithdrawalListFilters) ([]SupplierWithdrawal, *pagination.PaginationResult, int64, error)
	CancelSupplierWithdrawal(ctx context.Context, id, supplierID int64) (*SupplierWithdrawal, error)
	MarkSupplierWithdrawalPaid(ctx context.Context, id, reviewerID int64, input AdminWithdrawalPayInput) (*SupplierWithdrawal, error)
	RejectSupplierWithdrawal(ctx context.Context, id, reviewerID int64, reason string) (*SupplierWithdrawal, error)
	CreateSupplierBalanceTransfer(ctx context.Context, input AdminBalanceTransferInput, operatorID int64) ([]SupplierBalanceTransfer, error)
	ListSupplierBalanceTransfers(ctx context.Context, params pagination.PaginationParams, filters SupplierBalanceTransferListFilters) ([]SupplierBalanceTransfer, *pagination.PaginationResult, error)
}

func FloorToCent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return math.Floor(v*100+1e-9) / 100
}

func validWithdrawalMethod(method string) bool {
	switch method {
	case WithdrawalMethodUSDTTRC20, WithdrawalMethodUSDTBEP20, WithdrawalMethodUSDTERC20,
		WithdrawalMethodBinanceUID, WithdrawalMethodOKXUID:
		return true
	default:
		return false
	}
}

func validWithdrawalStatus(status string) bool {
	switch status {
	case WithdrawalStatusPending, WithdrawalStatusPaid, WithdrawalStatusRejected, WithdrawalStatusCancelled:
		return true
	default:
		return false
	}
}

func validatePayeeAccount(method, account, nickname string) error {
	if strings.IndexFunc(account, unicode.IsControl) >= 0 || strings.IndexFunc(nickname, unicode.IsControl) >= 0 {
		return ErrSupplierWithdrawalInvalid
	}
	if utf8.RuneCountInString(nickname) > 60 {
		return ErrSupplierWithdrawalInvalid
	}
	switch method {
	case WithdrawalMethodUSDTTRC20:
		if !trc20AddressPattern.MatchString(account) {
			return infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_INVALID", "请输入有效的 TRC20 钱包地址（以 T 开头，34 位）")
		}
	case WithdrawalMethodUSDTBEP20, WithdrawalMethodUSDTERC20:
		if !evmAddressPattern.MatchString(account) {
			return infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_INVALID", "请输入有效的 0x 钱包地址（42 位）")
		}
	case WithdrawalMethodBinanceUID, WithdrawalMethodOKXUID:
		if !exchangeUIDPattern.MatchString(account) {
			return infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_INVALID", "请输入有效的 UID（4-40 位字母或数字）")
		}
	default:
		return ErrSupplierWithdrawalInvalid
	}
	return nil
}

func computeFinanceOverview(raw *SupplierFinanceRawData, now time.Time) *SupplierFinanceOverview {
	loc := timezone.Location()
	nowInLoc := now.In(loc)
	todayStart := timezone.StartOfDay(nowInLoc)
	todayEnd := todayStart.AddDate(0, 0, 1)

	out := &SupplierFinanceOverview{
		Timezone:          timezone.Name(),
		UpdatedAt:         nowInLoc,
		HasPayoutPassword: raw.HasPayoutPassword,
		MinWithdrawalUSD:  MinSupplierWithdrawalUSD,
		RealtimeDays:      raw.RealtimeDays,
	}
	if out.RealtimeDays == nil {
		out.RealtimeDays = []SupplierRealtimeSettlementDay{}
	}

	var legacyPaid float64
	for _, st := range raw.Statements {
		if st.Status == SupplierSettlementStatusConfirmed || st.Status == SupplierSettlementStatusPaid {
			out.ConfirmedTotal += st.PayableAmount
		}
		if st.Payment != nil {
			legacyPaid += st.Payment.PaidAmount
		}
	}
	for _, day := range raw.RealtimeDays {
		out.RealtimeTotal += day.AccruedAmount
	}
	for _, tr := range raw.Transfers {
		out.TransferTotal += tr.Amount
	}
	for _, w := range raw.Withdrawals {
		if w.Status == WithdrawalStatusPending || w.Status == WithdrawalStatusPaid {
			out.WithdrawnTotal += w.Amount
			createdLoc := w.CreatedAt.In(loc)
			if !createdLoc.Before(todayStart) && createdLoc.Before(todayEnd) {
				out.TodayWithdrawalUsed = true
			}
		}
		if w.Status == WithdrawalStatusPending {
			out.HasPendingWithdrawal = true
			out.PendingWithdrawalUSD += w.Amount
		}
	}
	out.WithdrawnTotal += legacyPaid
	out.RawBalance = out.ConfirmedTotal + out.RealtimeTotal + out.TransferTotal - out.WithdrawnTotal
	out.WithdrawableBalance = FloorToCent(out.RawBalance)
	return out
}

func (s *SupplierService) GetMyFinanceOverview(ctx context.Context, userID int64) (*SupplierFinanceOverview, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	raw, err := s.supplierRepo.GetSupplierFinanceRawData(ctx, profile.ID)
	if err != nil {
		return nil, err
	}
	return computeFinanceOverview(raw, timezone.Now()), nil
}

func (s *SupplierService) GetMyRealtimeAccountBreakdown(ctx context.Context, userID int64, dateStr string) ([]SupplierPeriodAccountItem, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	day, err := timezone.ParseInLocation(time.DateOnly, strings.TrimSpace(dateStr))
	if err != nil {
		return nil, infraerrors.BadRequest("SUPPLIER_FINANCE_DATE_INVALID", "日期格式应为 YYYY-MM-DD")
	}
	items, err := s.supplierRepo.ListPeriodAccountBreakdown(ctx, profile.ID, day, day.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (s *SupplierService) GetMyStatementAccountBreakdown(ctx context.Context, userID, statementID int64) ([]SupplierPeriodAccountItem, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	st, err := s.supplierRepo.GetSettlementStatementByID(ctx, statementID)
	if err != nil {
		return nil, err
	}
	if st.SupplierID != profile.ID || (st.Status != SupplierSettlementStatusConfirmed && st.Status != SupplierSettlementStatusPaid) {
		return nil, ErrSupplierSettlementNotFound
	}
	return s.supplierRepo.ListPeriodAccountBreakdown(ctx, profile.ID, st.PeriodStart, st.PeriodEnd)
}

func (s *SupplierService) GetAdminStatementAccountBreakdown(ctx context.Context, statementID int64) ([]SupplierPeriodAccountItem, error) {
	st, err := s.supplierRepo.GetSettlementStatementByID(ctx, statementID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.ListPeriodAccountBreakdown(ctx, st.SupplierID, st.PeriodStart, st.PeriodEnd)
}

func (s *SupplierService) SetMyPayoutPassword(ctx context.Context, userID int64, input SupplierPayoutPasswordInput) error {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return err
	}
	newPwd := strings.TrimSpace(input.NewPassword)
	confirmPwd := strings.TrimSpace(input.ConfirmPassword)
	if utf8.RuneCountInString(newPwd) < 6 || utf8.RuneCountInString(newPwd) > 32 {
		return infraerrors.BadRequest("SUPPLIER_PAYOUT_PASSWORD_INVALID", "提现密码长度需为 6 至 32 位")
	}
	if newPwd != confirmPwd {
		return infraerrors.BadRequest("SUPPLIER_PAYOUT_PASSWORD_MISMATCH", "两次输入的新提现密码不一致")
	}

	existingHash, err := s.supplierRepo.GetSupplierPayoutPasswordHash(ctx, profile.ID)
	if err != nil {
		return err
	}
	current := input.CurrentPassword
	if existingHash != "" {
		if bcrypt.CompareHashAndPassword([]byte(existingHash), []byte(current)) != nil {
			return infraerrors.BadRequest("SUPPLIER_PAYOUT_PASSWORD_INVALID", "原提现密码错误")
		}
	} else {
		// First-time setup verifies account login password when userService is available.
		if s.userService != nil {
			user, err := s.userService.GetByID(ctx, userID)
			if err != nil {
				return err
			}
			if !user.CheckPassword(current) {
				return infraerrors.BadRequest("PASSWORD_INCORRECT", "当前登录密码错误")
			}
		} else if strings.TrimSpace(current) == "" {
			return infraerrors.BadRequest("PASSWORD_INCORRECT", "请输入当前登录密码")
		}
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(newPwd), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.supplierRepo.SetSupplierPayoutPasswordHash(ctx, profile.ID, string(hashed))
}

func (s *SupplierService) CreateMyWithdrawal(ctx context.Context, userID int64, input SupplierWithdrawalCreateInput) (*SupplierWithdrawal, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if math.IsNaN(input.Amount) || math.IsInf(input.Amount, 0) || input.Amount <= 0 {
		return nil, ErrSupplierWithdrawalInvalid
	}
	if math.Abs(input.Amount*100-math.Round(input.Amount*100)) > 1e-6 {
		return nil, infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_INVALID", "提现金额最多保留两位小数")
	}
	amount := math.Round(input.Amount*100) / 100
	if amount < MinSupplierWithdrawalUSD {
		return nil, ErrSupplierWithdrawalBelowMin
	}
	method := strings.TrimSpace(input.PayeeMethod)
	if !validWithdrawalMethod(method) {
		return nil, ErrSupplierWithdrawalInvalid
	}
	account := strings.TrimSpace(input.PayeeAccount)
	confirmAccount := strings.TrimSpace(input.ConfirmPayeeAccount)
	nickname := strings.TrimSpace(input.PayeeNickname)
	if err := validatePayeeAccount(method, account, nickname); err != nil {
		return nil, err
	}
	if account != confirmAccount {
		return nil, ErrSupplierWithdrawalAccountMismatch
	}
	if method != WithdrawalMethodBinanceUID && method != WithdrawalMethodOKXUID {
		nickname = ""
	}

	hash, err := s.supplierRepo.GetSupplierPayoutPasswordHash(ctx, profile.ID)
	if err != nil {
		return nil, err
	}
	if hash == "" {
		return nil, ErrSupplierPayoutPasswordNotSet
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.PayoutPassword)) != nil {
		return nil, ErrSupplierPayoutPasswordInvalid
	}

	now := timezone.Now()
	todayStart := timezone.StartOfDay(now)
	todayEnd := todayStart.AddDate(0, 0, 1)
	w := &SupplierWithdrawal{
		SupplierID:    profile.ID,
		Amount:        amount,
		PayeeMethod:   method,
		PayeeAccount:  account,
		PayeeNickname: nickname,
		Status:        WithdrawalStatusPending,
	}
	return s.supplierRepo.CreateSupplierWithdrawal(ctx, profile.ID, w, todayStart, todayEnd, MinSupplierWithdrawalUSD)
}

func (s *SupplierService) ListMyWithdrawals(ctx context.Context, userID int64, params pagination.PaginationParams) ([]SupplierWithdrawal, *pagination.PaginationResult, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	items, page, _, err := s.supplierRepo.ListSupplierWithdrawals(ctx, params, SupplierWithdrawalListFilters{
		SupplierID: profile.ID,
	})
	return items, page, err
}

func (s *SupplierService) CancelMyWithdrawal(ctx context.Context, userID, id int64) (*SupplierWithdrawal, error) {
	if id <= 0 {
		return nil, ErrSupplierWithdrawalNotFound
	}
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.CancelSupplierWithdrawal(ctx, id, profile.ID)
}

func (s *SupplierService) AdminListWithdrawals(ctx context.Context, params pagination.PaginationParams, filters SupplierWithdrawalListFilters) ([]SupplierWithdrawal, *pagination.PaginationResult, int64, error) {
	if filters.Status != "" && !validWithdrawalStatus(filters.Status) {
		return nil, nil, 0, ErrSupplierWithdrawalInvalid
	}
	return s.supplierRepo.ListSupplierWithdrawals(ctx, params, filters)
}

func (s *SupplierService) AdminMarkWithdrawalPaid(ctx context.Context, id, operatorID int64, input AdminWithdrawalPayInput) (*SupplierWithdrawal, error) {
	if id <= 0 {
		return nil, ErrSupplierWithdrawalNotFound
	}
	if operatorID <= 0 {
		return nil, infraerrors.BadRequest("SUPPLIER_SETTLEMENT_OPERATOR_REQUIRED", "operator is required")
	}
	input.TransferProof = strings.TrimSpace(input.TransferProof)
	input.AdminNote = strings.TrimSpace(input.AdminNote)
	if input.TransferProof == "" {
		return nil, infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_PROOF_REQUIRED", "请填写转账凭证或交易流水号")
	}
	if utf8.RuneCountInString(input.TransferProof) > 256 || utf8.RuneCountInString(input.AdminNote) > 500 {
		return nil, ErrSupplierWithdrawalInvalid
	}
	if input.PaidAt == nil || input.PaidAt.IsZero() {
		now := timezone.Now()
		input.PaidAt = &now
	}
	return s.supplierRepo.MarkSupplierWithdrawalPaid(ctx, id, operatorID, input)
}

func (s *SupplierService) AdminRejectWithdrawal(ctx context.Context, id, operatorID int64, input AdminWithdrawalRejectInput) (*SupplierWithdrawal, error) {
	if id <= 0 {
		return nil, ErrSupplierWithdrawalNotFound
	}
	if operatorID <= 0 {
		return nil, infraerrors.BadRequest("SUPPLIER_SETTLEMENT_OPERATOR_REQUIRED", "operator is required")
	}
	reason := strings.TrimSpace(input.RejectReason)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		return nil, infraerrors.BadRequest("SUPPLIER_WITHDRAWAL_REASON_REQUIRED", "请填写驳回原因")
	}
	return s.supplierRepo.RejectSupplierWithdrawal(ctx, id, operatorID, reason)
}

func (s *SupplierService) AdminCreateBalanceTransfer(ctx context.Context, input AdminBalanceTransferInput, operatorID int64) ([]SupplierBalanceTransfer, error) {
	if operatorID <= 0 {
		return nil, infraerrors.BadRequest("SUPPLIER_SETTLEMENT_OPERATOR_REQUIRED", "operator is required")
	}
	input.Kind = strings.TrimSpace(input.Kind)
	input.Note = strings.TrimSpace(input.Note)
	if input.Note == "" || utf8.RuneCountInString(input.Note) > 500 {
		return nil, infraerrors.BadRequest("SUPPLIER_TRANSFER_NOTE_REQUIRED", "请填写划转或调账原因")
	}
	if math.IsNaN(input.Amount) || math.IsInf(input.Amount, 0) || input.Amount == 0 {
		return nil, ErrSupplierTransferInvalid
	}
	if math.Abs(input.Amount*100-math.Round(input.Amount*100)) > 1e-6 {
		return nil, infraerrors.BadRequest("SUPPLIER_TRANSFER_INVALID", "金额最多保留两位小数")
	}
	input.Amount = math.Round(input.Amount*100) / 100

	switch input.Kind {
	case BalanceTransferKindTransfer:
		if input.Amount <= 0 || input.FromSupplierID <= 0 || input.ToSupplierID <= 0 || input.FromSupplierID == input.ToSupplierID {
			return nil, ErrSupplierTransferInvalid
		}
	case BalanceTransferKindAdjustment:
		if input.SupplierID <= 0 {
			return nil, ErrSupplierTransferInvalid
		}
	default:
		return nil, ErrSupplierTransferInvalid
	}
	return s.supplierRepo.CreateSupplierBalanceTransfer(ctx, input, operatorID)
}

func (s *SupplierService) AdminListBalanceTransfers(ctx context.Context, params pagination.PaginationParams, filters SupplierBalanceTransferListFilters) ([]SupplierBalanceTransfer, *pagination.PaginationResult, error) {
	return s.supplierRepo.ListSupplierBalanceTransfers(ctx, params, filters)
}

func (s *SupplierService) GetMyBalanceLedger(ctx context.Context, userID int64, params pagination.PaginationParams, filter SupplierBalanceLedgerFilter) (*SupplierBalanceLedgerResponse, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	raw, err := s.supplierRepo.GetSupplierFinanceRawData(ctx, profile.ID)
	if err != nil {
		return nil, err
	}

	loc := timezone.Location()
	today := timezone.StartOfDay(timezone.Now().In(loc))
	startDate := today.AddDate(0, 0, -14) // default last 15 days
	endDate := today

	if strings.TrimSpace(filter.StartDate) != "" {
		parsed, err := timezone.ParseInLocation(time.DateOnly, strings.TrimSpace(filter.StartDate))
		if err != nil {
			return nil, infraerrors.BadRequest("SUPPLIER_FINANCE_DATE_INVALID", "开始日期格式应为 YYYY-MM-DD")
		}
		startDate = parsed
	}
	if strings.TrimSpace(filter.EndDate) != "" {
		parsed, err := timezone.ParseInLocation(time.DateOnly, strings.TrimSpace(filter.EndDate))
		if err != nil {
			return nil, infraerrors.BadRequest("SUPPLIER_FINANCE_DATE_INVALID", "结束日期格式应为 YYYY-MM-DD")
		}
		endDate = parsed
	}
	if endDate.Before(startDate) {
		return nil, infraerrors.BadRequest("SUPPLIER_FINANCE_DATE_INVALID", "结束日期不能早于开始日期")
	}

	entryType := strings.TrimSpace(filter.Type)
	if entryType != "" && entryType != LedgerTypeSettlement && entryType != LedgerTypeWithdrawal && entryType != LedgerTypeTransfer {
		return nil, infraerrors.BadRequest("SUPPLIER_FINANCE_TYPE_INVALID", "无效的明细类型")
	}

	events := buildBalanceLedgerEvents(raw, loc)
	return paginateBalanceLedger(events, startDate, endDate, entryType, params), nil
}

type ledgerEventInternal struct {
	entry    SupplierBalanceLedgerEntry
	priority int
	sortID   int64
}

func supplierCounterpartyLabel(p *SupplierProfile) string {
	if p == nil {
		return ""
	}
	if p.User != nil {
		if strings.TrimSpace(p.User.LoginName) != "" {
			return p.User.LoginName
		}
		if strings.TrimSpace(p.User.Username) != "" {
			return p.User.Username
		}
	}
	if strings.TrimSpace(p.CompanyName) != "" {
		return p.CompanyName
	}
	return fmt.Sprintf("#%d", p.ID)
}

func statementPeriodLabel(start, end time.Time, loc *time.Location) string {
	s := start.In(loc)
	e := end.In(loc).AddDate(0, 0, -1)
	if e.Before(s) {
		e = s
	}
	if s.Format(time.DateOnly) == e.Format(time.DateOnly) {
		return s.Format(time.DateOnly)
	}
	return s.Format(time.DateOnly) + " ~ " + e.Format(time.DateOnly)
}

func buildBalanceLedgerEvents(raw *SupplierFinanceRawData, loc *time.Location) []SupplierBalanceLedgerEntry {
	var internal []ledgerEventInternal

	for i, d := range raw.DailyUsages {
		if d.SettledAmount == 0 && d.RequestCount == 0 {
			continue
		}
		internal = append(internal, ledgerEventInternal{
			priority: 10,
			sortID:   int64(i + 1),
			entry: SupplierBalanceLedgerEntry{
				ID:         "rt-" + d.Day,
				OccurredAt: d.LastAt.In(loc),
				Type:       LedgerTypeSettlement,
				Subtype:    "realtime",
				Delta:      d.SettledAmount,
				Title:      fmt.Sprintf("%s 的收益（实时入账）", d.Day),
				Subtitle:   fmt.Sprintf("%d 次请求 · 官方消耗 $%.2f", d.RequestCount, d.OfficialCost),
				RefDate:    d.Day,
				RefTotal:   d.OfficialCost,
			},
		})
	}

	for _, st := range raw.Statements {
		if st.Status != SupplierSettlementStatusConfirmed && st.Status != SupplierSettlementStatusPaid {
			continue
		}
		occurred := st.UpdatedAt
		if st.ConfirmedAt != nil {
			occurred = *st.ConfirmedAt
		}
		preBooked := raw.StatementCovered[st.ID]
		delta := st.PayableAmount - preBooked
		if math.Abs(delta) < 1e-9 {
			delta = 0
		}
		period := statementPeriodLabel(st.PeriodStart, st.PeriodEnd, loc)
		sub := fmt.Sprintf("结算金额 $%.2f，其中 $%.2f 已实时入账", st.PayableAmount, preBooked)
		if st.AdjustmentReason != "" {
			sub += " · " + st.AdjustmentReason
		}
		internal = append(internal, ledgerEventInternal{
			priority: 20,
			sortID:   st.ID,
			entry: SupplierBalanceLedgerEntry{
				ID:           fmt.Sprintf("st-%d", st.ID),
				OccurredAt:   occurred.In(loc),
				Type:         LedgerTypeSettlement,
				Subtype:      "statement_confirmed",
				Delta:        delta,
				Title:        fmt.Sprintf("结算单 #%d 已确认（%s）", st.ID, period),
				Subtitle:     sub,
				RefID:        st.ID,
				RefPeriod:    period,
				RefTotal:     st.PayableAmount,
				RefPreBooked: preBooked,
			},
		})
		if st.Payment != nil && st.Payment.PaidAmount != 0 {
			sub := strings.TrimSpace(strings.Join([]string{st.Payment.PaymentReference, st.Payment.PaymentNote}, " "))
			internal = append(internal, ledgerEventInternal{
				priority: 25,
				sortID:   st.Payment.ID,
				entry: SupplierBalanceLedgerEntry{
					ID:         fmt.Sprintf("sp-%d", st.Payment.ID),
					OccurredAt: st.Payment.PaidAt.In(loc),
					Type:       LedgerTypeWithdrawal,
					Subtype:    "legacy_payment",
					Delta:      -st.Payment.PaidAmount,
					Title:      fmt.Sprintf("结算单 #%d 线下付款", st.ID),
					Subtitle:   sub,
					RefID:      st.ID,
					RefStatus:  WithdrawalStatusPaid,
				},
			})
		}
	}

	for _, tr := range raw.Transfers {
		cp := supplierCounterpartyLabel(tr.Counterparty)
		subtype := "adjustment"
		title := "平台余额调账"
		if tr.Kind == BalanceTransferKindTransfer {
			if tr.Amount >= 0 {
				subtype = "transfer_in"
				if cp != "" {
					title = fmt.Sprintf("平台把 %s 的这笔余额划转给了你", cp)
				} else {
					title = "平台余额划转（转入）"
				}
			} else {
				subtype = "transfer_out"
				if cp != "" {
					title = fmt.Sprintf("平台把这笔余额划转给了 %s", cp)
				} else {
					title = "平台余额划转（转出）"
				}
			}
		}
		internal = append(internal, ledgerEventInternal{
			priority: 30,
			sortID:   tr.ID,
			entry: SupplierBalanceLedgerEntry{
				ID:           fmt.Sprintf("tr-%d", tr.ID),
				OccurredAt:   tr.CreatedAt.In(loc),
				Type:         LedgerTypeTransfer,
				Subtype:      subtype,
				Delta:        tr.Amount,
				Title:        title,
				Subtitle:     tr.Note,
				RefID:        tr.ID,
				Counterparty: cp,
			},
		})
	}

	for _, w := range raw.Withdrawals {
		internal = append(internal, ledgerEventInternal{
			priority: 40,
			sortID:   w.ID,
			entry: SupplierBalanceLedgerEntry{
				ID:         fmt.Sprintf("wd-req-%d", w.ID),
				OccurredAt: w.CreatedAt.In(loc),
				Type:       LedgerTypeWithdrawal,
				Subtype:    "withdraw_request",
				Delta:      -w.Amount,
				Title:      fmt.Sprintf("申请提现 #%d", w.ID),
				Subtitle:   w.Status,
				RefID:      w.ID,
				RefStatus:  w.Status,
			},
		})
		if w.Status == WithdrawalStatusRejected {
			ts := w.UpdatedAt
			if w.ReviewedAt != nil {
				ts = *w.ReviewedAt
			}
			internal = append(internal, ledgerEventInternal{
				priority: 45,
				sortID:   w.ID,
				entry: SupplierBalanceLedgerEntry{
					ID:         fmt.Sprintf("wd-rej-%d", w.ID),
					OccurredAt: ts.In(loc),
					Type:       LedgerTypeWithdrawal,
					Subtype:    "withdraw_rejected",
					Delta:      w.Amount,
					Title:      fmt.Sprintf("提现 #%d 已驳回退回", w.ID),
					Subtitle:   w.RejectReason,
					RefID:      w.ID,
					RefStatus:  w.Status,
				},
			})
		} else if w.Status == WithdrawalStatusCancelled {
			ts := w.UpdatedAt
			if w.CancelledAt != nil {
				ts = *w.CancelledAt
			}
			internal = append(internal, ledgerEventInternal{
				priority: 45,
				sortID:   w.ID,
				entry: SupplierBalanceLedgerEntry{
					ID:         fmt.Sprintf("wd-can-%d", w.ID),
					OccurredAt: ts.In(loc),
					Type:       LedgerTypeWithdrawal,
					Subtype:    "withdraw_cancelled",
					Delta:      w.Amount,
					Title:      fmt.Sprintf("提现 #%d 已撤销退回", w.ID),
					Subtitle:   "",
					RefID:      w.ID,
					RefStatus:  w.Status,
				},
			})
		}
	}

	sort.Slice(internal, func(i, j int) bool {
		ti, tj := internal[i].entry.OccurredAt, internal[j].entry.OccurredAt
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		if internal[i].priority != internal[j].priority {
			return internal[i].priority < internal[j].priority
		}
		return internal[i].sortID < internal[j].sortID
	})

	running := 0.0
	out := make([]SupplierBalanceLedgerEntry, len(internal))
	for i := range internal {
		running += internal[i].entry.Delta
		if math.Abs(running) < 1e-9 {
			running = 0
		}
		internal[i].entry.BalanceAfter = running
		out[i] = internal[i].entry
	}
	return out
}

func paginateBalanceLedger(events []SupplierBalanceLedgerEntry, startDate, endDate time.Time, entryType string, params pagination.PaginationParams) *SupplierBalanceLedgerResponse {
	endExclusive := endDate.AddDate(0, 0, 1)
	summary := SupplierBalanceLedgerSummary{
		StartDate: startDate.Format(time.DateOnly),
		EndDate:   endDate.Format(time.DateOnly),
	}

	var matched []SupplierBalanceLedgerEntry
	for _, ev := range events {
		if ev.OccurredAt.Before(startDate) {
			summary.OpeningBalance = ev.BalanceAfter
			continue
		}
		if !ev.OccurredAt.Before(endExclusive) {
			continue
		}
		switch ev.Type {
		case LedgerTypeSettlement:
			summary.SettlementTotal += ev.Delta
		case LedgerTypeTransfer:
			summary.TransferTotal += ev.Delta
		case LedgerTypeWithdrawal:
			summary.WithdrawalTotal += ev.Delta
		}
		if entryType == "" || ev.Type == entryType {
			matched = append(matched, ev)
		}
	}
	summary.ClosingBalance = summary.OpeningBalance + summary.SettlementTotal + summary.TransferTotal + summary.WithdrawalTotal
	if math.Abs(summary.ClosingBalance) < 1e-9 {
		summary.ClosingBalance = 0
	}

	// Reverse matched to newest first for display.
	for i, j := 0, len(matched)-1; i < j; i, j = i+1, j-1 {
		matched[i], matched[j] = matched[j], matched[i]
	}

	page := params.Page
	if page < 1 {
		page = 1
	}
	pageSize := params.Limit()
	total := int64(len(matched))
	pages := int((total + int64(pageSize) - 1) / int64(pageSize))
	if pages < 1 {
		pages = 1
	}
	offset := (page - 1) * pageSize
	items := []SupplierBalanceLedgerEntry{}
	if offset < len(matched) {
		endIdx := offset + pageSize
		if endIdx > len(matched) {
			endIdx = len(matched)
		}
		items = matched[offset:endIdx]
	}
	return &SupplierBalanceLedgerResponse{
		Summary:  summary,
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Pages:    pages,
	}
}

func isUniqueViolationOnIndex(err error, indexName string) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, indexName) && (strings.Contains(msg, "23505") || strings.Contains(strings.ToLower(msg), "duplicate key"))
}

// Helper for callers checking error wrapping
func IsSupplierWithdrawalConflict(err error) bool {
	return errors.Is(err, ErrSupplierWithdrawalPendingExists) || errors.Is(err, ErrSupplierWithdrawalDailyLimit)
}
