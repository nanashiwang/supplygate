package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type SupplierHandler struct {
	supplierService *service.SupplierService
}

func parseAdminPagination(c *gin.Context) pagination.PaginationParams {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	return pagination.PaginationParams{
		Page:      page,
		PageSize:  pageSize,
		SortBy:    c.Query("sort_by"),
		SortOrder: c.Query("sort_order"),
	}
}

func NewSupplierHandler(supplierService *service.SupplierService) *SupplierHandler {
	return &SupplierHandler{supplierService: supplierService}
}

func (h *SupplierHandler) ListProfiles(c *gin.Context) {
	profiles, page, err := h.supplierService.ListProfiles(c.Request.Context(), parseAdminPagination(c), c.Query("status"))
	if response.ErrorFrom(c, err) {
		return
	}
	items := make([]gin.H, 0, len(profiles))
	for i := range profiles {
		items = append(items, supplierProfileAdminResponse(&profiles[i]))
	}
	response.Success(c, response.PaginatedData{
		Items:    items,
		Total:    page.Total,
		Page:     page.Page,
		PageSize: page.PageSize,
		Pages:    page.Pages,
	})
}

func (h *SupplierHandler) ListAccounts(c *gin.Context) {
	params := parseAdminPagination(c)
	supplierID, _ := strconv.ParseInt(c.Query("supplier_id"), 10, 64)
	accounts, page, err := h.supplierService.ListSupplierAccounts(c.Request.Context(), params, service.SupplierAccountListFilters{
		SupplierID:     supplierID,
		ApprovalStatus: c.Query("approval_status"),
		Pool:           c.Query("pool"),
		SupplyMode:     c.Query("supply_mode"),
		Platform:       c.Query("platform"),
		Search:         c.Query("search"),
	})
	if response.ErrorFrom(c, err) {
		return
	}
	items := dto.SupplierPoolAccountsFromService(accounts)
	response.Success(c, response.PaginatedData{
		Items:    items,
		Total:    page.Total,
		Page:     page.Page,
		PageSize: page.PageSize,
		Pages:    page.Pages,
	})
}

func (h *SupplierHandler) ReviewProfile(c *gin.Context) {
	supplierID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || supplierID <= 0 {
		response.BadRequest(c, "invalid supplier id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req struct {
		Status     string `json:"status"`
		ReviewNote string `json:"review_note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	profile, err := h.supplierService.ReviewProfile(c.Request.Context(), supplierID, subject.UserID, req.Status, req.ReviewNote)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, supplierProfileAdminResponse(profile))
}

func (h *SupplierHandler) ApproveAccount(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.SupplierAccountApprovalInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	account, err := h.supplierService.ApproveAccount(c.Request.Context(), accountID, subject.UserID, req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, dto.AccountFromService(account))
}

func (h *SupplierHandler) RejectAccount(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req struct {
		RejectReason string `json:"reject_reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	account, err := h.supplierService.RejectAccount(c.Request.Context(), accountID, subject.UserID, req.RejectReason)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, dto.AccountFromService(account))
}

func (h *SupplierHandler) ReturnAccountForEdit(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req struct {
		ReviewNote string `json:"review_note"`
	}
	_ = c.ShouldBindJSON(&req)
	account, err := h.supplierService.ReturnAccountForEdit(c.Request.Context(), accountID, subject.UserID, req.ReviewNote)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, dto.AccountFromService(account))
}

func (h *SupplierHandler) RejectAccountEditRequest(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req struct {
		ReviewNote string `json:"review_note"`
	}
	_ = c.ShouldBindJSON(&req)
	account, err := h.supplierService.RejectAccountEditRequest(c.Request.Context(), accountID, subject.UserID, req.ReviewNote)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, dto.AccountFromService(account))
}

func (h *SupplierHandler) ListPricingRevisions(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	revisions, err := h.supplierService.ListAccountPricingRevisions(c.Request.Context(), accountID)
	if response.ErrorFrom(c, err) {
		return
	}
	items := make([]*dto.SupplierAccountPricingRevision, 0, len(revisions))
	for i := range revisions {
		items = append(items, dto.SupplierAccountPricingRevisionFromService(&revisions[i]))
	}
	response.Success(c, items)
}

func (h *SupplierHandler) ApprovePricingRevision(c *gin.Context) {
	revisionID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || revisionID <= 0 {
		response.BadRequest(c, "invalid revision id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req struct {
		ReviewNote string `json:"review_note"`
	}
	_ = c.ShouldBindJSON(&req)
	revision, err := h.supplierService.ApprovePricingRevision(c.Request.Context(), revisionID, subject.UserID, req.ReviewNote)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, dto.SupplierAccountPricingRevisionFromService(revision))
}

