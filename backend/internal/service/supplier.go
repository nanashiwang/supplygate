package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/gin-gonic/gin"
)

var (
	ErrSupplierProfileNotFound     = infraerrors.NotFound("SUPPLIER_PROFILE_NOT_FOUND", "supplier profile not found")
	ErrSupplierProfileExists       = infraerrors.Conflict("SUPPLIER_PROFILE_EXISTS", "supplier profile already exists")
	ErrSupplierInvalidStatus       = infraerrors.BadRequest("SUPPLIER_INVALID_STATUS", "invalid supplier status")
	ErrSupplierAccountDenied       = infraerrors.Forbidden("SUPPLIER_ACCOUNT_DENIED", "supplier account access denied")
	ErrSupplierAccountInvalid      = infraerrors.BadRequest("SUPPLIER_ACCOUNT_INVALID", "invalid supplier account")
	ErrSupplierDefaultGroupMissing = infraerrors.BadRequest("SUPPLIER_DEFAULT_GROUP_MISSING", "未找到对应平台的活跃分组")
	ErrSupplierPricingNotFound     = infraerrors.NotFound("SUPPLIER_PRICING_NOT_FOUND", "supplier pricing revision not found")
	ErrSupplierPricingInvalid      = infraerrors.BadRequest("SUPPLIER_PRICING_INVALID", "invalid supplier pricing")
	ErrSupplierSettlementNotFound  = infraerrors.NotFound("SUPPLIER_SETTLEMENT_NOT_FOUND", "supplier settlement statement not found")
	ErrSupplierSettlementInvalid   = infraerrors.BadRequest("SUPPLIER_SETTLEMENT_INVALID", "invalid supplier settlement statement")
	ErrSupplierPricingPending      = infraerrors.Conflict("SUPPLIER_PRICING_PENDING", "本期存在待核算用量，请恢复单价配置并核对后重新生成账单")
	ErrSupplierSettlementLocked    = infraerrors.Conflict("SUPPLIER_SETTLEMENT_LOCKED", "supplier settlement statement cannot be modified")
)

// SupplierPlatforms lists the platforms offered in the supplier workspace.
// Historical accounts and usage may belong to other gateway platforms.
func SupplierPlatforms() []string {
	return []string{PlatformAnthropic, PlatformOpenAI, PlatformGemini}
}

type SupplierProfile struct {
	ID                       int64
	UserID                   int64
	CompanyName              string
	ContactName              string
	ContactEmail             string
	ContactPhone             string
	Status                   string
	AccountSubmissionEnabled bool
	SettlementConfig         map[string]any
	Notes                    string
	ReviewNote               string
	ReviewedAt               *time.Time
	ReviewedBy               *int64
	CreatedAt                time.Time
	UpdatedAt                time.Time
	User                     *User
}

func isSupplierPricingNotFound(err error) bool {
	return errors.Is(err, ErrSupplierPricingNotFound)
}

type SupplierProfileInput struct {
	CompanyName      string         `json:"company_name"`
	ContactName      string         `json:"contact_name"`
	ContactEmail     string         `json:"contact_email"`
	ContactPhone     string         `json:"contact_phone"`
	Notes            string         `json:"notes"`
	SettlementConfig map[string]any `json:"settlement_config"`
}

type SupplierAccountInput struct {
	SupplyMode         string `json:"supply_mode,omitempty"`
	SupplyChannel      string `json:"supply_channel,omitempty"`
	CatalogRevision    int64  `json:"catalog_revision,omitempty"`
	legacyRenewal      bool
	requireReview      bool
	OAuthGrantID       string `json:"oauth_grant_id,omitempty"`
	oauthGrant         *supplyOAuthTokens
	Authorized         bool                `json:"authorized"`
	ConnectionKind     string              `json:"connection_kind"`
	Name               string              `json:"name"`
	Notes              *string             `json:"notes"`
	Platform           string              `json:"platform"`
	Type               string              `json:"type"`
	Credentials        map[string]any      `json:"credentials"`
	Extra              map[string]any      `json:"extra"`
	ProxyID            *int64              `json:"proxy_id"`
	ProxyMode          string              `json:"proxy_mode,omitempty"`
	CustomProxy        *SupplierProxyInput `json:"custom_proxy,omitempty"`
	resolvedProxy      *Proxy
	replacingRT        bool
	existingProxyID    *int64
	existingProxy      *Proxy
	existingAccount    *Account
	LoadFactor         *int                  `json:"load_factor"`
	Priority           int                   `json:"priority"`
	GroupIDs           []int64               `json:"group_ids"`
	ExpiresAt          *int64                `json:"expires_at"`
	AutoPauseOnExpired *bool                 `json:"auto_pause_on_expired"`
	SupportedModels    []string              `json:"supported_models"`
	SettlementPricing  []ChannelModelPricing `json:"settlement_pricing"`
	TestToken          string                `json:"test_token"`
	SubmitNote         string                `json:"submit_note"`
}

type SupplierAccountPretestInput struct {
	SupplierAccountInput
	TestModel string `json:"test_model"`
	Prompt    string `json:"prompt"`
	Mode      string `json:"mode"`
}

type SupplierAccountPretestResult struct {
	TestToken string    `json:"test_token"`
	ExpiresAt time.Time `json:"expires_at"`
	Models    []string  `json:"models"`
	TestedAt  time.Time `json:"tested_at"`
}

const (
	SupplierEditRequestStatusPending  = "pending"
	SupplierEditRequestStatusRejected = "rejected"
	SupplierEditRequestStatusApproved = "approved"
	supplierTestTokenTTL              = 30 * time.Minute
)

type supplierTestTokenPayload struct {
	SupplyMode      string   `json:"supply_mode,omitempty"`
	SupplyChannel   string   `json:"supply_channel,omitempty"`
	CatalogRevision int64    `json:"catalog_revision,omitempty"`
	SupplierID      int64    `json:"supplier_id"`
	Operation       string   `json:"operation"`
	AccountID       int64    `json:"account_id,omitempty"`
	Platform        string   `json:"platform"`
	Type            string   `json:"type"`
	CredentialsHash string   `json:"credentials_hash"`
	ProxyHash       string   `json:"proxy_hash,omitempty"`
	AssignedProxyID int64    `json:"assigned_proxy_id,omitempty"`
	SupportedModels []string `json:"supported_models"`
	IssuedAtUnix    int64    `json:"iat"`
	ExpiresAtUnix   int64    `json:"exp"`
}

type SupplierAccountListFilters struct {
	SupplyMode     string
	SupplierID     int64
	ApprovalStatus string
	OwnerType      string
	Pool           string // candidate | dispatch | all
	Platform       string
	Search         string
}

type SupplierPoolPolicy struct {
	AutoDispatch bool `json:"auto_dispatch"`
}

type SupplierPoolDispatchInput struct {
	AccountIDs     []int64  `json:"account_ids"`
	GroupIDs       []int64  `json:"group_ids"`
	Priority       *int     `json:"priority"`
	RateMultiplier *float64 `json:"rate_multiplier"`
}

type SupplierPoolParkInput struct {
	AccountIDs []int64 `json:"account_ids"`
}

type SupplierUsageSummary struct {
	Requests       int64   `json:"requests"`
	TotalCost      float64 `json:"total_cost"`
	ActualCost     float64 `json:"actual_cost"`
	SettlementCost float64 `json:"settlement_cost"`
	InputTokens    int64   `json:"input_tokens"`
	OutputTokens   int64   `json:"output_tokens"`
}

type SupplierDashboardStats struct {
	TotalAccounts    int64 `json:"total_accounts"`
	ActiveAccounts   int64 `json:"active_accounts"`
	PendingAccounts  int64 `json:"pending_accounts"`
	ReturnedAccounts int64 `json:"returned_accounts"`
	RejectedAccounts int64 `json:"rejected_accounts"`

	TotalRequests            int64   `json:"total_requests"`
	TotalInputTokens         int64   `json:"total_input_tokens"`
	TotalOutputTokens        int64   `json:"total_output_tokens"`
	TotalCacheCreationTokens int64   `json:"total_cache_creation_tokens"`
	TotalCacheReadTokens     int64   `json:"total_cache_read_tokens"`
	TotalTokens              int64   `json:"total_tokens"`
	TotalCost                float64 `json:"total_cost"`
	TotalActualCost          float64 `json:"total_actual_cost"`
	TotalSettlementCost      float64 `json:"total_settlement_cost"`

	TodayRequests            int64   `json:"today_requests"`
	TodayInputTokens         int64   `json:"today_input_tokens"`
	TodayOutputTokens        int64   `json:"today_output_tokens"`
	TodayCacheCreationTokens int64   `json:"today_cache_creation_tokens"`
	TodayCacheReadTokens     int64   `json:"today_cache_read_tokens"`
	TodayTokens              int64   `json:"today_tokens"`
	TodayCost                float64 `json:"today_cost"`
	TodayActualCost          float64 `json:"today_actual_cost"`
	TodaySettlementCost      float64 `json:"today_settlement_cost"`

	AverageDurationMs float64 `json:"average_duration_ms"`
	Rpm               int64   `json:"rpm"`
	Tpm               int64   `json:"tpm"`
}

const (
	SupplierPricingRevisionStatusPending  = "pending"
	SupplierPricingRevisionStatusApproved = "approved"
	SupplierPricingRevisionStatusRejected = "rejected"
	SupplierPricingRevisionKindInitial    = "initial"
	SupplierPricingRevisionKindChange     = "change"
)

type SupplierAccountPricingRevision struct {
	ID           int64                 `json:"id"`
	AccountID    int64                 `json:"account_id"`
	SupplierID   int64                 `json:"supplier_id"`
	RevisionKind string                `json:"revision_kind"`
	Status       string                `json:"status"`
	Pricing      []ChannelModelPricing `json:"pricing"`
	SubmitNote   string                `json:"submit_note"`
	ReviewNote   string                `json:"review_note"`
	ReviewedBy   *int64                `json:"reviewed_by"`
	ReviewedAt   *time.Time            `json:"reviewed_at"`
	EffectiveAt  *time.Time            `json:"effective_at"`
	CreatedAt    time.Time             `json:"created_at"`
	UpdatedAt    time.Time             `json:"updated_at"`
}

