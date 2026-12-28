package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

// Dates in the API are inclusive calendar dates in the settlement timezone.
// SQL always uses the corresponding half-open interval, including across DST.
type SupplyReportParams struct {
	StartDate string `form:"start_date"`
	EndDate   string `form:"end_date"`
	Preset    string `form:"preset"`
	Search    string `form:"search"`
	UserID    int64  `form:"user_id"`
	Page      int    `form:"page"`
	PageSize  int    `form:"page_size"`
}

type SupplyDrilldown struct {
	AccountID int64  `form:"account_id"`
	Pool      string `form:"pool"`
	Model     string `form:"model"`
}

type SupplyDetailParams struct {
	SupplyReportParams
	SupplyDrilldown
}

type SupplyReportFilter struct {
	SupplyDrilldown
	Start, End, Month time.Time
	Search            string
	UserID            int64
	Page, PageSize    int
}

func (p SupplyReportParams) filter(now time.Time) (SupplyReportFilter, error) {
	var f SupplyReportFilter
	today := timezone.StartOfDay(now)
	start, end := today, today.AddDate(0, 0, 1)
	if p.StartDate != "" || p.EndDate != "" {
		from, e1 := time.ParseInLocation(time.DateOnly, p.StartDate, timezone.Location())
		to, e2 := time.ParseInLocation(time.DateOnly, p.EndDate, timezone.Location())
		if p.Preset != "" || e1 != nil || e2 != nil || from.Year() < 1 || to.Before(from) || to.After(today) || !to.Before(from.AddDate(0, 0, 366)) {
			return f, infraerrors.BadRequest("INVALID_SUPPLY_DATES", "Specify up to 366 calendar days ending today or earlier")
		}
		start, end = from, to.AddDate(0, 0, 1)
	} else {
		switch p.Preset {
		case "", "today":
		case "yesterday":
			start, end = today.AddDate(0, 0, -1), today
		case "7d":
			start = today.AddDate(0, 0, -6)
		case "month":
			start = timezone.StartOfMonth(today)
		case "last_month":
			end = timezone.StartOfMonth(today)
			start = end.AddDate(0, -1, 0)
		default:
			return f, infraerrors.BadRequest("INVALID_SUPPLY_PRESET", "Invalid report period")
		}
	}
	search := strings.TrimSpace(p.Search)
	if p.Page < 0 || p.Page > 10000000 || p.PageSize < 0 || p.PageSize > 100 || p.UserID < 0 || utf8.RuneCountInString(search) > 100 || strings.ContainsRune(search, 0) {
		return f, infraerrors.BadRequest("INVALID_SUPPLY_FILTER", "Invalid report filters or pagination")
	}
	if p.Page == 0 {
		p.Page = 1
	}
	if p.PageSize == 0 {
		p.PageSize = 20
	}
	return SupplyReportFilter{Start: start, End: end, Month: timezone.StartOfMonth(end.AddDate(0, 0, -1)), Search: search, UserID: p.UserID, Page: p.Page, PageSize: p.PageSize}, nil
}

// The amounts have different meanings. Never calculate settlement from
// the key holder's charge or from the current (possibly changed) account price.
type SupplyAmounts struct {
	Official        float64 `json:"official"`
	PendingRequests int64   `json:"pending_requests"`
	Requests        int64   `json:"requests"`
	Tokens          int64   `json:"tokens"`
	Standard        float64 `json:"standard"`
	Charged         float64 `json:"charged"`
	Supply          float64 `json:"supply"`
}

type SupplySummary struct {
	SupplyAmounts
	Providers   int64   `json:"providers"`
	Active      int64   `json:"active"`
	Accounts    int64   `json:"accounts"`
	Available   int64   `json:"available"`
	Pending     int64   `json:"pending"`
	Drafts      int64   `json:"drafts"`
	Confirmed   int64   `json:"confirmed"`
	Outstanding float64 `json:"outstanding"`
	Paid        float64 `json:"paid"`
}

type SupplyProvider struct {
	SupplyAmounts
	SupplierID      int64      `json:"supplier_id"`
	UserID          int64      `json:"user_id"`
	LoginName       string     `json:"login_name,omitempty"`
	Username        string     `json:"username"`
	Email           string     `json:"email"`
	Company         string     `json:"company"`
	Accounts        int64      `json:"accounts"`
	Available       int64      `json:"available"`
	Pending         int64      `json:"pending"`
	LastUsed        *time.Time `json:"last_used"`
	StatementStatus string     `json:"statement_status"`
	Payable         float64    `json:"payable"`
	Paid            float64    `json:"paid"`
}