func (h *SupplierHandler) RejectPricingRevision(c *gin.Context) {
	revisionID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || revisionID <= 0 {
		response.BadRequest(c, "invalid revision id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req struct {
		ReviewNote string `json:"review_note"`
	}
	_ = c.ShouldBindJSON(&req)
	revision, err := h.supplierService.RejectPricingRevision(c.Request.Context(), revisionID, subject.UserID, req.ReviewNote)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, dto.SupplierAccountPricingRevisionFromService(revision))
}

func (h *SupplierHandler) ListSettlementStatements(c *gin.Context) {
	supplierID, _ := strconv.ParseInt(c.Query("supplier_id"), 10, 64)
	periodStart, err := service.ParseSupplierSettlementPeriodMonth(c.Query("period_month"))
	if response.ErrorFrom(c, err) {
		return
	}
	items, page, err := h.supplierService.ListSettlementStatements(c.Request.Context(), parseAdminPagination(c), service.SupplierSettlementListFilters{
		SupplierID:  supplierID,
		Status:      c.Query("status"),
		PeriodStart: periodStart,
	})
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, paginatedSupplierSettlementStatements(items, page))
}

func (h *SupplierHandler) GenerateSettlementStatement(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.SupplierSettlementGenerateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	statement, err := h.supplierService.GenerateSettlementStatement(c.Request.Context(), req, subject.UserID)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, statement)
}

func (h *SupplierHandler) ConfirmSettlementStatement(c *gin.Context) {
	statementID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || statementID <= 0 {
		response.BadRequest(c, "invalid statement id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.SupplierSettlementConfirmInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	statement, err := h.supplierService.ConfirmSettlementStatement(c.Request.Context(), statementID, subject.UserID, req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, statement)
}

func (h *SupplierHandler) MarkSettlementStatementPaid(c *gin.Context) {
	statementID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || statementID <= 0 {
		response.BadRequest(c, "invalid statement id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.SupplierSettlementPaymentInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	statement, err := h.supplierService.MarkSettlementStatementPaid(c.Request.Context(), statementID, subject.UserID, req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, statement)
}

func (h *SupplierHandler) VoidSettlementStatement(c *gin.Context) {
	statementID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || statementID <= 0 {
		response.BadRequest(c, "invalid statement id")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	statement, err := h.supplierService.VoidSettlementStatement(c.Request.Context(), statementID, subject.UserID)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, statement)
}

func paginatedSupplierSettlementStatements(items []service.SupplierSettlementStatement, page *pagination.PaginationResult) response.PaginatedData {
	return response.PaginatedData{
		Items:    dto.SupplierSettlementStatementsFromService(items),
		Total:    page.Total,
		Page:     page.Page,
		PageSize: page.PageSize,
		Pages:    page.Pages,
	}
}

func supplierProfileAdminResponse(profile *service.SupplierProfile) gin.H {
	if profile == nil {
		return gin.H{}
	}
	return gin.H{
		"id":                         profile.ID,
		"user_id":                    profile.UserID,
		"company_name":               profile.CompanyName,
		"contact_name":               profile.ContactName,
		"contact_email":              profile.ContactEmail,
		"contact_phone":              profile.ContactPhone,
		"status":                     profile.Status,
		"account_submission_enabled": profile.AccountSubmissionEnabled,
		"settlement_config":          profile.SettlementConfig,
		"notes":                      profile.Notes,
		"review_note":                profile.ReviewNote,
		"reviewed_at":                profile.ReviewedAt,
		"reviewed_by":                profile.ReviewedBy,
		"created_at":                 profile.CreatedAt,
		"updated_at":                 profile.UpdatedAt,
		"user":                       supplierAdminUserResponse(profile.User),
	}
}

func supplierAdminUserResponse(user *service.User) any {
	if user == nil {
		return nil
	}
	return gin.H{
		"id":         user.ID,
		"email":      user.Email,
		"login_name": user.LoginName,
		"username":   user.Username,
		"role":       user.Role,
		"status":     user.Status,
	}
}

func (h *SupplierHandler) ListOAuthLinks(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	rows, total, err := h.supplierService.AdminOAuthLinks(c.Request.Context(), c.Query("status"), page)
	if response.ErrorFrom(c, err) {
		return
	}
	providers, err := h.supplierService.IdentityProviders(c.Request.Context(), true)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"items": rows, "total": total, "page": page, "page_size": 20,
		"providers": providers, "callback_base": h.supplierService.OAuthCallbackBase()})
}

func (h *SupplierHandler) SetIdentityClient(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	if !ok || subject.UserID <= 0 || role != service.RoleAdmin || c.GetString("auth_method") != "jwt" {
		response.Forbidden(c, "请使用管理员账号登录后配置网站应用")
		return
	}
	var req *service.IdentityClientInput
	if c.Request.Method != http.MethodDelete {
		req = &service.IdentityClientInput{}
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(req) != nil || decoder.Decode(new(any)) != io.EOF {
			response.BadRequest(c, "网站应用信息格式有误")
			return
		}
	}
	err := h.supplierService.SetIdentityClient(c.Request.Context(), c.Param("platform"), req)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"updated": true})
	}
}