const (
	SupplierSettlementStatusDraft     = "draft"
	SupplierSettlementStatusConfirmed = "confirmed"
	SupplierSettlementStatusPaid      = "paid"
	SupplierSettlementStatusVoided    = "voided"
)

type SupplierSettlementStatement struct {
	PayoutRequestedAt *time.Time                 `json:"payout_requested_at,omitempty"`
	ReceivedAt        *time.Time                 `json:"received_at,omitempty"`
	ID                int64                      `json:"id"`
	SupplierID        int64                      `json:"supplier_id"`
	PeriodStart       time.Time                  `json:"period_start"`
	PeriodEnd         time.Time                  `json:"period_end"`
	Status            string                     `json:"status"`
	OfficialAmount    float64                    `json:"official_amount"`
	UsageAmount       float64                    `json:"usage_amount"`
	AdjustmentAmount  float64                    `json:"adjustment_amount"`
	AdjustmentReason  string                     `json:"adjustment_reason"`
	PayableAmount     float64                    `json:"payable_amount"`
	RequestCount      int64                      `json:"request_count"`
	InputTokens       int64                      `json:"input_tokens"`
	OutputTokens      int64                      `json:"output_tokens"`
	TotalTokens       int64                      `json:"total_tokens"`
	CreatedBy         int64                      `json:"created_by"`
	ConfirmedBy       *int64                     `json:"confirmed_by"`
	ConfirmedAt       *time.Time                 `json:"confirmed_at"`
	PaidBy            *int64                     `json:"paid_by"`
	PaidAt            *time.Time                 `json:"paid_at"`
	VoidedBy          *int64                     `json:"voided_by"`
	VoidedAt          *time.Time                 `json:"voided_at"`
	CreatedAt         time.Time                  `json:"created_at"`
	UpdatedAt         time.Time                  `json:"updated_at"`
	Supplier          *SupplierProfile           `json:"supplier,omitempty"`
	Payment           *SupplierSettlementPayment `json:"payment,omitempty"`
}

type SupplierSettlementPayment struct {
	ID               int64     `json:"id"`
	StatementID      int64     `json:"statement_id"`
	SupplierID       int64     `json:"supplier_id"`
	PaidAmount       float64   `json:"paid_amount"`
	PaidAt           time.Time `json:"paid_at"`
	PaymentReference string    `json:"payment_reference"`
	PaymentNote      string    `json:"payment_note"`
	CreatedBy        int64     `json:"created_by"`
	CreatedAt        time.Time `json:"created_at"`
}

type SupplierSettlementListFilters struct {
	SupplierID        int64
	Status            string
	PeriodStart       *time.Time
	VisibleToSupplier bool
}

type SupplierSettlementGenerateInput struct {
	RepricePending bool   `json:"reprice_pending"`
	SupplierID     int64  `json:"supplier_id"`
	PeriodMonth    string `json:"period_month"`
}

type SupplierSettlementConfirmInput struct {
	AdjustmentAmount float64 `json:"adjustment_amount"`
	AdjustmentReason string  `json:"adjustment_reason"`
}

type SupplierSettlementPaymentInput struct {
	PaidAmount       float64    `json:"paid_amount"`
	PaidAt           *time.Time `json:"paid_at"`
	PaymentReference string     `json:"payment_reference"`
	PaymentNote      string     `json:"payment_note"`
}

type SupplierRepository interface {
	SupplierFinanceRepository
	SupplyReport(context.Context, SupplyReportFilter) (*SupplyReport, error)
	SupplyDetail(context.Context, int64, SupplyReportFilter) (*SupplyDetail, error)
	CreateWorkspaceIfMissing(ctx context.Context, userID int64) error
	Workload(ctx context.Context, supplierID int64) (*SupplierWorkload, error)
	UsageReport(ctx context.Context, supplierID int64, filter SupplierReportFilter) ([]SupplierReportPoint, error)
	AccountsSummary(ctx context.Context, supplierID int64, filter SupplierPoolFilter) (*SupplierAccountsSummary, error)
	BillBreakdown(ctx context.Context, supplierID int64, filter SupplierReportFilter) (*SupplierBillBreakdown, error)
	UpsertProfile(ctx context.Context, profile *SupplierProfile) error
	GetProfileByUserID(ctx context.Context, userID int64) (*SupplierProfile, error)
	GetProfileByID(ctx context.Context, id int64) (*SupplierProfile, error)
	ListProfiles(ctx context.Context, params pagination.PaginationParams, status string) ([]SupplierProfile, *pagination.PaginationResult, error)
	UpdateProfileStatus(ctx context.Context, id int64, status string, reviewerID int64, reviewNote string) (*SupplierProfile, error)
	GetUsageSummary(ctx context.Context, supplierID int64) (*SupplierUsageSummary, error)
	GetDashboardStats(ctx context.Context, supplierID int64) (*SupplierDashboardStats, error)
	GetDashboardTrend(ctx context.Context, supplierID int64, startTime, endTime time.Time, granularity string) ([]usagestats.TrendDataPoint, error)
	GetDashboardModels(ctx context.Context, supplierID int64, startTime, endTime time.Time) ([]usagestats.ModelStat, error)
	ListRecentUsage(ctx context.Context, supplierID int64, params pagination.PaginationParams, filter SupplierReportFilter) ([]UsageLog, *pagination.PaginationResult, error)
	CreatePricingRevision(ctx context.Context, revision *SupplierAccountPricingRevision) error
	AdminPoolPricing(ctx context.Context, accountIDs []int64) (map[int64][]SupplierAccountPricingRevision, error)
	PoolPricing(ctx context.Context, supplierID int64, accountIDs []int64) (map[int64][]SupplierAccountPricingRevision, error)
	ListPricingRevisions(ctx context.Context, accountID int64) ([]SupplierAccountPricingRevision, error)
	GetPricingRevisionByID(ctx context.Context, revisionID int64) (*SupplierAccountPricingRevision, error)
	GetPendingPricingRevision(ctx context.Context, accountID int64) (*SupplierAccountPricingRevision, error)
	GetEffectivePricingRevisionAt(ctx context.Context, accountID int64, at time.Time) (*SupplierAccountPricingRevision, error)
	ListApprovedPricingRevisionsForAccounts(ctx context.Context, accountIDs []int64) (map[int64][]SupplierAccountPricingRevision, error)
	GetLatestPricingRevisionBySupplierAndKind(ctx context.Context, supplierID int64, kind string, since time.Time) (*SupplierAccountPricingRevision, error)
	CountPricingRevisionsBySupplierAndKindSince(ctx context.Context, supplierID int64, kind string, since time.Time) (int, error)
	ReviewPricingRevision(ctx context.Context, revisionID int64, status string, reviewerID int64, reviewNote string, effectiveAt *time.Time) (*SupplierAccountPricingRevision, error)
	RequestSupplierPayout(ctx context.Context, id, supplierID int64, sealed string) error
	GetSupplierPayout(ctx context.Context, id int64) (int64, string, error)
	AcknowledgeSupplierPayout(ctx context.Context, id, supplierID int64) error
	GetSettlementStatementByID(ctx context.Context, id int64) (*SupplierSettlementStatement, error)
	GetOpenSettlementStatementByPeriod(ctx context.Context, supplierID int64, periodStart time.Time) (*SupplierSettlementStatement, error)
	RepricePendingAndDraft(ctx context.Context, statement *SupplierSettlementStatement, price func(*UsageLog) error) (*SupplierSettlementStatement, error)
	UpsertDraftSettlementStatement(ctx context.Context, statement *SupplierSettlementStatement) (*SupplierSettlementStatement, error)
	ListSettlementStatements(ctx context.Context, params pagination.PaginationParams, filters SupplierSettlementListFilters) ([]SupplierSettlementStatement, *pagination.PaginationResult, error)
	ConfirmSettlementStatement(ctx context.Context, id int64, reviewerID int64, adjustmentAmount float64, adjustmentReason string) (*SupplierSettlementStatement, error)
	MarkSettlementStatementPaid(ctx context.Context, id int64, paidBy int64, payment SupplierSettlementPaymentInput) (*SupplierSettlementStatement, error)
	VoidSettlementStatement(ctx context.Context, id int64, voidedBy int64) (*SupplierSettlementStatement, error)
}

var ErrSupplyReviewChanged = infraerrors.Conflict("SUPPLY_REVIEW_CHANGED", "这条申请已变更，请刷新后重试")

type SupplierAccountRepository interface {
	ChangeSupplyPool(ctx context.Context, changes []*Account) error
	RenewSupplyAPI(ctx context.Context, account *Account) error
	SubmitSupply(ctx context.Context, account *Account, pricing *SupplierAccountPricingRevision) error
	WithdrawSupply(ctx context.Context, accountID, supplierID int64) error
	AccountRepository
	ListBySupplier(ctx context.Context, supplierID int64, params pagination.PaginationParams, filter SupplierPoolFilter) ([]Account, *pagination.PaginationResult, error)
	ListSupplierAccounts(ctx context.Context, params pagination.PaginationParams, filters SupplierAccountListFilters) ([]Account, *pagination.PaginationResult, error)
}

type SupplierService struct {
	supplierRepo       SupplierRepository
	accountRepo        SupplierAccountRepository
	groupRepo          GroupRepository
	proxyRepo          ProxyRepository
	proxyProber        ProxyExitInfoProber
	proxyLatencyCache  ProxyLatencyCache
	systemProxyPoolMu  sync.Mutex
	systemProxyPool    *SystemProxyPool
	userService        *UserService
	accountTestService *AccountTestService
	billingService     *BillingService
	settingService     *SettingService
	testTokenSecret    []byte
	vault              *SupplyVault
	oauth              *supplyOAuth
	geminiSubscription *supplyOAuth
	antigravity        *supplyAntigravity
	personal           *personalOAuth
	identities         *identityRegistry
}

