package handler

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func (h *SupplierHandler) SupplyOAuthProviders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	response.Success(c, h.supplierService.SupplyOAuthProviders())
}

func bindSupplyOAuth(c *gin.Context, input any) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Unauthorized")
		return 0, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ShouldBindJSON(input) != nil {
		response.BadRequest(c, "授权请求格式有误，请重新授权")
		return 0, false
	}
	return subject.UserID, true
}

func (h *SupplierHandler) StartSupplyOAuth(c *gin.Context) {
	var req struct {
		Platform string `json:"platform"`
		Project  string `json:"project_id"`
		Consent  bool   `json:"consent"`
	}
	userID, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	start, err := h.supplierService.StartSupplyOAuth(c.Request.Context(), userID, req.Platform, req.Project, req.Consent)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, start)
}

func (h *SupplierHandler) CompleteSupplyOAuth(c *gin.Context) {
	var req struct {
		State string `json:"state"`
		Code  string `json:"code"`
	}
	userID, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	result, err := h.supplierService.CompleteSupplyOAuth(c.Request.Context(), userID, req.State, req.Code)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}

func (h *SupplierHandler) CancelSupplyOAuth(c *gin.Context) {
	var req struct {
		GrantID string `json:"grant_id"`
	}
	userID, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	if response.ErrorFrom(c, h.supplierService.CancelSupplyOAuth(c.Request.Context(), userID, req.GrantID)) {
		return
	}
	response.Success(c, gin.H{"cancelled": true})
}