func (h *SupplierHandler) ReviewOAuthLink(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req struct {
		Decision string `json:"decision"`
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil || (req.Decision != "approve" && req.Decision != "reject") {
		response.BadRequest(c, "请确认审核操作")
		return
	}
	revoked, err := h.supplierService.ReviewOAuthLink(c.Request.Context(), id, subject.UserID, req.Decision == "approve")
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"reviewed": true, "remote_revoked": revoked})
	}
}

func (h *SupplierHandler) DispatchAccounts(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return
	}
	var req service.SupplierPoolDispatchInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	updated, err := h.supplierService.DispatchAccounts(c.Request.Context(), subject.UserID, req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"updated": updated})
}

func (h *SupplierHandler) ParkAccounts(c *gin.Context) {
	var req service.SupplierPoolParkInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	updated, err := h.supplierService.ParkAccounts(c.Request.Context(), req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"updated": updated})
}

func (h *SupplierHandler) GetDefaultPricing(c *gin.Context) {
	pricing, err := h.supplierService.GetDefaultPricing(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	items := make([]dto.ChannelModelPricing, 0, len(pricing))
	for i := range pricing {
		items = append(items, dto.ChannelModelPricingFromService(&pricing[i]))
	}
	response.Success(c, items)
}

func (h *SupplierHandler) SetDefaultPricing(c *gin.Context) {
	var req struct {
		Pricing []struct {
			Platform         string   `json:"platform"`
			Models           []string `json:"models"`
			BillingMode      string   `json:"billing_mode"`
			InputPrice       *float64 `json:"input_price"`
			OutputPrice      *float64 `json:"output_price"`
			CacheWritePrice  *float64 `json:"cache_write_price"`
			CacheReadPrice   *float64 `json:"cache_read_price"`
			ImageOutputPrice *float64 `json:"image_output_price"`
			PerRequestPrice  *float64 `json:"per_request_price"`
		} `json:"pricing"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	if req.Pricing == nil {
		response.BadRequest(c, "请提交完整的价格表，清空时请提交空数组")
		return
	}
	in := make([]service.ChannelModelPricing, 0, len(req.Pricing))
	for _, r := range req.Pricing {
		mode := service.BillingMode(r.BillingMode)
		if mode == "" {
			mode = service.BillingModeToken
		}
		in = append(in, service.ChannelModelPricing{
			Platform:         r.Platform,
			Models:           r.Models,
			BillingMode:      mode,
			InputPrice:       r.InputPrice,
			OutputPrice:      r.OutputPrice,
			CacheWritePrice:  r.CacheWritePrice,
			CacheReadPrice:   r.CacheReadPrice,
			ImageOutputPrice: r.ImageOutputPrice,
			PerRequestPrice:  r.PerRequestPrice,
		})
	}
	saved, err := h.supplierService.SetDefaultPricing(c.Request.Context(), in)
	if response.ErrorFrom(c, err) {
		return
	}
	items := make([]dto.ChannelModelPricing, 0, len(saved))
	for i := range saved {
		items = append(items, dto.ChannelModelPricingFromService(&saved[i]))
	}
	response.Success(c, items)
}

func (h *SupplierHandler) GetPoolPolicy(c *gin.Context) {
	policy, err := h.supplierService.GetPoolPolicy(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, policy)
}

func (h *SupplierHandler) SetPoolPolicy(c *gin.Context) {
	var req service.SupplierPoolPolicy
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	policy, err := h.supplierService.SetPoolPolicy(c.Request.Context(), req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, policy)
}

func (h *SupplierHandler) GetSupplyCatalog(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	book, err := h.supplierService.GetSupplyCatalog(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, book)
	}
}

func (h *SupplierHandler) SaveSupplyDraft(c *gin.Context) {
	var req struct {
		Revision *int64                `json:"revision"`
		Draft    []service.SupplyQuote `json:"draft"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	if err := c.ShouldBindJSON(&req); err != nil || req.Revision == nil || req.Draft == nil {
		response.BadRequest(c, "请检查报价草稿的格式和大小")
		return
	}
	book, err := h.supplierService.SaveSupplyDraft(c.Request.Context(), *req.Revision, req.Draft)
	if !response.ErrorFrom(c, err) {
		response.Success(c, book)
	}
}

func (h *SupplierHandler) PublishSupplyCatalog(c *gin.Context) {
	var req struct {
		Revision int64 `json:"revision"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Revision <= 0 {
		response.BadRequest(c, "请先保存草稿")
		return
	}
	book, err := h.supplierService.PublishSupplyCatalog(c.Request.Context(), req.Revision)
	if !response.ErrorFrom(c, err) {
		response.Success(c, book)
	}
}

func (h *SupplierHandler) GetPayout(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "无效的结算单")
		return
	}
	info, err := h.supplierService.GetPayout(c.Request.Context(), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, info)
	}
}