func (s *SupplierService) SetSettingService(settingService *SettingService) {
	if s == nil {
		return
	}
	s.settingService = settingService
}

func NewSupplierService(supplierRepo SupplierRepository, accountRepo SupplierAccountRepository, groupRepo GroupRepository, proxyRepo ProxyRepository, userService *UserService, accountTestService *AccountTestService, optionalBillingService ...*BillingService) *SupplierService {
	var billingService *BillingService
	if len(optionalBillingService) > 0 {
		billingService = optionalBillingService[0]
	}
	testSecret := []byte(rand.Text())
	return &SupplierService{
		supplierRepo:       supplierRepo,
		accountRepo:        accountRepo,
		groupRepo:          groupRepo,
		proxyRepo:          proxyRepo,
		userService:        userService,
		accountTestService: accountTestService,
		billingService:     billingService,
		testTokenSecret:    testSecret,
	}
}

func (s *SupplierService) ApplyProfile(ctx context.Context, userID int64, input SupplierProfileInput) (*SupplierProfile, error) {
	accountSubmissionEnabled := false
	existing, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil && !infraerrors.IsNotFound(err) {
		return nil, err
	}
	if existing != nil {
		accountSubmissionEnabled = supplierAccountSubmissionEnabled(existing)
	}
	profile := &SupplierProfile{
		UserID:                   userID,
		CompanyName:              strings.TrimSpace(input.CompanyName),
		ContactName:              strings.TrimSpace(input.ContactName),
		ContactEmail:             strings.TrimSpace(input.ContactEmail),
		ContactPhone:             strings.TrimSpace(input.ContactPhone),
		Notes:                    strings.TrimSpace(input.Notes),
		SettlementConfig:         input.SettlementConfig,
		Status:                   SupplierStatusPending,
		AccountSubmissionEnabled: accountSubmissionEnabled,
	}
	if profile.CompanyName == "" {
		return nil, infraerrors.BadRequest("SUPPLIER_COMPANY_REQUIRED", "company name is required")
	}
	if err := s.supplierRepo.UpsertProfile(ctx, profile); err != nil {
		return nil, err
	}
	return profile, nil
}

func (s *SupplierService) GetProfileByUserID(ctx context.Context, userID int64) (*SupplierProfile, error) {
	return s.supplierRepo.GetProfileByUserID(ctx, userID)
}

func (s *SupplierService) ListProfiles(ctx context.Context, params pagination.PaginationParams, status string) ([]SupplierProfile, *pagination.PaginationResult, error) {
	return s.supplierRepo.ListProfiles(ctx, params, strings.TrimSpace(status))
}

func (s *SupplierService) ReviewProfile(ctx context.Context, supplierID int64, reviewerID int64, status string, reviewNote string) (*SupplierProfile, error) {
	status = strings.TrimSpace(status)
	if status != SupplierStatusApproved && status != SupplierStatusRejected && status != SupplierStatusPending {
		return nil, ErrSupplierInvalidStatus
	}
	profile, err := s.supplierRepo.UpdateProfileStatus(ctx, supplierID, status, reviewerID, strings.TrimSpace(reviewNote))
	if err != nil {
		return nil, err
	}
	if profile.Status == SupplierStatusApproved {
		if err := s.ensureSupplierMarketplaceGroups(ctx, profile); err != nil {
			return nil, err
		}
	}
	return profile, nil
}

// EnsureSupplyWorkspace gives a first-time contributor a private workspace.
// Existing review decisions and settlement settings are never overwritten.
func (s *SupplierService) EnsureSupplyWorkspace(ctx context.Context, userID int64) (*SupplierProfile, bool, error) {
	profile, enabled, err := s.GetApprovedProfileByUserID(ctx, userID)
	if err != nil || profile != nil {
		return profile, enabled, err
	}
	if err := s.supplierRepo.CreateWorkspaceIfMissing(ctx, userID); err != nil {
		return nil, false, err
	}
	return s.GetApprovedProfileByUserID(ctx, userID)
}

func (s *SupplierService) GetApprovedProfileByUserID(ctx context.Context, userID int64) (*SupplierProfile, bool, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		if infraerrors.IsNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if !supplierAccountSubmissionEnabled(profile) {
		return profile, false, nil
	}
	return profile, true, nil
}

func supplierAccountSubmissionEnabled(profile *SupplierProfile) bool {
	if profile == nil {
		return false
	}
	return profile.Status == SupplierStatusApproved || (profile.Status == SupplierStatusPending && profile.AccountSubmissionEnabled)
}

type SupplierPoolAccount struct {
	Account
	Pricing []SupplierAccountPricingRevision
}

func (s *SupplierService) ListMyAccounts(ctx context.Context, userID int64, params pagination.PaginationParams, filter SupplierPoolFilter) ([]SupplierPoolAccount, *pagination.PaginationResult, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	accounts, page, err := s.accountRepo.ListBySupplier(ctx, profile.ID, params, filter)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]int64, len(accounts))
	for i := range accounts {
		ids[i] = accounts[i].ID
	}
	var pricing map[int64][]SupplierAccountPricingRevision
	if filter.IncludePricing && len(ids) > 0 {
		pricing, err = s.supplierRepo.PoolPricing(ctx, profile.ID, ids)
		if err != nil {
			return nil, nil, err
		}
	}
	return joinSupplyPricing(accounts, pricing), page, nil
}

func joinSupplyPricing(accounts []Account, pricing map[int64][]SupplierAccountPricingRevision) []SupplierPoolAccount {
	items := make([]SupplierPoolAccount, len(accounts))
	for i := range accounts {
		items[i] = SupplierPoolAccount{Account: accounts[i], Pricing: pricing[accounts[i].ID]}
	}
	return items
}

