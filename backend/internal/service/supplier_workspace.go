package service

import (
	"context"
	"time"
)

// SupplierPlatformLoad is an activity snapshot, scoped to a single supplier.
// The 60 buckets are consecutive one-minute windows, oldest first.
type SupplierPlatformLoad struct {
	Platform        string    `json:"platform"`
	Accounts        int64     `json:"accounts"`
	Available       int64     `json:"available"`
	Limited         int64     `json:"limited"`
	Invalid         int64     `json:"invalid"`
	Pending         int64     `json:"pending"`
	Returned        int64     `json:"returned"`
	Rejected        int64     `json:"rejected"`
	RPM             float64   `json:"rpm"`
	TPM             float64   `json:"tpm"`
	TodayRequests   int64     `json:"today_requests"`
	TodayTokens     int64     `json:"today_tokens"`
	TodayAmount     float64   `json:"today_amount"`
	YesterdayAmount float64   `json:"yesterday_amount"`
	AverageMS       float64   `json:"average_ms"`
	Requests        [60]int64 `json:"requests"`
	Tokens          [60]int64 `json:"tokens"`
}

type SupplierWorkload struct {
	ObservedAt time.Time              `json:"observed_at"`
	Timezone   string                 `json:"timezone"`
	Total      SupplierPlatformLoad   `json:"total"`
	Platforms  []SupplierPlatformLoad `json:"platforms"`
}

type SupplierReportFilter struct {
	Start, End                                time.Time // half-open, in the same timezone as settlement statements
	SupplyMode, Platform, Search, Granularity string
}

type SupplierReportPoint struct {
	Date           string  `json:"date"`
	Requests       int64   `json:"requests"`
	InputTokens    int64   `json:"input_tokens"`
	OutputTokens   int64   `json:"output_tokens"`
	TotalTokens    int64   `json:"total_tokens"`
	Cost           float64 `json:"cost"`
	Settlement     float64 `json:"settlement"`
	ActiveAccounts int64   `json:"active_accounts"`
}

type SupplierPoolFilter struct {
	SupplyMode                                           string
	IncludePricing                                       bool
	Scope, Status, Platform, Channel, Type, Search, Sort string
}

type SupplierAccountUsageSummary struct {
	AccountID     int64   `json:"account_id"`
	Requests      int64   `json:"requests"`
	TotalTokens   int64   `json:"total_tokens"`
	OfficialCost  float64 `json:"official_cost"`
	SettledAmount float64 `json:"settled_amount"`
}

type SupplierAccountsSummary struct {
	Total     int64                                 `json:"total"`
	InPool    int64                                 `json:"in_pool"`
	Dispatch  int64                                 `json:"dispatch"`
	Candidate int64                                 `json:"candidate"`
	Available int64                                 `json:"available"`
	Limited   int64                                 `json:"limited"`
	Invalid   int64                                 `json:"invalid"`
	Paused    int64                                 `json:"paused"`
	ByAccount map[int64]SupplierAccountUsageSummary `json:"by_account"`
}

type SupplierBillSummary struct {
	OfficialCost   float64 `json:"official_cost"`
	SettledAmount  float64 `json:"settled_amount"`
	Requests       int64   `json:"requests"`
	ActiveAccounts int64   `json:"active_accounts"`
	InputTokens    int64   `json:"input_tokens"`
	OutputTokens   int64   `json:"output_tokens"`
	TotalTokens    int64   `json:"total_tokens"`
}

type SupplierBillAccountRow struct {
	AccountID     int64   `json:"account_id"`
	AccountName   string  `json:"account_name"`
	Platform      string  `json:"platform"`
	SupplyMode    string  `json:"supply_mode"`
	Channel       string  `json:"channel"`
	Requests      int64   `json:"requests"`
	InputTokens   int64   `json:"input_tokens"`
	OutputTokens  int64   `json:"output_tokens"`
	TotalTokens   int64   `json:"total_tokens"`
	OfficialCost  float64 `json:"official_cost"`
	SettledAmount float64 `json:"settled_amount"`
	Withdrawn     bool    `json:"withdrawn"`
}

type SupplierBillChannelRow struct {
	Platform       string  `json:"platform"`
	SupplyMode     string  `json:"supply_mode"`
	Channel        string  `json:"channel"`
	ActiveAccounts int64   `json:"active_accounts"`
	Requests       int64   `json:"requests"`
	TotalTokens    int64   `json:"total_tokens"`
	OfficialCost   float64 `json:"official_cost"`
	SettledAmount  float64 `json:"settled_amount"`
}

type SupplierBillModelRow struct {
	Model         string  `json:"model"`
	Platform      string  `json:"platform"`
	Requests      int64   `json:"requests"`
	InputTokens   int64   `json:"input_tokens"`
	OutputTokens  int64   `json:"output_tokens"`
	TotalTokens   int64   `json:"total_tokens"`
	OfficialCost  float64 `json:"official_cost"`
	SettledAmount float64 `json:"settled_amount"`
}

type SupplierBillBreakdown struct {
	StartDate string                   `json:"start_date"`
	EndDate   string                   `json:"end_date"`
	Timezone  string                   `json:"timezone"`
	Summary   SupplierBillSummary      `json:"summary"`
	Daily     []SupplierReportPoint    `json:"daily"`
	ByAccount []SupplierBillAccountRow `json:"by_account"`
	ByChannel []SupplierBillChannelRow `json:"by_channel"`
	ByModel   []SupplierBillModelRow   `json:"by_model"`
}

func (s *SupplierService) Workload(ctx context.Context, userID int64) (*SupplierWorkload, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.Workload(ctx, profile.ID)
}

func (s *SupplierService) UsageReport(ctx context.Context, userID int64, filter SupplierReportFilter) ([]SupplierReportPoint, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.UsageReport(ctx, profile.ID, filter)
}

func (s *SupplierService) AccountsSummary(ctx context.Context, userID int64, filter SupplierPoolFilter) (*SupplierAccountsSummary, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.AccountsSummary(ctx, profile.ID, filter)
}

func (s *SupplierService) BillBreakdown(ctx context.Context, userID int64, filter SupplierReportFilter) (*SupplierBillBreakdown, error) {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.supplierRepo.BillBreakdown(ctx, profile.ID, filter)
}
