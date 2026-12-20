package handler

import (
	"net/http"
	"strconv"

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
		Platform string `json:"platform"`
		Issuer   string `json:"issuer"`
		State    string `json:"state"`
		Code     string `json:"code"`
	}
	userID, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	if req.Platform != "" && req.Platform != "gemini" {
		link, err := h.supplierService.CompletePersonalOAuth(c.Request.Context(), userID, req.Platform, req.State, req.Code, req.Issuer)
		if !response.ErrorFrom(c, err) {
			response.Success(c, link)
		}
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

func personalOwner(c *gin.Context) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	sub, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || sub.UserID <= 0 {
		response.Unauthorized(c, "Unauthorized")
		return 0, false
	}
	return sub.UserID, true
}

func (h *SupplierHandler) PersonalLinks(c *gin.Context) {
	uid, ok := personalOwner(c)
	if !ok {
		return
	}
	links, err := h.supplierService.MyOAuthLinks(c.Request.Context(), uid)
	if !response.ErrorFrom(c, err) {
		response.Success(c, links)
	}
}

func (h *SupplierHandler) DisconnectPersonalLink(c *gin.Context) {
	uid, ok := personalOwner(c)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	revoked, err := h.supplierService.DisconnectOAuthLink(c.Request.Context(), id, uid)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"disconnected": true, "remote_revoked": revoked})
	}
}

func (h *SupplierHandler) PersonalModels(c *gin.Context) {
	uid, ok := personalOwner(c)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	models, err := h.supplierService.PersonalOAuthModels(c.Request.Context(), uid, id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, models)
	}
}

func (h *SupplierHandler) InvokePersonalModel(c *gin.Context) {
	var req struct {
		Model   string `json:"model"`
		Prompt  string `json:"prompt"`
		Consent bool   `json:"consent"`
	}
	uid, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	answer, err := h.supplierService.InvokePersonalOAuth(c.Request.Context(), uid, id, req.Model, req.Prompt, req.Consent)
	if !response.ErrorFrom(c, err) {
		response.Success(c, answer)
	}
}