func (s *SupplierService) ListSupplierAccounts(ctx context.Context, params pagination.PaginationParams, filters SupplierAccountListFilters) ([]SupplierPoolAccount, *pagination.PaginationResult, error) {
	filters.OwnerType = AccountOwnerTypeSupplier
	filters.ApprovalStatus = normalizeSupplierAccountApprovalStatus(filters.ApprovalStatus)
	accounts, page, err := s.accountRepo.ListSupplierAccounts(ctx, params, filters)
	if err != nil || len(accounts) == 0 {
		return nil, page, err
	}
	ids := make([]int64, len(accounts))
	for i := range accounts {
		ids[i] = accounts[i].ID
	}
	pricing, err := s.supplierRepo.AdminPoolPricing(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	return joinSupplyPricing(accounts, pricing), page, nil
}

func (s *SupplierService) ListSuggestionGroups(ctx context.Context, platform string) ([]Group, error) {
	platform = strings.TrimSpace(platform)
	if platform != "" {
		return s.groupRepo.ListActiveByPlatform(ctx, platform)
	}
	return s.groupRepo.ListActive(ctx)
}

func (s *SupplierService) ListSuggestionProxies(ctx context.Context) ([]Proxy, error) {
	if s.proxyRepo == nil {
		return []Proxy{}, nil
	}
	return s.proxyRepo.ListActive(ctx)
}

func (s *SupplierService) ListDefaultModels(platform string, accountType string) ([]string, error) {
	switch strings.TrimSpace(platform) {
	case PlatformOpenAI:
		models := make([]string, 0, len(openai.DefaultModels))
		for _, model := range openai.DefaultModels {
			models = append(models, model.ID)
		}
		return models, nil
	case PlatformGemini:
		models := make([]string, 0, len(geminicli.DefaultModels))
		for _, model := range geminicli.DefaultModels {
			models = append(models, model.ID)
		}
		return models, nil
	case PlatformAnthropic:
		if strings.TrimSpace(accountType) == AccountTypeBedrock {
			models := make([]string, 0, len(domain.DefaultBedrockModelMapping))
			for model := range domain.DefaultBedrockModelMapping {
				models = append(models, model)
			}
			return normalizeSupportedModels(models), nil
		}
		models := make([]string, 0, len(claude.DefaultModels))
		for _, model := range claude.DefaultModels {
			models = append(models, model.ID)
		}
		return models, nil
	default:
		return nil, supplierAccountInvalid("unsupported account platform")
	}
}

func (s *SupplierService) TestSupplierAccount(c *gin.Context, userID int64, input SupplierAccountPretestInput) (*SupplierAccountPretestResult, error) {
	return s.testSupply(c, userID, "create", 0, input)
}

func (s *SupplierService) testSupply(c *gin.Context, userID int64, operation string, accountID int64, input SupplierAccountPretestInput) (*SupplierAccountPretestResult, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(c.Request.Context(), userID)
	if err != nil {
		return nil, err
	}
	if !supplierAccountSubmissionEnabled(profile) {
		return nil, infraerrors.Forbidden("SUPPLIER_NOT_APPROVED", "supplier account submission is not approved")
	}
	if err := s.prepareSupplyInput(c.Request.Context(), userID, &input.SupplierAccountInput); err != nil {
		return nil, err
	}
	input.SupplierAccountInput = sanitizeSupplierAccountInput(input.SupplierAccountInput)
	if err := validateSupplierAccountInput(input.SupplierAccountInput); err != nil {
		return nil, err
	}
	models, err := validateAndNormalizeSupplierModels(input.SupportedModels)
	if err != nil {
		return nil, err
	}
	if s.accountTestService == nil {
		return nil, infraerrors.ServiceUnavailable("SUPPLIER_ACCOUNT_TEST_UNAVAILABLE", "account test service is unavailable")
	}
	// 只测一个已授权的代表模型。旧客户端沿用首个模型，签名仍绑定完整的报价范围。
	testModel := models[0]
	if requested := strings.TrimSpace(input.TestModel); requested != "" {
		if input.Platform != PlatformAntigravity || input.Type != AccountTypeOAuth || !slices.Contains(models, requested) {
			return nil, infraerrors.BadRequest("SUPPLIER_TEST_MODEL_INVALID", "请选择已勾选的 Antigravity 模型进行检测")
		}
		testModel = requested
	}
	account := supplierInputToTransientAccount(input.SupplierAccountInput, profile.ID)
	var assignedSystemProxyID int64
	if input.ProxyMode == SupplyProxyModeSystem && input.Platform == PlatformAntigravity && input.Type == AccountTypeOAuth {
		assignedSystemProxyID = input.resolvedProxy.ID
	} else if input.ProxyMode == SupplyProxyModeSystem && input.ConnectionKind != "oauth" && input.Type != AccountTypeOAuth {
		keyChanged := s.supplierAccountKeyChanged(input.existingAccount, input.SupplierAccountInput)
		sysProxyID, sysProxy, pickErr := s.resolveSupplierSystemProxy(c.Request.Context(), input.Platform, input.existingAccount, nil, keyChanged)
		if pickErr != nil {
			return nil, pickErr
		}
		if sysProxyID != nil && sysProxy != nil {
			assignedSystemProxyID = *sysProxyID
			account.ProxyID = sysProxyID
			account.Proxy = sysProxy
		}
	}
	if err := s.runSupplierPretest(c, account, testModel, "", ""); err != nil {
		return nil, err
	}
	now := time.Now()
	expiresAt := now.Add(supplierTestTokenTTL)
	token, err := s.signSupplierTestToken(supplierTestTokenPayload{
		SupplierID: profile.ID,
		Operation:  operation,
		AccountID:  accountID,
		Platform:   strings.TrimSpace(input.Platform),
		Type:       strings.TrimSpace(input.Type),
		SupplyMode: input.SupplyMode, SupplyChannel: input.SupplyChannel, CatalogRevision: input.CatalogRevision,
		CredentialsHash: supplierCredentialsHash(input.Credentials),
		ProxyHash:       supplierProxyHash(input.ProxyMode, input.resolvedProxy),
		AssignedProxyID: assignedSystemProxyID,
		SupportedModels: models,
		IssuedAtUnix:    now.Unix(),
		ExpiresAtUnix:   expiresAt.Unix(),
	})
	if err != nil {
		return nil, err
	}
	return &SupplierAccountPretestResult{TestToken: token, ExpiresAt: expiresAt, Models: []string{testModel}, TestedAt: now}, nil
}

func (s *SupplierService) runSupplierPretest(c *gin.Context, account *Account, model string, prompt string, mode string) error {
	w := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(w)
	ginCtx.Request = (&http.Request{}).WithContext(c.Request.Context())
	err := s.accountTestService.TestAccountConnectionWithAccount(ginCtx, account, model, prompt, mode)
	if errors.Is(err, errAntigravityClientVersion) {
		return errAntigravityClientVersion
	}
	if errors.Is(err, errSupplyAntigravityRateLimited) {
		return errSupplyAntigravityRateLimited.WithMetadata(map[string]string{"model": model})
	}
	if errors.Is(err, errSupplyAntigravityForbidden) {
		return errSupplyAntigravityForbidden
	}
	_, errMsg := parseTestSSEOutput(w.Body.String())
	if err != nil || strings.TrimSpace(errMsg) != "" {
		// 上游错误可能包含请求头或原始授权内容，不向浏览器转发；系统代理失败时不暴露后台代理细节。
		if isSupplierOwnedProxy(account) {
			return infraerrors.BadRequest("SUPPLIER_ACCOUNT_TEST_FAILED", fmt.Sprintf("模型 %s 验证失败，请检查自定义代理配置、服务授权、额度和模型权限", model))
		}
		return infraerrors.BadRequest("SUPPLIER_ACCOUNT_TEST_FAILED", fmt.Sprintf("模型 %s 验证失败，请检查服务授权、额度和模型权限", model))
	}
	return nil
}

func canRenewSupplyAPI(account *Account, input SupplierAccountInput) bool {
	if account.OwnerType != AccountOwnerTypeSupplier || account.ApprovalStatus != AccountApprovalStatusApproved ||
		account.Type != input.Type || account.Platform != input.Platform || account.SupplyMode() != input.SupplyMode ||
		account.SupplyChannel() != input.SupplyChannel {
		return false
	}
	return account.Type == AccountTypeAPIKey || (account.IsSupplyOAuth() &&
		input.SupplyMode == SupplyModeSubscription && input.ConnectionKind == "oauth" && input.OAuthGrantID != "")
}

func (s *SupplierService) TestSupplierAccountUpdate(c *gin.Context, userID int64, accountID int64, input SupplierAccountPretestInput) (*SupplierAccountPretestResult, error) {
	_, account, err := s.getOwnedSupplierAccount(c.Request.Context(), userID, accountID)
	if err != nil {
		return nil, err
	}
	if account.ApprovalStatus != AccountApprovalStatusReturned && !canRenewSupplyAPI(account, input.SupplierAccountInput) {
		return nil, ErrSupplierAccountDenied
	}
	input.legacyRenewal = account.SupplyChannel() == "" && account.SupplyMode() == ""
	input.existingAccount = account
	if isSupplierOwnedProxy(account) {
		input.existingProxyID = account.ProxyID
		input.existingProxy = account.Proxy
	}
	return s.testSupply(c, userID, "update", accountID, input)
}

func (s *SupplierService) CreateSupplierAccount(ctx context.Context, userID int64, input SupplierAccountInput) (*Account, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !supplierAccountSubmissionEnabled(profile) {
		return nil, infraerrors.Forbidden("SUPPLIER_NOT_APPROVED", "supplier account submission is not approved")
	}
	if err := s.prepareSupplyInput(ctx, userID, &input); err != nil {
		return nil, err
	}
	input = sanitizeSupplierAccountInput(input)
	if err := validateSupplierAccountInput(input); err != nil {
		return nil, err
	}
	models, err := validateAndNormalizeSupplierModels(input.SupportedModels)
	if err != nil {
		return nil, err
	}
	testedAt, assignedProxyID, err := s.validateSupplierTestTokenWithProxy(profile.ID, "create", 0, input, models)
	if err != nil {
		return nil, err
	}
	priority := 50
	if err := s.validateSupplierAccountSuggestions(ctx, input); err != nil {
		return nil, err
	}
	var resolvedProxyID *int64
	var resolvedProxyEntity *Proxy
	if input.ProxyMode == SupplyProxyModeCustom && input.resolvedProxy != nil {
		resolvedProxyID, resolvedProxyEntity, err = s.resolveOrCreateSupplierProxy(ctx, profile.ID, input.resolvedProxy)
		if err != nil {
			return nil, err
		}
	} else if input.ProxyMode == SupplyProxyModeSystem && input.Platform == PlatformAntigravity && input.Type == AccountTypeOAuth {
		resolvedProxyEntity = input.resolvedProxy
		resolvedProxyID = assignedProxyID
	} else if input.ProxyMode == SupplyProxyModeSystem && input.ConnectionKind != "oauth" && input.Type != AccountTypeOAuth {
		resolvedProxyID, resolvedProxyEntity, err = s.resolveSupplierSystemProxy(ctx, input.Platform, nil, assignedProxyID, false)
		if err != nil {
			return nil, err
		}
	}
	expiresAt := unixSecondsPtrToTime(input.ExpiresAt)
	now := time.Now()
	// 直通入池（无需审核）：默认进入候选池（approved + schedulable=false），
	// 若管理员开启自动直通调度池，则直接加入该平台统一调度池（schedulable=true）。
	schedulable := false
	var groupIDs []int64
	if (input.Type == AccountTypeAPIKey || input.oauthGrant != nil && input.SupplyMode == SupplyModeSubscription) && !input.requireReview && s.settingService != nil && s.settingService.IsSupplierAutoDispatchEnabled(ctx) {
		unifiedGroups, groupErr := defaultUnifiedPoolGroupIDByPlatform(ctx, s.groupRepo, strings.TrimSpace(input.Platform))
		if groupErr == nil && len(unifiedGroups) > 0 {
			schedulable = true
			groupIDs = unifiedGroups
		}
	}
	account := &Account{
		Name:                 strings.TrimSpace(input.Name),
		Notes:                normalizeAccountNotes(input.Notes),
		Platform:             strings.TrimSpace(input.Platform),
		Type:                 strings.TrimSpace(input.Type),
		Credentials:          input.Credentials,
		Extra:                input.Extra,
		ProxyID:              resolvedProxyID,
		Proxy:                resolvedProxyEntity,
		Concurrency:          DefaultConcurrency,
		LoadFactor:           nil,
		Priority:             priority,
		Status:               StatusActive,
		OwnerType:            AccountOwnerTypeSupplier,
		SupplierID:           &profile.ID,
		ApprovalStatus:       AccountApprovalStatusApproved,
		ApprovedAt:           &now,
		Schedulable:          schedulable,
		AutoPauseOnExpired:   true,
		ExpiresAt:            expiresAt,
		GroupIDs:             groupIDs,
		SupportedModels:      models,
		SupplierTestedAt:     &testedAt,
		SupplierTestedModels: models[:1],
	}
	if input.AutoPauseOnExpired != nil {
		account.AutoPauseOnExpired = *input.AutoPauseOnExpired
	}
	if err := s.protectSubmission(ctx, userID, input, account); err != nil {
		return nil, err
	}
	if err := s.accountRepo.SubmitSupply(ctx, account, nil); err != nil {
		return nil, err
	}
	return account, nil
}

func (s *SupplierService) UpdateSupplierAccount(ctx context.Context, userID int64, accountID int64, input SupplierAccountInput) (*Account, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !supplierAccountSubmissionEnabled(profile) {
		return nil, infraerrors.Forbidden("SUPPLIER_NOT_APPROVED", "supplier account submission is not approved")
	}
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if account.SupplierID == nil || *account.SupplierID != profile.ID {
		return nil, ErrSupplierAccountDenied
	}
	input.legacyRenewal = account.SupplyChannel() == "" && account.SupplyMode() == ""
	input.existingAccount = account
	if isSupplierOwnedProxy(account) {
		input.existingProxyID = account.ProxyID
		input.existingProxy = account.Proxy
	}
	if err := s.prepareSupplyInput(ctx, userID, &input); err != nil {
		return nil, err
	}
	input = sanitizeSupplierAccountInput(input)
	if err := validateSupplierAccountInput(input); err != nil {
		return nil, err
	}
	models, err := validateAndNormalizeSupplierModels(input.SupportedModels)
	if err != nil {
		return nil, err
	}
	renew := canRenewSupplyAPI(account, input)
	if account.ApprovalStatus != AccountApprovalStatusReturned && !renew {
		return nil, infraerrors.Forbidden("SUPPLIER_ACCOUNT_EDIT_LOCKED", "supplier account must be returned before it can be edited")
	}
	testedAt, assignedProxyID, err := s.validateSupplierTestTokenWithProxy(profile.ID, "update", accountID, input, models)
	if err != nil {
		return nil, err
	}
	keyChanged := input.replacingRT || s.supplierAccountKeyChanged(account, input)
	account.ProxyKeyReplaced = keyChanged
	if renew {
		if input.requireReview {
			// Renewing a conditional grant can change eligibility. Park it in the
			// same transaction, before any new requests use the replacement.
			account.Schedulable = false
		}
		if input.SupplyMode != "" && account.GetCredential("base_url") != input.Credentials["base_url"] {
			return nil, supplierAccountInvalid("更换渠道或资源地址请重新接入")
		}
		if account.ExpiresAt != nil && input.ExpiresAt == nil {
			return nil, supplierAccountInvalid("请明确选择新的授权截止时间")
		}
		switch input.ProxyMode {
		case SupplyProxyModeCustom:
			pid, pEntity, err := s.resolveOrCreateSupplierProxy(ctx, profile.ID, input.resolvedProxy)
			if err != nil {
				return nil, err
			}
			account.ProxyID = pid
			account.Proxy = pEntity
		case SupplyProxyModeKeep:
			// Preserve existing supplier proxy binding.
		default:
			if input.Platform == PlatformAntigravity && input.Type == AccountTypeOAuth {
				account.ProxyID, account.Proxy = assignedProxyID, input.resolvedProxy
			} else if input.ConnectionKind == "oauth" || input.Type == AccountTypeOAuth {
				if isSupplierOwnedProxy(account) {
					account.ProxyID = nil
					account.Proxy = nil
				}
			} else {
				pid, pEntity, err := s.resolveSupplierSystemProxy(ctx, input.Platform, account, assignedProxyID, keyChanged)
				if err != nil {
					return nil, err
				}
				if pid != nil && pEntity != nil {
					account.ProxyID = pid
					account.Proxy = pEntity
				} else if isSupplierOwnedProxy(account) {
					account.ProxyID = nil
					account.Proxy = nil
				}
			}
		}
		account.ExpiresAt = unixSecondsPtrToTime(input.ExpiresAt)
		account.Credentials = input.Credentials
		account.Extra = input.Extra
		account.SupportedModels = models
		account.SupplierTestedAt = &testedAt
		account.SupplierTestedModels = models[:1]
		if err := s.protectSubmission(ctx, userID, input, account); err != nil {
			return nil, err
		}
		if err := s.accountRepo.RenewSupplyAPI(ctx, account); err != nil {
			return nil, err
		}
		return s.accountRepo.GetByID(ctx, account.ID)
	}
	now := time.Now()
	account.Name = strings.TrimSpace(input.Name)
	account.Notes = normalizeAccountNotes(input.Notes)
	account.Platform = strings.TrimSpace(input.Platform)
	account.Type = strings.TrimSpace(input.Type)
	account.Credentials = input.Credentials
	account.Extra = input.Extra
	switch input.ProxyMode {
	case SupplyProxyModeCustom:
		pid, pEntity, err := s.resolveOrCreateSupplierProxy(ctx, profile.ID, input.resolvedProxy)
		if err != nil {
			return nil, err
		}
		account.ProxyID = pid
		account.Proxy = pEntity
	case SupplyProxyModeKeep:
		// Preserve existing supplier proxy binding.
	default:
		if input.Platform == PlatformAntigravity && input.Type == AccountTypeOAuth {
			account.ProxyID, account.Proxy = assignedProxyID, input.resolvedProxy
		} else if input.ConnectionKind == "oauth" || input.Type == AccountTypeOAuth {
			account.ProxyID = nil
			account.Proxy = nil
		} else {
			pid, pEntity, err := s.resolveSupplierSystemProxy(ctx, input.Platform, account, assignedProxyID, keyChanged)
			if err != nil {
				return nil, err
			}
			account.ProxyID = pid
			account.Proxy = pEntity
		}
	}
	account.LoadFactor = nil
	account.Priority = 50
	if err := s.validateSupplierAccountSuggestions(ctx, input); err != nil {
		return nil, err
	}
	account.ExpiresAt = unixSecondsPtrToTime(input.ExpiresAt)
	account.AutoPauseOnExpired = true
	account.GroupIDs = nil
	account.ApprovalStatus = AccountApprovalStatusApproved
	account.ApprovedAt = &now
	account.Schedulable = false
	if (input.Type == AccountTypeAPIKey || input.oauthGrant != nil && input.SupplyMode == SupplyModeSubscription) && !input.requireReview && s.settingService != nil && s.settingService.IsSupplierAutoDispatchEnabled(ctx) {
		if unifiedGroups, groupErr := defaultUnifiedPoolGroupIDByPlatform(ctx, s.groupRepo, account.Platform); groupErr == nil && len(unifiedGroups) > 0 {
			account.Schedulable = true
			account.GroupIDs = unifiedGroups
		}
	}
	account.RejectReason = ""
	account.SupportedModels = models
	account.SupplierTestedAt = &testedAt
	account.SupplierTestedModels = models[:1]
	account.SupplierEditRequestStatus = ""
	account.SupplierEditRequestReason = ""
	account.SupplierEditRequestReviewNote = ""
	account.SupplierEditRequestedAt = nil
	account.SupplierEditRequestReviewedAt = nil
	account.SupplierEditRequestReviewedBy = nil
	if err := s.protectSubmission(ctx, userID, input, account); err != nil {
		return nil, err
	}
	if err := s.accountRepo.SubmitSupply(ctx, account, nil); err != nil {
		return nil, err
	}
	return account, nil
}

// GetDefaultPricing 读取管理员统一配置的平台供号结算单价。
func (s *SupplierService) GetDefaultPricing(ctx context.Context) ([]ChannelModelPricing, error) {
	return s.settingService.GetSupplierDefaultPricing(ctx)
}

// SetDefaultPricing 更新管理员统一配置的平台供号结算单价。
func (s *SupplierService) SetDefaultPricing(ctx context.Context, pricing []ChannelModelPricing) ([]ChannelModelPricing, error) {
	if s.settingService == nil {
		return nil, infraerrors.ServiceUnavailable("SETTING_SERVICE_UNAVAILABLE", "setting service unavailable")
	}
	normalized, err := normalizeSupplierDefaultPricing(pricing)
	if err != nil {
		return nil, err
	}
	if err := s.settingService.SetSupplierDefaultPricing(ctx, normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

// GetPoolPolicy 获取供号入池策略（候选池 vs 直通调度池）。
func (s *SupplierService) GetPoolPolicy(ctx context.Context) (*SupplierPoolPolicy, error) {
	if s.settingService == nil {
		return &SupplierPoolPolicy{AutoDispatch: false}, nil
	}
	return &SupplierPoolPolicy{AutoDispatch: s.settingService.IsSupplierAutoDispatchEnabled(ctx)}, nil
}

// SetPoolPolicy 更新供号入池策略。
func (s *SupplierService) SetPoolPolicy(ctx context.Context, policy SupplierPoolPolicy) (*SupplierPoolPolicy, error) {
	if s.settingService == nil {
		return nil, infraerrors.ServiceUnavailable("SETTING_SERVICE_UNAVAILABLE", "setting service unavailable")
	}
	if err := s.settingService.SetSupplierAutoDispatchEnabled(ctx, policy.AutoDispatch); err != nil {
		return nil, err
	}
	return &SupplierPoolPolicy{AutoDispatch: policy.AutoDispatch}, nil
}

// Build the complete change set before writing. The repository rechecks each
// version under lock and commits the batch, memberships and outbox together.
func (s *SupplierService) DispatchAccounts(ctx context.Context, reviewerID int64, input SupplierPoolDispatchInput) (int, error) {
	if input.RateMultiplier != nil && *input.RateMultiplier < 0 {
		return 0, infraerrors.BadRequest("SUPPLIER_RATE_INVALID", "倍率不能为负数")
	}
	return s.changeSupplyPool(ctx, input.AccountIDs, func(a *Account) error {
		if err := s.checkSupplyDispatch(ctx, a); err != nil {
			return err
		}
		if a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now()) {
			return infraerrors.BadRequest("SUPPLY_EXPIRED", fmt.Sprintf("账号 #%d 授权已过期，请通知用户重新授权", a.ID))
		}
		if a.Status != StatusActive {
			return infraerrors.BadRequest("SUPPLIER_INACTIVE", fmt.Sprintf("账号 #%d 当前已停用或异常", a.ID))
		}
		if a.IsAntigravitySubscriptionFallback() {
			if len(a.GroupIDs) == 0 || a.GetCredential("api_key") == "" || a.GetExtraString("fallback_tested_at") == "" {
				return infraerrors.BadRequest("FALLBACK_NOT_READY", "请先绑定调度组并通过兜底账号连通性检测")
			}
			a.Schedulable = true
			return nil
		}
		if a.SupplyMode() != "" {
			// Quoted supplies always use the platform's routing pool. Neither
			// the selected pool nor a negotiated multiplier sets their price.
			groups, err := defaultUnifiedPoolGroupIDByPlatform(ctx, s.groupRepo, a.Platform)
			if err != nil {
				return err
			}
			a.GroupIDs = groups
			a.RateMultiplier = floatPtr(1)
		} else if len(input.GroupIDs) > 0 {
			a.GroupIDs = nil
			for _, id := range input.GroupIDs {
				group, err := s.groupRepo.GetByID(ctx, id)
				if err != nil {
					return err
				}
				if group == nil || !group.IsActive() || group.Platform != a.Platform {
					return ErrSupplierDefaultGroupMissing
				}
				if !slices.Contains(a.GroupIDs, id) {
					a.GroupIDs = append(a.GroupIDs, id)
				}
			}
		}
		if len(a.GroupIDs) == 0 {
			groups, err := defaultUnifiedPoolGroupIDByPlatform(ctx, s.groupRepo, a.Platform)
			if err != nil {
				return err
			}
			a.GroupIDs = groups
		}
		if len(a.GroupIDs) == 0 {
			groups, err := supplierOwnedGroupIDByPlatform(ctx, s.groupRepo, *a.SupplierID, a.Platform)
			if err != nil {
				return err
			}
			a.GroupIDs = groups
		}
		if len(a.GroupIDs) == 0 {
			return ErrSupplierDefaultGroupMissing
		}
		a.Schedulable = true
		if reviewerID > 0 {
			a.ApprovedBy = &reviewerID
		}
		if input.Priority != nil {
			a.Priority = *input.Priority
		}
		if input.RateMultiplier != nil && a.SupplyMode() == "" {
			a.RateMultiplier = input.RateMultiplier
		}
		return nil
	})
}

func (s *SupplierService) ParkAccounts(ctx context.Context, input SupplierPoolParkInput) (int, error) {
	return s.changeSupplyPool(ctx, input.AccountIDs, func(a *Account) error { a.Schedulable = false; return nil })
}

func (s *SupplierService) changeSupplyPool(ctx context.Context, ids []int64, prepare func(*Account) error) (int, error) {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 || ids[0] <= 0 {
		return 0, infraerrors.BadRequest("ACCOUNT_IDS_REQUIRED", "请选择有效账号")
	}
	changes := make([]*Account, 0, len(ids))
	for _, id := range ids {
		a, err := s.accountRepo.GetByID(ctx, id)
		if err != nil {
			return 0, err
		}
		if a.ApprovalStatus != AccountApprovalStatusApproved ||
			(!a.IsAntigravitySubscriptionFallback() && (a.OwnerType != AccountOwnerTypeSupplier || a.SupplierID == nil)) {
			return 0, ErrSupplierAccountDenied
		}
		if err := prepare(a); err != nil {
			return 0, err
		}
		changes = append(changes, a)
	}
	if err := s.accountRepo.ChangeSupplyPool(ctx, changes); err != nil {
		return 0, err
	}
	return len(changes), nil
}

func normalizeSupplierAccountApprovalStatus(status string) string {
	switch strings.TrimSpace(status) {
	case AccountApprovalStatusPending:
		return AccountApprovalStatusPending
	case AccountApprovalStatusApproved:
		return AccountApprovalStatusApproved
	case AccountApprovalStatusRejected:
		return AccountApprovalStatusRejected
	case AccountApprovalStatusReturned:
		return AccountApprovalStatusReturned
	default:
		return ""
	}
}

func validateSupplierAccountInput(input SupplierAccountInput) error {
	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Platform) == "" || strings.TrimSpace(input.Type) == "" {
		return supplierAccountInvalid("account name, platform, and type are required")
	}
	if input.oauthGrant != nil {
		// Only prepareSupplyInput can supply this private, verified grant.
		return nil
	}
	credentials := input.Credentials
	if credentials == nil {
		credentials = map[string]any{}
	}
	required, err := requiredCredentialKeys(input.Platform, input.Type, credentials)
	if err != nil {
		return err
	}
	for _, key := range required {
		if !hasCredentialValue(credentials, key) {
			return supplierAccountInvalid("missing required credential: " + key)
		}
	}
	return nil
}

func validateSupplierSettlementPricing(pricing []ChannelModelPricing, supportedModels []string, platform string) ([]ChannelModelPricing, error) {
	if len(pricing) == 0 {
		return nil, supplierPricingInvalid("settlement pricing is required")
	}
	required := make(map[string]struct{}, len(supportedModels))
	for _, model := range supportedModels {
		model = strings.ToLower(strings.TrimSpace(model))
		if model != "" {
			required[model] = struct{}{}
		}
	}
	covered := make(map[string]struct{}, len(required))
	out := make([]ChannelModelPricing, 0, len(pricing))
	hasEffectivePrice := false
	for _, entry := range pricing {
		entry.ID = 0
		entry.ChannelID = 0
		entry.Platform = strings.TrimSpace(entry.Platform)
		if entry.Platform == "" {
			entry.Platform = strings.TrimSpace(platform)
		}
		if entry.Platform != "" && strings.TrimSpace(platform) != "" && entry.Platform != strings.TrimSpace(platform) {
			return nil, supplierPricingInvalid("pricing platform must match account platform")
		}
		if !entry.BillingMode.IsValid() {
			return nil, supplierPricingInvalid("invalid billing mode")
		}
		if entry.BillingMode == "" {
			entry.BillingMode = BillingModeToken
		}
		models := make([]string, 0, len(entry.Models))
		for _, model := range entry.Models {
			model = strings.TrimSpace(model)
			if model == "" {
				continue
			}
			models = append(models, model)
			if _, ok := required[strings.ToLower(model)]; ok {
				covered[strings.ToLower(model)] = struct{}{}
			}
		}
		entry.Models = normalizeSupplierPricingModels(models)
		if len(entry.Models) == 0 {
			return nil, supplierPricingInvalid("pricing models are required")
		}
		if err := validateSupplierPricingEntryPrices(entry); err != nil {
			return nil, err
		}
		if err := ValidateIntervals(entry.Intervals); err != nil {
			return nil, supplierPricingInvalid(err.Error())
		}
		if supplierPricingEntryHasPrice(entry) {
			hasEffectivePrice = true
		}
		out = append(out, entry)
	}
	for model := range required {
		if _, ok := covered[model]; !ok {
			return nil, supplierPricingInvalid("settlement pricing must cover all supported models")
		}
	}
	if !hasEffectivePrice {
		return nil, supplierPricingInvalid("settlement pricing must contain at least one positive price")
	}
	return out, nil
}

func validateSupplierPricingEntryPrices(entry ChannelModelPricing) error {
	prices := []*float64{
		entry.InputPrice,
		entry.OutputPrice,
		entry.CacheWritePrice,
		entry.CacheReadPrice,
		entry.ImageOutputPrice,
		entry.PerRequestPrice,
	}
	for _, value := range prices {
		if value != nil && *value < 0 {
			return supplierPricingInvalid("pricing values must be >= 0")
		}
	}
	return nil
}

func supplierPricingInvalid(message string) error {
	return infraerrors.BadRequest("SUPPLIER_PRICING_INVALID", message)
}

func normalizeSupplierPricingModels(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	return out
}

func supplierPricingEntryHasPrice(entry ChannelModelPricing) bool {
	values := []*float64{
		entry.InputPrice,
		entry.OutputPrice,
		entry.CacheWritePrice,
		entry.CacheReadPrice,
		entry.ImageOutputPrice,
		entry.PerRequestPrice,
	}
	for _, value := range values {
		if value != nil && *value > 0 {
			return true
		}
	}
	for _, interval := range entry.Intervals {
		for _, value := range []*float64{
			interval.InputPrice,
			interval.OutputPrice,
			interval.CacheWritePrice,
			interval.CacheReadPrice,
			interval.PerRequestPrice,
		} {
			if value != nil && *value > 0 {
				return true
			}
		}
	}
	return false
}

func requiredCredentialKeys(platform string, accountType string, credentials map[string]any) ([]string, error) {
	switch strings.TrimSpace(platform) {
	case PlatformAnthropic:
		switch strings.TrimSpace(accountType) {
		case AccountTypeOAuth, AccountTypeSetupToken:
			return []string{"access_token"}, nil
		case AccountTypeAPIKey:
			return []string{"api_key"}, nil
		case AccountTypeBedrock:
			if strings.TrimSpace(credentialString(credentials, "auth_mode")) == "apikey" {
				return []string{"auth_mode", "api_key"}, nil
			}
			return []string{"aws_access_key_id", "aws_secret_access_key"}, nil
		case AccountTypeServiceAccount:
			return []string{"service_account_json"}, nil
		default:
			return nil, supplierAccountInvalid("unsupported anthropic account type")
		}
	case PlatformOpenAI:
		switch strings.TrimSpace(accountType) {
		case AccountTypeOAuth:
			return []string{"access_token"}, nil
		case AccountTypeAPIKey:
			return []string{"api_key"}, nil
		default:
			return nil, supplierAccountInvalid("unsupported openai account type")
		}
	case PlatformGemini:
		switch strings.TrimSpace(accountType) {
		case AccountTypeAPIKey:
			return []string{"api_key"}, nil
		case AccountTypeOAuth:
			return []string{"access_token"}, nil
		case AccountTypeServiceAccount:
			return []string{"service_account_json"}, nil
		default:
			return nil, supplierAccountInvalid("unsupported gemini account type")
		}
	default:
		return nil, supplierAccountInvalid("unsupported account platform")
	}
}

func supplierAccountInvalid(message string) error {
	return infraerrors.BadRequest("SUPPLIER_ACCOUNT_INVALID", message)
}

func sanitizeSupplierAccountInput(input SupplierAccountInput) SupplierAccountInput {
	input.ProxyID = nil
	input.GroupIDs = nil
	input.LoadFactor = nil
	input.Priority = 50
	if input.Credentials != nil {
		delete(input.Credentials, "model_mapping")
		delete(input.Credentials, "compact_model_mapping")
	}
	return input
}

func (s *SupplierService) validateSupplierAccountSuggestions(ctx context.Context, input SupplierAccountInput) error {
	if input.LoadFactor != nil && *input.LoadFactor > 10000 {
		return infraerrors.BadRequest("SUPPLIER_LOAD_FACTOR_INVALID", "load_factor must be <= 10000")
	}
	if len(input.GroupIDs) > 0 {
		if err := validateSupplierGroupIDs(ctx, s.groupRepo, input.GroupIDs); err != nil {
			return err
		}
		for _, groupID := range input.GroupIDs {
			group, err := s.groupRepo.GetByID(ctx, groupID)
			if err != nil {
				return err
			}
			if group == nil || group.Status != StatusActive {
				return infraerrors.BadRequest("SUPPLIER_GROUP_INVALID", "group is not active")
			}
		}
	}
	if input.ProxyID != nil {
		if *input.ProxyID <= 0 {
			return infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "invalid proxy id")
		}
		if s.proxyRepo == nil {
			return infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "proxy is not available")
		}
		proxy, err := s.proxyRepo.GetByID(ctx, *input.ProxyID)
		if err != nil {
			return err
		}
		if proxy == nil || !proxy.IsActive() {
			return infraerrors.BadRequest("SUPPLIER_PROXY_INVALID", "proxy is not active")
		}
	}
	return nil
}

