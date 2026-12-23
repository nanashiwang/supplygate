//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type workspaceRepoStub struct {
	service.SupplierRepository
	userID, supplierID int64
	filter             service.SupplierReportFilter
	poolFilter         service.SupplierPoolFilter
}

func (r *workspaceRepoStub) GetProfileByUserID(_ context.Context, userID int64) (*service.SupplierProfile, error) {
	r.userID = userID
	return &service.SupplierProfile{ID: 71}, nil
}

func (r *workspaceRepoStub) UsageReport(_ context.Context, supplierID int64, filter service.SupplierReportFilter) ([]service.SupplierReportPoint, error) {
	r.supplierID, r.filter = supplierID, filter
	return []service.SupplierReportPoint{}, nil
}

func (r *workspaceRepoStub) Workload(_ context.Context, supplierID int64) (*service.SupplierWorkload, error) {
	r.supplierID = supplierID
	return &service.SupplierWorkload{}, nil
}

func (r *workspaceRepoStub) AccountsSummary(_ context.Context, supplierID int64, filter service.SupplierPoolFilter) (*service.SupplierAccountsSummary, error) {
	r.supplierID, r.poolFilter = supplierID, filter
	return &service.SupplierAccountsSummary{ByAccount: map[int64]service.SupplierAccountUsageSummary{}}, nil
}

func (r *workspaceRepoStub) BillBreakdown(_ context.Context, supplierID int64, filter service.SupplierReportFilter) (*service.SupplierBillBreakdown, error) {
	r.supplierID, r.filter = supplierID, filter
	return &service.SupplierBillBreakdown{}, nil
}

func workspaceRequest(fn gin.HandlerFunc, role, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Params = gin.Params{{Key: "id", Value: "35"}}
	if role != "" {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 27})
		c.Set(string(middleware.ContextKeyUserRole), role)
	}
	fn(c)
	return rec
}

func TestSupplierReportUsesAuthenticatedProfileAndInclusiveDates(t *testing.T) {
	repo := &workspaceRepoStub{}
	h := NewSupplierHandler(service.NewSupplierService(repo, nil, nil, nil, nil, nil))
	res := workspaceRequest(h.UsageReport, service.RoleUser, "/report?start_date=2028-02-01&end_date=2028-03-02&platform=openai&granularity=hour&search=%20abc%20&supplier_id=9", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, int64(27), repo.userID)
	require.Equal(t, int64(71), repo.supplierID)
	require.Equal(t, "2028-02-01 00:00", repo.filter.Start.Format("2006-01-02 15:04"))
	require.Equal(t, "2028-03-03 00:00", repo.filter.End.Format("2006-01-02 15:04"))
	require.Equal(t, "hour", repo.filter.Granularity)
	require.Equal(t, "openai", repo.filter.Platform)
	require.Equal(t, "abc", repo.filter.Search)

	repo.supplierID = 0
	require.Equal(t, http.StatusOK, workspaceRequest(h.Workload, service.RoleUser, "/load?supplier_id=9", "").Code)
	require.Equal(t, int64(71), repo.supplierID)
}

func TestSupplierReportRejectsInvalidWindowsBeforeQuery(t *testing.T) {
	repo := &workspaceRepoStub{}
	h := NewSupplierHandler(service.NewSupplierService(repo, nil, nil, nil, nil, nil))
	for _, query := range []string{
		"start_date=2026-01-01&end_date=2026-02-01",
		"start_date=2026-02-01&end_date=2026-01-01",
		"start_date=2026-02-29&end_date=2026-03-01",
		"start_date=2026-02-01&end_date=2026-02-01&granularity=minute",
		"end_date=2026-03-01",
	} {
		require.Equal(t, http.StatusBadRequest, workspaceRequest(h.UsageReport, service.RoleUser, "/report?"+query, "").Code, query)
	}
	require.Equal(t, http.StatusUnauthorized, workspaceRequest(h.Workload, "", "/load", "").Code)
	require.Zero(t, repo.userID)
}

func TestSupplierBillBreakdownAndAccountsSummary(t *testing.T) {
	repo := &workspaceRepoStub{}
	h := NewSupplierHandler(service.NewSupplierService(repo, nil, nil, nil, nil, nil))

	// Valid 60-day range (2026-01-01 to 2026-03-01 inclusive = 60 days in non-leap year)
	res := workspaceRequest(h.BillBreakdown, service.RoleUser, "/bill-breakdown?start_date=2026-01-01&end_date=2026-03-01&platform=anthropic&supply_mode=api&search=%20prod%20", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, int64(27), repo.userID)
	require.Equal(t, int64(71), repo.supplierID)
	require.Equal(t, "2026-01-01 00:00", repo.filter.Start.Format("2006-01-02 15:04"))
	require.Equal(t, "2026-03-02 00:00", repo.filter.End.Format("2006-01-02 15:04"))
	require.Equal(t, "anthropic", repo.filter.Platform)
	require.Equal(t, "api", repo.filter.SupplyMode)
	require.Equal(t, "prod", repo.filter.Search)

	// Invalid 61-day range, reversed range, invalid mode, unauthorized
	for _, query := range []string{
		"start_date=2026-01-01&end_date=2026-03-02",
		"start_date=2026-03-01&end_date=2026-01-01",
		"start_date=2026-01-01&end_date=2026-01-07&supply_mode=invalid",
		"start_date=2026-01-01",
	} {
		require.Equal(t, http.StatusBadRequest, workspaceRequest(h.BillBreakdown, service.RoleUser, "/bill-breakdown?"+query, "").Code, query)
	}
	require.Equal(t, http.StatusUnauthorized, workspaceRequest(h.BillBreakdown, "", "/bill-breakdown?start_date=2026-01-01&end_date=2026-01-07", "").Code)

	// AccountsSummary
	res = workspaceRequest(h.AccountsSummary, service.RoleUser, "/accounts/summary?platform=openai&supply_mode=subscription", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "openai", repo.poolFilter.Platform)
	require.Equal(t, "subscription", repo.poolFilter.SupplyMode)
	require.Equal(t, http.StatusBadRequest, workspaceRequest(h.AccountsSummary, service.RoleUser, "/accounts/summary?supply_mode=unknown", "").Code)
	require.Equal(t, http.StatusUnauthorized, workspaceRequest(h.AccountsSummary, "", "/accounts/summary", "").Code)
}

