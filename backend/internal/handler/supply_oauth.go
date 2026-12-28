package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *SupplierHandler) SupplyOAuthProviders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	providers, err := h.supplierService.IdentityProviders(c.Request.Context(), false)
	if !response.ErrorFrom(c, err) {
		response.Success(c, providers)
	}
}

func bindSupplyOAuth(c *gin.Context, input any) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Unauthorized")
		return 0, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "授权请求格式有误，请重新授权")
		return 0, false
	}
	return subject.UserID, true
}

func (h *SupplierHandler) StartSupplyOAuth(c *gin.Context) {
	var req struct {
		Platform   string `json:"platform"`
		Consent    bool   `json:"consent"`
		ReverifyID int64  `json:"reverify_id"`
	}
	userID, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	start, err := h.supplierService.StartIdentityOAuthForLink(c.Request.Context(), userID, req.Platform, req.Consent, req.ReverifyID)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, start)
}

func (h *SupplierHandler) CompleteSupplyOAuth(c *gin.Context) {
	var req struct {
		Platform string `json:"platform"`
		Issuer   string `json:"issuer"`
		Session  string `json:"session_id"`
		State    string `json:"state"`
		Code     string `json:"code"`
	}
	userID, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	result, err := h.supplierService.CompleteIdentityOAuth(c.Request.Context(), userID, req.Platform, req.Session, req.State, req.Code, req.Issuer)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}

func (h *SupplierHandler) CancelSupplyOAuth(c *gin.Context) {
	var req struct {
		GrantID  string `json:"grant_id"`
		Platform string `json:"platform"`
		Session  string `json:"session_id"`
		State    string `json:"state"`
	}
	userID, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	var err error
	if req.GrantID != "" && req.Platform == "" && req.Session == "" && req.State == "" {
		// A tab opened before the upgrade can still discard an old project ticket.
		err = h.supplierService.CancelSupplyOAuth(c.Request.Context(), userID, req.GrantID)
	} else {
		err = h.supplierService.CancelIdentityOAuth(c.Request.Context(), userID, req.Platform, req.Session, req.State)
	}
	if response.ErrorFrom(c, err) {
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

func (h *SupplierHandler) SupplyMarket(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	market, err := h.supplierService.SupplyMarket(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, market)
	}
}

func (h *SupplierHandler) StartAntigravityOAuth(c *gin.Context) {
	var req struct {
		Channel string `json:"channel"`
		Consent bool   `json:"consent"`
	}
	uid, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	start, err := h.supplierService.StartSupplyAntigravity(c.Request.Context(), uid, req.Channel, req.Consent)
	if !response.ErrorFrom(c, err) {
		response.Success(c, start)
	}
}

func (h *SupplierHandler) CompleteAntigravityOAuth(c *gin.Context) {
	var req struct {
		service.SupplyAntigravityProxy
		State string `json:"state"`
		Code  string `json:"code"`
	}
	uid, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	result, err := h.supplierService.CompleteSupplyAntigravity(c.Request.Context(), uid, req.State, req.Code, req.SupplyAntigravityProxy)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *SupplierHandler) ImportAntigravityRefreshToken(c *gin.Context) {
	var req struct {
		service.SupplyAntigravityProxy
		RefreshToken string `json:"refresh_token"`
		Channel      string `json:"channel"`
		Consent      bool   `json:"consent"`
	}
	uid, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	result, err := h.supplierService.StartAntigravityGrant(c.Request.Context(), uid, req.Channel, req.RefreshToken, req.Consent, req.SupplyAntigravityProxy)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}

func (h *SupplierHandler) StartProjectOAuth(c *gin.Context) {
	var req struct {
		Project string `json:"project_id"`
		Consent bool   `json:"consent"`
		Channel string `json:"channel"`
	}
	uid, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	start, err := h.supplierService.StartSupplyProject(c.Request.Context(), uid, req.Channel, req.Project, req.Consent)
	if !response.ErrorFrom(c, err) {
		response.Success(c, start)
	}
}

func (h *SupplierHandler) CompleteProjectOAuth(c *gin.Context) {
	var req struct {
		State string `json:"state"`
		Code  string `json:"code"`
	}
	uid, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	result, err := h.supplierService.CompleteSupplyOAuth(c.Request.Context(), uid, req.State, req.Code)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *SupplierHandler) StartGeminiSubscription(c *gin.Context) {
	var req struct {
		Channel   string `json:"channel"`
		OAuthType string `json:"oauth_type"`
		Project   string `json:"project_id"`
		Consent   bool   `json:"consent"`
	}
	uid, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	start, err := h.supplierService.StartSupplyGemini(c.Request.Context(), uid, req.Channel, req.OAuthType, req.Project, req.Consent)
	if !response.ErrorFrom(c, err) {
		response.Success(c, start)
	}
}

func (h *SupplierHandler) CompleteGeminiSubscription(c *gin.Context) {
	var req struct {
		State string `json:"state"`
		Code  string `json:"code"`
	}
	uid, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	result, err := h.supplierService.CompleteSupplyGemini(c.Request.Context(), uid, req.State, req.Code)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}