const supplierModelLimit = 50

func validateAndNormalizeSupplierModels(models []string) ([]string, error) {
	normalized := normalizeSupportedModels(models)
	if len(normalized) == 0 {
		return nil, infraerrors.BadRequest("SUPPLIER_MODELS_REQUIRED", "at least one supported model is required")
	}
	if len(normalized) > supplierModelLimit {
		return nil, infraerrors.BadRequest("SUPPLIER_MODELS_TOO_MANY", fmt.Sprintf("最多选择 %d 个模型", supplierModelLimit))
	}
	return normalized, nil
}

func normalizeSupportedModels(models []string) []string {
	if len(models) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(models))
	seen := make(map[string]struct{}, len(models))
	for _, model := range models {
		trimmed := strings.TrimSpace(model)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// A new custom proxy has no database ID until the supplier submits the account.
const transientSupplierProxyID int64 = -1

func supplierInputToTransientAccount(input SupplierAccountInput, supplierID int64) *Account {
	account := &Account{
		supplyPreflight:    input.oauthGrant,
		SupportedModels:    input.SupportedModels,
		ID:                 0,
		Name:               strings.TrimSpace(input.Name),
		Notes:              normalizeAccountNotes(input.Notes),
		Platform:           strings.TrimSpace(input.Platform),
		Type:               strings.TrimSpace(input.Type),
		Credentials:        input.Credentials,
		Extra:              input.Extra,
		Concurrency:        DefaultConcurrency,
		Priority:           50,
		Status:             StatusActive,
		OwnerType:          AccountOwnerTypeSupplier,
		SupplierID:         &supplierID,
		ApprovalStatus:     AccountApprovalStatusPending,
		Schedulable:        false,
		AutoPauseOnExpired: true,
		ExpiresAt:          unixSecondsPtrToTime(input.ExpiresAt),
	}
	if input.resolvedProxy != nil {
		transientProxyID := transientSupplierProxyID
		if input.resolvedProxy.ID > 0 {
			transientProxyID = input.resolvedProxy.ID
		}
		cp := *input.resolvedProxy
		account.ProxyID = &transientProxyID
		account.Proxy = &cp
	}
	return account
}

func (s *SupplierService) readExistingSupplierAPIKey(account *Account) string {
	if account == nil || account.Type != AccountTypeAPIKey {
		return ""
	}
	if s != nil && s.vault != nil {
		if key := s.vault.revealSupplyKeyForComparison(account); key != "" {
			return key
		}
	}
	if key := strings.TrimSpace(account.GetCredential("api_key")); key != "" {
		return key
	}
	return strings.TrimSpace(credentialString(account.Credentials, "api_key"))
}

func (s *SupplierService) supplierAccountKeyChanged(account *Account, input SupplierAccountInput) bool {
	if account == nil || account.Type != AccountTypeAPIKey || strings.TrimSpace(input.Type) != AccountTypeAPIKey {
		return false
	}
	oldKey := s.readExistingSupplierAPIKey(account)
	newKey := strings.TrimSpace(credentialString(input.Credentials, "api_key"))
	if oldKey == "" || newKey == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(oldKey), []byte(newKey)) != 1
}

