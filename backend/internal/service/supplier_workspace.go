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
	SupplyMode                                  string
	IncludePricing                              bool
	Scope, Status, Platform, Type, Search, Sort string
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