type ticketRepoStub struct {
	service.TicketRepository
	actor                 service.TicketActor
	subject, body, status string
	id                    int64
}

func (r *ticketRepoStub) Create(_ context.Context, userID int64, subject, body string) (int64, error) {
	r.actor = service.TicketActor{UserID: userID}
	r.subject, r.body = subject, body
	return 35, nil
}

func (r *ticketRepoStub) Reply(_ context.Context, actor service.TicketActor, id int64, body string) error {
	r.actor, r.id, r.body = actor, id, body
	return nil
}

func (r *ticketRepoStub) List(_ context.Context, actor service.TicketActor, status string, _ pagination.PaginationParams) ([]service.Ticket, int64, error) {
	r.actor, r.status = actor, status
	return []service.Ticket{}, 0, nil
}

func (r *ticketRepoStub) SetStatus(_ context.Context, id int64, status string) error {
	r.id, r.status = id, status
	return nil
}

func TestTicketRoutesDeriveIdentityAndRoleFromSession(t *testing.T) {
	repo := &ticketRepoStub{}
	h := NewTicketHandler(service.NewTicketService(repo))
	require.Equal(t, http.StatusUnauthorized, workspaceRequest(h.List(false), "", "/tickets", "").Code)
	require.Equal(t, http.StatusForbidden, workspaceRequest(h.List(true), service.RoleUser, "/tickets", "").Code)
	require.Equal(t, http.StatusCreated, workspaceRequest(h.Create, service.RoleUser, "/tickets", `{"user_id":1,"subject":" 问题 ","body":" 帮助 "}`).Code)
	require.Equal(t, service.TicketActor{UserID: 27}, repo.actor)
	require.Equal(t, "问题", repo.subject)
	require.Equal(t, "帮助", repo.body)
	require.Equal(t, http.StatusOK, workspaceRequest(h.Reply(false), service.RoleUser, "/tickets", `{"body":"补充","from_admin":true}`).Code)
	require.False(t, repo.actor.Admin)
	require.Equal(t, http.StatusOK, workspaceRequest(h.Reply(true), service.RoleAdmin, "/tickets", `{"body":"收到"}`).Code)
	require.True(t, repo.actor.Admin)
	require.Equal(t, http.StatusForbidden, workspaceRequest(h.SetStatus, service.RoleUser, "/tickets", `{"status":"accepted"}`).Code)
	require.Empty(t, repo.status)
	require.Equal(t, http.StatusOK, workspaceRequest(h.SetStatus, service.RoleAdmin, "/tickets", `{"status":"accepted"}`).Code)
	require.Equal(t, "accepted", repo.status)
	require.Equal(t, int64(35), repo.id)
}

func TestTicketValidation(t *testing.T) {
	repo := &ticketRepoStub{}
	svc := service.NewTicketService(repo)
	h := NewTicketHandler(svc)
	require.Error(t, svc.SetStatus(context.Background(), service.TicketActor{UserID: 1}, 35, "accepted"))
	require.Equal(t, http.StatusBadRequest, workspaceRequest(h.List(false), service.RoleUser, "/tickets?status=unknown", "").Code)
	require.Equal(t, http.StatusBadRequest, workspaceRequest(h.Messages(false), service.RoleUser, "/tickets?before=-1", "").Code)
	require.Equal(t, http.StatusBadRequest, workspaceRequest(h.SetStatus, service.RoleAdmin, "/tickets", `{"status":"unknown"}`).Code)
	for _, body := range []string{`{}`, `{"body":" "}`, `{"body":"\u0000"}`, `{"body":"` + strings.Repeat("文", 4001) + `"}`, `{"body":"` + strings.Repeat("a", 33000) + `"}`} {
		require.Equal(t, http.StatusBadRequest, workspaceRequest(h.Reply(false), service.RoleUser, "/tickets", body).Code)
	}
	require.Empty(t, repo.body)
	_, err := svc.Create(context.Background(), 1, strings.Repeat("文", 121), "ok")
	require.Error(t, err)
	_, err = svc.Create(context.Background(), 1, strings.Repeat("文", 120), strings.Repeat("文", 4000))
	require.NoError(t, err)
}
