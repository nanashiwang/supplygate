package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func adminSupplierWithdrawalResponse(item *service.SupplierWithdrawal) gin.H {
	if item == nil {
		return nil
	}
	return gin.H{
		"id":             item.ID,
		"supplier_id":    item.SupplierID,
		"amount":         item.Amount,
		"payee_method":   item.PayeeMethod,
		"payee_account":  item.PayeeAccount,
		"payee_nickname": item.PayeeNickname,
		"status":         item.Status,
		"transfer_proof": item.TransferProof,
		"reject_reason":  item.RejectReason,
		"admin_note":     item.AdminNote,
		"reviewed_by":    item.ReviewedBy,
		"reviewed_at":    item.ReviewedAt,
		"paid_at":        item.PaidAt,
		"cancelled_at":   item.CancelledAt,
		"created_at":     item.CreatedAt.In(timezone.Location()),
		"updated_at":     item.UpdatedAt.In(timezone.Location()),
		"supplier":       dto.SupplierProfileFromService(item.Supplier),
	}
}

func adminBalanceTransferResponse(item *service.SupplierBalanceTransfer) gin.H {
	if item == nil {
		return nil
	}
	return gin.H{
		"id":                       item.ID,
		"supplier_id":              item.SupplierID,
		"counterparty_supplier_id": item.CounterpartySupplierID,
		"transfer_group_id":        item.TransferGroupID,
		"amount":                   item.Amount,
		"kind":                     item.Kind,
		"note":                     item.Note,
		"created_by":               item.CreatedBy,
		"created_at":               item.CreatedAt.In(timezone.Location()),
		"supplier":                 dto.SupplierProfileFromService(item.Supplier),
		"counterparty":             dto.SupplierProfileFromService(item.Counterparty),
	}
}

func (h *SupplierHandler) StatementAccountBreakdown(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid statement id")
		return
	}
	items, err := h.supplierService.GetAdminStatementAccountBreakdown(c.Request.Context(), id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, items)
}

func (h *SupplierHandler) ListWithdrawals(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	supplierID, _ := strconv.ParseInt(c.Query("supplier_id"), 10, 64)
	items, page, pendingCount, err := h.supplierService.AdminListWithdrawals(c.Request.Context(), parseAdminPagination(c), service.SupplierWithdrawalListFilters{
		SupplierID: supplierID,
		Status:     strings.TrimSpace(c.Query("status")),
	})
	if response.ErrorFrom(c, err) {
		return
	}
	rows := make([]gin.H, 0, len(items))
	for i := range items {
		rows = append(rows, adminSupplierWithdrawalResponse(&items[i]))
	}
	response.Success(c, gin.H{
		"items":         rows,
		"total":         page.Total,
		"page":          page.Page,
		"page_size":     page.PageSize,
		"pages":         page.Pages,
		"pending_count": pendingCount,
	})
}

func (h *SupplierHandler) MarkWithdrawalPaid(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid withdrawal id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.AdminWithdrawalPayInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	updated, err := h.supplierService.AdminMarkWithdrawalPaid(c.Request.Context(), id, subject.UserID, req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, adminSupplierWithdrawalResponse(updated))
}

func (h *SupplierHandler) RejectWithdrawal(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid withdrawal id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.AdminWithdrawalRejectInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	updated, err := h.supplierService.AdminRejectWithdrawal(c.Request.Context(), id, subject.UserID, req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, adminSupplierWithdrawalResponse(updated))
}

func (h *SupplierHandler) ListBalanceTransfers(c *gin.Context) {
	supplierID, _ := strconv.ParseInt(c.Query("supplier_id"), 10, 64)
	items, page, err := h.supplierService.AdminListBalanceTransfers(c.Request.Context(), parseAdminPagination(c), service.SupplierBalanceTransferListFilters{
		SupplierID: supplierID,
		Kind:       strings.TrimSpace(c.Query("kind")),
	})
	if response.ErrorFrom(c, err) {
		return
	}
	rows := make([]gin.H, 0, len(items))
	for i := range items {
		rows = append(rows, adminBalanceTransferResponse(&items[i]))
	}
	response.Success(c, response.PaginatedData{
		Items:    rows,
		Total:    page.Total,
		Page:     page.Page,
		PageSize: page.PageSize,
		Pages:    page.Pages,
	})
}

func (h *SupplierHandler) CreateBalanceTransfer(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.AdminBalanceTransferInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	created, err := h.supplierService.AdminCreateBalanceTransfer(c.Request.Context(), req, subject.UserID)
	if response.ErrorFrom(c, err) {
		return
	}
	rows := make([]gin.H, 0, len(created))
	for i := range created {
		rows = append(rows, adminBalanceTransferResponse(&created[i]))
	}
	response.Created(c, rows)
}