func supplierCredentialsHash(credentials map[string]any) string {
	raw, _ := json.Marshal(normalizeJSONForSigning(credentials))
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func normalizeJSONForSigning(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return value
	}
	return decoded
}

func (s *SupplierService) signSupplierTestToken(payload supplierTestTokenPayload) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, s.testTokenSecret)
	_, _ = mac.Write([]byte(body))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return body + "." + sig, nil
}

func (s *SupplierService) validateSupplierTestToken(supplierID int64, operation string, accountID int64, input SupplierAccountInput, models []string) (time.Time, error) {
	testedAt, _, err := s.validateSupplierTestTokenWithProxy(supplierID, operation, accountID, input, models)
	return testedAt, err
}

func (s *SupplierService) validateSupplierTestTokenWithProxy(supplierID int64, operation string, accountID int64, input SupplierAccountInput, models []string) (time.Time, *int64, error) {
	token := strings.TrimSpace(input.TestToken)
	if token == "" {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_REQUIRED", "test_token is required")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_INVALID", "invalid test_token")
	}
	mac := hmac.New(sha256.New, s.testTokenSecret)
	_, _ = mac.Write([]byte(parts[0]))
	expected := mac.Sum(nil)
	actual, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(expected, actual) {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_INVALID", "invalid test_token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_INVALID", "invalid test_token")
	}
	var payload supplierTestTokenPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_INVALID", "invalid test_token")
	}
	now := time.Now()
	if payload.ExpiresAtUnix <= now.Unix() {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_EXPIRED", "test_token has expired")
	}
	if payload.SupplierID != supplierID || payload.Operation != operation || payload.AccountID != accountID {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_MISMATCH", "test_token does not match this operation")
	}
	if payload.Platform != strings.TrimSpace(input.Platform) || payload.Type != strings.TrimSpace(input.Type) {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_MISMATCH", "test_token does not match account type")
	}
	if payload.SupplyMode != input.SupplyMode || payload.SupplyChannel != input.SupplyChannel || payload.CatalogRevision != input.CatalogRevision {
		return time.Time{}, nil, ErrCatalogChanged
	}
	if payload.CredentialsHash != supplierCredentialsHash(input.Credentials) {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_MISMATCH", "test_token does not match credentials")
	}
	if input.Platform == PlatformAntigravity && input.Type == AccountTypeOAuth && input.ProxyMode == SupplyProxyModeSystem &&
		(input.resolvedProxy == nil || payload.AssignedProxyID <= 0 || payload.AssignedProxyID != input.resolvedProxy.ID) {
		return time.Time{}, nil, errSupplyOAuthExpired
	}
	if payload.ProxyHash != "" && payload.ProxyHash != supplierProxyHash(input.ProxyMode, input.resolvedProxy) {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_MISMATCH", "test_token does not match proxy configuration")
	}
	if !sameStringSlice(payload.SupportedModels, models) {
		return time.Time{}, nil, infraerrors.BadRequest("SUPPLIER_TEST_TOKEN_MISMATCH", "test_token does not match supported models")
	}
	var assignedProxyID *int64
	if payload.AssignedProxyID > 0 {
		pid := payload.AssignedProxyID
		assignedProxyID = &pid
	}
	return time.Unix(payload.IssuedAtUnix, 0), assignedProxyID, nil
}