type SupplyPoint struct {
	Bucket string `json:"bucket"`
	SupplyAmounts
}

type SupplyPeriod struct {
	StartDate      string `json:"start_date"`
	EndDate        string `json:"end_date"`
	Timezone       string `json:"timezone"`
	StatementMonth string `json:"statement_month"`
	Page           int    `json:"page"`
	PageSize       int    `json:"page_size"`
}

func (f SupplyReportFilter) period() SupplyPeriod {
	return SupplyPeriod{StartDate: f.Start.Format(time.DateOnly), EndDate: f.End.AddDate(0, 0, -1).Format(time.DateOnly),
		Timezone: timezone.Name(), StatementMonth: f.Month.Format("2006-01"), Page: f.Page, PageSize: f.PageSize}
}

type SupplyReport struct {
	SupplyPeriod
	Summary SupplySummary    `json:"summary"`
	Items   []SupplyProvider `json:"items"`
	Trend   []SupplyPoint    `json:"trend"`
}

type SupplyBreakdown struct {
	Pool      string `json:"pool,omitempty"`
	Name      string `json:"name"`
	AccountID int64  `json:"account_id,omitempty"`
	Withdrawn bool   `json:"withdrawn,omitempty"`
	SupplyAmounts
}

type SupplyCall struct {
	Official    float64   `json:"official"`
	Pool        string    `json:"pool"`
	SupplyMode  string    `json:"supply_mode,omitempty"`
	Channel     string    `json:"channel,omitempty"`
	Discount    float64   `json:"discount,omitempty"`
	Pending     bool      `json:"pending,omitempty"`
	ID          int64     `json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	RequestID   string    `json:"request_id"`
	AccountID   int64     `json:"account_id"`
	AccountName string    `json:"account_name"`
	KeyID       int64     `json:"key_id"`
	Model       string    `json:"model"`
	Tokens      int64     `json:"tokens"`
	Standard    float64   `json:"standard"`
	Charged     float64   `json:"charged"`
	Supply      float64   `json:"supply"`
}

type SupplyDetail struct {
	SupplyPeriod
	Total    int64             `json:"total"`
	Summary  SupplyAmounts     `json:"summary"`
	Pools    []SupplyBreakdown `json:"pools"`
	Accounts []SupplyBreakdown `json:"accounts"`
	Models   []SupplyBreakdown `json:"models"`
	Calls    []SupplyCall      `json:"calls"`
}

func (s *SupplierService) SupplyReport(ctx context.Context, p SupplyReportParams) (*SupplyReport, error) {
	now := timezone.Now()
	f, err := p.filter(now)
	if err != nil {
		return nil, err
	}
	result, err := s.supplierRepo.SupplyReport(ctx, f)
	if err != nil {
		return nil, err
	}
	result.SupplyPeriod = f.period()
	// End today's hourly chart at the last observed hour. Future zeros look
	// like an outage, especially when the day is just starting.
	if f.Start.Equal(timezone.StartOfDay(now)) {
		currentHour := now.Format("15:00")
		for i, point := range result.Trend {
			if point.Bucket == currentHour {
				result.Trend = result.Trend[:i+1]
				break
			}
		}
	}
	return result, nil
}

func (s *SupplierService) SupplyDetail(ctx context.Context, supplierID int64, p SupplyDetailParams) (*SupplyDetail, error) {
	f, err := p.filter(timezone.Now())
	if err != nil {
		return nil, err
	}
	if supplierID <= 0 || f.UserID != 0 || f.Search != "" {
		return nil, infraerrors.BadRequest("INVALID_PROVIDER", "Choose a single supplier")
	}
	// Pool and model are exact historical labels, including retired pools.
	if p.AccountID < 0 || utf8.RuneCountInString(p.Pool) > 128 || utf8.RuneCountInString(p.Model) > 512 ||
		strings.ContainsRune(p.Pool, 0) || strings.ContainsRune(p.Model, 0) {
		return nil, infraerrors.BadRequest("INVALID_SUPPLY_FILTER", "Invalid usage breakdown filters")
	}
	f.SupplyDrilldown = p.SupplyDrilldown
	result, err := s.supplierRepo.SupplyDetail(ctx, supplierID, f)
	if err != nil {
		return nil, err
	}
	result.SupplyPeriod = f.period()
	return result, nil
}
