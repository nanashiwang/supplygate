package service

import (
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

func TestSupplyReportPeriod(t *testing.T) {
	now := time.Date(2024, 3, 1, 9, 0, 0, 0, timezone.Location())
	for _, tc := range []struct{ preset, start, end, month string }{
		{"today", "2024-03-01", "2024-03-01", "2024-03"},
		{"yesterday", "2024-02-29", "2024-02-29", "2024-02"},
		{"7d", "2024-02-24", "2024-03-01", "2024-03"},
		{"last_month", "2024-02-01", "2024-02-29", "2024-02"},
		{"month", "2024-03-01", "2024-03-01", "2024-03"},
	} {
		f, err := (SupplyReportParams{Preset: tc.preset, Search: "  一 "}).filter(now)
		require.NoError(t, err)
		require.Equal(t, tc.start, f.period().StartDate)
		require.Equal(t, tc.end, f.period().EndDate)
		require.Equal(t, tc.month, f.period().StatementMonth)
		require.Equal(t, "一", f.Search)
		require.Equal(t, 1, f.Page)
		require.Equal(t, 20, f.PageSize)
	}
	valid, err := (SupplyReportParams{StartDate: "2023-03-02", EndDate: "2024-03-01"}).filter(now)
	require.NoError(t, err)
	require.Equal(t, "2024-03-02", valid.End.Format(time.DateOnly))
	for _, p := range []SupplyReportParams{
		{StartDate: "2024-03-01"}, {EndDate: "2024-02-29"},
		{Preset: "month", StartDate: "2024-02-25", EndDate: "2024-02-27"},
		{StartDate: "2024-03-01", EndDate: "2024-03-02"},
		{StartDate: "2024-03-01", EndDate: "2024-02-29"},
		{StartDate: "2023-03-01", EndDate: "2024-03-01"},
		{Preset: "forever"}, {Search: strings.Repeat("中", 101)}, {PageSize: 101}, {Page: -1}, {UserID: -1},
	} {
		_, err := p.filter(now)
		require.Error(t, err, "%+v", p)
	}
}