func sameStringSlice(a []string, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func unixSecondsPtrToTime(value *int64) *time.Time {
	if value == nil || *value <= 0 {
		return nil
	}
	t := time.Unix(*value, 0)
	return &t
}

func hasCredentialValue(credentials map[string]any, key string) bool {
	value, ok := credentials[key]
	if !ok || value == nil {
		return false
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v) != ""
	case map[string]any:
		return len(v) > 0
	default:
		return true
	}
}

func credentialString(credentials map[string]any, key string) string {
	if credentials == nil {
		return ""
	}
	value, ok := credentials[key]
	if !ok || value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

// WithdrawAccount is available even when further submissions are suspended.
func (s *SupplierService) WithdrawAccount(ctx context.Context, userID, accountID int64) error {
	profile, account, err := s.getOwnedSupplierAccount(ctx, userID, accountID)
	if err != nil {
		return err
	}
	if account.OwnerType != AccountOwnerTypeSupplier {
		return ErrSupplierAccountDenied
	}
	return s.accountRepo.WithdrawSupply(ctx, account.ID, profile.ID)
}

func (s *SupplierService) GetUsageSummary(ctx context.Context, userID int64) (*SupplierUsageSummary, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.GetUsageSummary(ctx, profile.ID)
}

func (s *SupplierService) GetDashboardStats(ctx context.Context, userID int64) (*SupplierDashboardStats, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.GetDashboardStats(ctx, profile.ID)
}

func (s *SupplierService) GetDashboardTrend(ctx context.Context, userID int64, startTime, endTime time.Time, granularity string) ([]usagestats.TrendDataPoint, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.GetDashboardTrend(ctx, profile.ID, startTime, endTime, granularity)
}

func (s *SupplierService) GetDashboardModels(ctx context.Context, userID int64, startTime, endTime time.Time) ([]usagestats.ModelStat, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.GetDashboardModels(ctx, profile.ID, startTime, endTime)
}

func (s *SupplierService) ListRecentUsage(ctx context.Context, userID int64, params pagination.PaginationParams, filter SupplierReportFilter) ([]UsageLog, *pagination.PaginationResult, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	return s.supplierRepo.ListRecentUsage(ctx, profile.ID, params, filter)
}

func (s *SupplierService) ListMyPricingRevisions(ctx context.Context, userID int64, accountID int64) ([]SupplierAccountPricingRevision, error) {
	profile, account, err := s.getOwnedSupplierAccount(ctx, userID, accountID)
	if err != nil {
		return nil, err
	}
	if account.SupplierID == nil || *account.SupplierID != profile.ID {
		return nil, ErrSupplierAccountDenied
	}
	return s.supplierRepo.ListPricingRevisions(ctx, accountID)
}

func (s *SupplierService) SubmitPricingChange(ctx context.Context, userID int64, accountID int64, pricing []ChannelModelPricing, submitNote string) (*SupplierAccountPricingRevision, error) {
	profile, account, err := s.getOwnedSupplierAccount(ctx, userID, accountID)
	if err != nil {
		return nil, err
	}
	if account.ApprovalStatus != AccountApprovalStatusApproved {
		return nil, infraerrors.BadRequest("SUPPLIER_ACCOUNT_NOT_APPROVED", "pricing changes require an approved account")
	}
	if err := s.ensureSupplierPricingChangeDailyLimit(ctx, profile.ID); err != nil {
		return nil, err
	}
	if pending, err := s.supplierRepo.GetPendingPricingRevision(ctx, accountID); err == nil && pending != nil {
		return nil, infraerrors.Conflict("SUPPLIER_PRICING_CHANGE_EXISTS", "pricing change is already pending")
	} else if err != nil && !isSupplierPricingNotFound(err) {
		return nil, err
	}
	normalizedPricing, err := validateSupplierSettlementPricing(pricing, account.SupportedModels, account.Platform)
	if err != nil {
		return nil, err
	}
	revision := &SupplierAccountPricingRevision{
		AccountID:    account.ID,
		SupplierID:   profile.ID,
		RevisionKind: SupplierPricingRevisionKindChange,
		Status:       SupplierPricingRevisionStatusPending,
		Pricing:      normalizedPricing,
		SubmitNote:   strings.TrimSpace(submitNote),
	}
	if err := s.supplierRepo.CreatePricingRevision(ctx, revision); err != nil {
		return nil, err
	}
	return revision, nil
}

func (s *SupplierService) ensureSupplierPricingChangeDailyLimit(ctx context.Context, supplierID int64) error {
	now := timezone.Now()
	count, err := s.supplierRepo.CountPricingRevisionsBySupplierAndKindSince(ctx, supplierID, SupplierPricingRevisionKindChange, timezone.StartOfDay(now))
	if err != nil {
		return err
	}
	if count >= 3 {
		return infraerrors.Forbidden("SUPPLIER_PRICING_CHANGE_DAILY_LIMIT", "pricing changes are limited to three times per day")
	}
	return nil
}

func supplierPricingChangeEffectiveAt(submittedAt time.Time) time.Time {
	loc := timezone.Location()
	submittedAt = submittedAt.In(loc)
	sameDay := time.Date(submittedAt.Year(), submittedAt.Month(), submittedAt.Day(), 7, 30, 0, 0, loc)
	if submittedAt.Before(sameDay) {
		return sameDay
	}
	return sameDay.AddDate(0, 0, 1)
}

func supplierPricingChangeApprovedEffectiveAt(submittedAt time.Time, approvedAt time.Time) time.Time {
	scheduledAt := supplierPricingChangeEffectiveAt(submittedAt)
	if approvedAt.After(scheduledAt) {
		return approvedAt
	}
	return scheduledAt
}

func (s *SupplierService) ListAccountPricingRevisions(ctx context.Context, accountID int64) ([]SupplierAccountPricingRevision, error) {
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if account.OwnerType != AccountOwnerTypeSupplier || account.SupplierID == nil {
		return nil, infraerrors.BadRequest("SUPPLIER_ACCOUNT_REQUIRED", "account is not a supplier account")
	}
	return s.supplierRepo.ListPricingRevisions(ctx, accountID)
}

func (s *SupplierService) ApprovePricingRevision(ctx context.Context, revisionID int64, reviewerID int64, reviewNote string) (*SupplierAccountPricingRevision, error) {
	revision, err := s.supplierRepo.GetPricingRevisionByID(ctx, revisionID)
	if err != nil {
		return nil, err
	}
	if revision.RevisionKind != SupplierPricingRevisionKindChange {
		return nil, ErrSupplyReviewChanged
	}
	effectiveAt := supplierPricingChangeApprovedEffectiveAt(revision.CreatedAt, time.Now())
	return s.supplierRepo.ReviewPricingRevision(ctx, revisionID, SupplierPricingRevisionStatusApproved, reviewerID, strings.TrimSpace(reviewNote), &effectiveAt)
}

func (s *SupplierService) RejectPricingRevision(ctx context.Context, revisionID int64, reviewerID int64, reviewNote string) (*SupplierAccountPricingRevision, error) {
	revision, err := s.supplierRepo.GetPricingRevisionByID(ctx, revisionID)
	if err != nil {
		return nil, err
	}
	if revision.RevisionKind != SupplierPricingRevisionKindChange {
		return nil, ErrSupplyReviewChanged
	}
	return s.supplierRepo.ReviewPricingRevision(ctx, revisionID, SupplierPricingRevisionStatusRejected, reviewerID, strings.TrimSpace(reviewNote), nil)
}

func (s *SupplierService) GetModelDefaultPricing(model string) (*ChannelModelPricing, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return nil, infraerrors.BadRequest("MODEL_REQUIRED", "model is required")
	}
	if s.billingService == nil {
		return &ChannelModelPricing{Models: []string{model}, BillingMode: BillingModeToken}, nil
	}
	pricing, err := s.billingService.GetModelPricing(model)
	if err != nil || pricing == nil {
		return &ChannelModelPricing{Models: []string{model}, BillingMode: BillingModeToken}, nil
	}
	return &ChannelModelPricing{
		Models:           []string{model},
		BillingMode:      BillingModeToken,
		InputPrice:       floatPtr(pricing.InputPricePerToken),
		OutputPrice:      floatPtr(pricing.OutputPricePerToken),
		CacheWritePrice:  floatPtr(pricing.CacheCreationPricePerToken),
		CacheReadPrice:   floatPtr(pricing.CacheReadPricePerToken),
		ImageOutputPrice: floatPtr(pricing.ImageOutputPricePerToken),
	}, nil
}

