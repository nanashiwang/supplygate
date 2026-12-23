package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func supplierWithdrawalResponse(item *service.SupplierWithdrawal, includeAdminNote bool) gin.H {
	if item == nil {
		return nil
	}
	res := gin.H{
		"id":             item.ID,
		"supplier_id":    item.SupplierID,
		"amount":         item.Amount,
		"payee_method":   item.PayeeMethod,
		"payee_account":  item.PayeeAccount,
		"payee_nickname": item.PayeeNickname,
		"status":         item.Status,
		"transfer_proof": item.TransferProof,
		"reject_reason":  item.RejectReason,
		"reviewed_at":    item.ReviewedAt,
		"paid_at":        item.PaidAt,
		"cancelled_at":   item.CancelledAt,
		"created_at":     item.CreatedAt.In(timezone.Location()),
		"updated_at":     item.UpdatedAt.In(timezone.Location()),
	}
	if includeAdminNote {
		res["admin_note"] = item.AdminNote
		res["reviewed_by"] = item.ReviewedBy
		res["supplier"] = dto.SupplierProfileFromService(item.Supplier)
	}
	return res
}

func (h *SupplierHandler) FinanceOverview(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	overview, err := h.supplierService.GetMyFinanceOverview(c.Request.Context(), subject.UserID)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, overview)
}

func (h *SupplierHandler) RealtimeAccountBreakdown(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	items, err := h.supplierService.GetMyRealtimeAccountBreakdown(c.Request.Context(), subject.UserID, c.Query("date"))
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, items)
}

func (h *SupplierHandler) StatementAccountBreakdown(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "无效的结算单")
		return
	}
	items, err := h.supplierService.GetMyStatementAccountBreakdown(c.Request.Context(), subject.UserID, id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, items)
}

func (h *SupplierHandler) SetPayoutPassword(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.SupplierPayoutPasswordInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请检查提现密码输入")
		return
	}
	if response.ErrorFrom(c, h.supplierService.SetMyPayoutPassword(c.Request.Context(), subject.UserID, req)) {
		return
	}
	response.Success(c, gin.H{"updated": true})
}

func (h *SupplierHandler) ListWithdrawals(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	params := parsePaginationParams(c)
	items, page, err := h.supplierService.ListMyWithdrawals(c.Request.Context(), subject.UserID, params)
	if response.ErrorFrom(c, err) {
		return
	}
	rows := make([]gin.H, 0, len(items))
	for i := range items {
		rows = append(rows, supplierWithdrawalResponse(&items[i], false))
	}
	response.Success(c, response.PaginatedData{
		Items:    rows,
		Total:    page.Total,
		Page:     page.Page,
		PageSize: page.PageSize,
		Pages:    page.Pages,
	})
}

func (h *SupplierHandler) CreateWithdrawal(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.SupplierWithdrawalCreateInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请检查提现申请参数")
		return
	}
	created, err := h.supplierService.CreateMyWithdrawal(c.Request.Context(), subject.UserID, req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Created(c, supplierWithdrawalResponse(created, false))
}

func (h *SupplierHandler) CancelWithdrawal(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "无效的提现记录")
		return
	}
	updated, err := h.supplierService.CancelMyWithdrawal(c.Request.Context(), subject.UserID, id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, supplierWithdrawalResponse(updated, false))
}

func (h *SupplierHandler) BalanceLedger(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	params := parsePaginationParams(c)
	filter := service.SupplierBalanceLedgerFilter{
		Type:      strings.TrimSpace(c.Query("type")),
		StartDate: strings.TrimSpace(c.Query("start_date")),
		EndDate:   strings.TrimSpace(c.Query("end_date")),
	}
	result, err := h.supplierService.GetMyBalanceLedger(c.Request.Context(), subject.UserID, params, filter)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}
