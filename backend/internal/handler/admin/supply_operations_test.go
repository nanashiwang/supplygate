package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type usageDashboardRepo struct {
	service.SupplierRepository
	id     int64
	filter service.SupplyReportFilter
}

func (r *usageDashboardRepo) SupplyDetail(_ context.Context, id int64, f service.SupplyReportFilter) (*service.SupplyDetail, error) {
	r.id, r.filter = id, f
	return &service.SupplyDetail{}, nil
}

func TestSupplyDetailDrilldown(t *testing.T) {
	repo := &usageDashboardRepo{}
	h := NewSupplierHandler(service.NewSupplierService(repo, nil, nil, nil, nil, nil))
	router := gin.New()
	router.GET("/operations/:id", h.SupplyDetail)
	get := func(query string) int {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/operations/42?"+query, nil))
		return rec.Code
	}
	for _, query := range []string{"account_id=-1", "account_id=invalid", "model=a%00b", "pool=" + strings.Repeat("x", 129), "model=" + strings.Repeat("x", 513), "user_id=1", "search=other", "page_size=101"} {
		require.Equal(t, http.StatusBadRequest, get(query), query)
	}
	require.Zero(t, repo.id)
	require.Equal(t, http.StatusOK, get("account_id=7&model=A%2FB%2B1&pool=openai%3Aapi&page=2&page_size=10&preset=month"))
	require.Equal(t, int64(42), repo.id)
	require.Equal(t, service.SupplyDrilldown{AccountID: 7, Pool: "openai:api", Model: "A/B+1"}, repo.filter.SupplyDrilldown)
	require.Equal(t, 2, repo.filter.Page)
	require.Equal(t, 10, repo.filter.PageSize)
}