func (s *SupplierService) getOwnedSupplierAccount(ctx context.Context, userID int64, accountID int64) (*SupplierProfile, *Account, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, nil, err
	}
	if account.SupplierID == nil || *account.SupplierID != profile.ID {
		return nil, nil, ErrSupplierAccountDenied
	}
	return profile, account, nil
}

func floatPtr(value float64) *float64 {
	v := value
	return &v
}

func supplierMarketplacePlatformLabel(platform string) string {
	switch strings.TrimSpace(platform) {
	case PlatformAnthropic:
		return "Anthropic"
	case PlatformOpenAI:
		return "OpenAI"
	case PlatformGemini:
		return "Gemini"
	default:
		return strings.TrimSpace(platform)
	}
}

func supplierMarketplaceGroupName(profile *SupplierProfile, platform string) string {
	companyName := strings.TrimSpace(profile.CompanyName)
	if companyName == "" {
		companyName = "供应商"
	}
	return companyName + " " + supplierMarketplacePlatformLabel(platform)
}

func (s *SupplierService) ensureSupplierMarketplaceGroups(ctx context.Context, profile *SupplierProfile) error {
	if profile == nil || profile.ID <= 0 {
		return ErrSupplierProfileNotFound
	}

	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return err
	}

	platforms := SupplierPlatforms()
	existingByPlatform := make(map[string]struct{}, len(platforms))
	for i := range groups {
		group := groups[i]
		if group.SupplierProfileID == nil || *group.SupplierProfileID != profile.ID {
			continue
		}
		if !group.IsSubscriptionType() || !group.IsActive() {
			continue
		}
		existingByPlatform[group.Platform] = struct{}{}
	}

	for _, platform := range platforms {
		if _, ok := existingByPlatform[platform]; ok {
			continue
		}
		supplierID := profile.ID
		group := &Group{
			Name:              supplierMarketplaceGroupName(profile, platform),
			Description:       strings.TrimSpace(profile.Notes),
			Platform:          platform,
			RateMultiplier:    1.0,
			IsExclusive:       true,
			Status:            StatusActive,
			SubscriptionType:  SubscriptionTypeSubscription,
			SupplierProfileID: &supplierID,
		}
		if err := s.groupRepo.Create(ctx, group); err != nil {
			return err
		}
	}

	return nil
}

// defaultUnifiedPoolGroupIDByPlatform selects the primary active platform-wide standard pool group
// (supplier_profile_id IS NULL, subscription_type = standard, non-exclusive) ordered by sort_order ASC, id ASC.
func defaultUnifiedPoolGroupIDByPlatform(ctx context.Context, groupRepo GroupRepository, platform string) ([]int64, error) {
	groups, err := groupRepo.ListActiveByPlatform(ctx, platform)
	if err != nil {
		return nil, err
	}
	var best *Group
	for i := range groups {
		group := groups[i]
		if !group.IsActive() || group.SupplierProfileID != nil || group.IsSubscriptionType() || group.IsExclusive {
			continue
		}
		if best == nil || group.SortOrder < best.SortOrder || (group.SortOrder == best.SortOrder && group.ID < best.ID) {
			candidate := group
			best = &candidate
		}
	}
	if best == nil {
		return nil, nil
	}
	return []int64{best.ID}, nil
}

func supplierOwnedGroupIDByPlatform(ctx context.Context, groupRepo GroupRepository, supplierID int64, platform string) ([]int64, error) {
	groups, err := groupRepo.ListActiveByPlatform(ctx, platform)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		if group.SupplierProfileID == nil || *group.SupplierProfileID != supplierID {
			continue
		}
		if group.IsSubscriptionType() && group.IsActive() {
			return []int64{group.ID}, nil
		}
	}
	return nil, ErrSupplierDefaultGroupMissing
}

func validateSupplierGroupIDs(ctx context.Context, groupRepo GroupRepository, ids []int64) error {
	for _, id := range ids {
		if id <= 0 {
			return infraerrors.BadRequest("SUPPLIER_GROUP_INVALID", "invalid group id")
		}
		if _, err := groupRepo.GetByID(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
