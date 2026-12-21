package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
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
		Platform string `json:"platform"`
		Consent  bool   `json:"consent"`
	}
	userID, ok := bindSupplyOAuth(c, &req)
	if !ok {
		return
	}
	start, err := h.supplierService.StartIdentityOAuth(c.Request.Context(), userID, req.Platform, req.Consent)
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

// Sub2API built-in OAuth flows for supplier account onboarding (no web app registration required).

func (h *SupplierHandler) GenerateClaudeAuthURL(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	result, err := h.supplierService.GenerateClaudeAuthURL(c.Request.Context(), false)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}

func (h *SupplierHandler) GenerateClaudeSetupTokenURL(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	result, err := h.supplierService.GenerateClaudeAuthURL(c.Request.Context(), true)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}

func (h *SupplierHandler) ExchangeClaudeCode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		SessionID string `json:"session_id" binding:"required"`
		Code      string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	tokenInfo, err := h.supplierService.ExchangeClaudeCode(c.Request.Context(), req.SessionID, req.Code)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, tokenInfo)
}

func (h *SupplierHandler) GenerateOpenAIAuthURL(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		RedirectURI string `json:"redirect_uri"`
	}
	_ = c.ShouldBindJSON(&req)
	result, err := h.supplierService.GenerateOpenAIAuthURL(c.Request.Context(), req.RedirectURI)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}

func (h *SupplierHandler) ExchangeOpenAICode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		SessionID   string `json:"session_id" binding:"required"`
		Code        string `json:"code" binding:"required"`
		State       string `json:"state" binding:"required"`
		RedirectURI string `json:"redirect_uri"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	tokenInfo, err := h.supplierService.ExchangeOpenAICode(c.Request.Context(), req.SessionID, req.Code, req.State, req.RedirectURI)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, tokenInfo)
}

func (h *SupplierHandler) GetGeminiOAuthCapabilities(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	response.Success(c, h.supplierService.GetGeminiOAuthCapabilities())
}

func (h *SupplierHandler) GenerateGeminiAuthURL(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		ProjectID string `json:"project_id"`
		OAuthType string `json:"oauth_type"`
		TierID    string `json:"tier_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		req.OAuthType = "code_assist"
	}
	redirectURI := deriveSupplierGeminiRedirectURI(c)
	result, err := h.supplierService.GenerateGeminiAuthURL(c.Request.Context(), redirectURI, req.ProjectID, req.OAuthType, req.TierID)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "OAuth client not configured") ||
			strings.Contains(msg, "requires your own OAuth Client") ||
			strings.Contains(msg, "requires a custom OAuth Client") ||
			strings.Contains(msg, "GEMINI_CLI_OAUTH_CLIENT_SECRET_MISSING") ||
			strings.Contains(msg, "built-in Gemini CLI OAuth client_secret is not configured") {
			response.BadRequest(c, "Failed to generate auth URL: "+msg)
			return
		}
		if response.ErrorFrom(c, err) {
			return
		}
		return
	}
	response.Success(c, result)
}

func (h *SupplierHandler) ExchangeGeminiCode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		SessionID string `json:"session_id" binding:"required"`
		State     string `json:"state" binding:"required"`
		Code      string `json:"code" binding:"required"`
		OAuthType string `json:"oauth_type"`
		TierID    string `json:"tier_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	tokenInfo, err := h.supplierService.ExchangeGeminiCode(c.Request.Context(), req.SessionID, req.State, req.Code, req.OAuthType, req.TierID)
	if err != nil {
		response.BadRequest(c, "Failed to exchange code: "+err.Error())
		return
	}
	response.Success(c, tokenInfo)
}

func deriveSupplierGeminiRedirectURI(c *gin.Context) string {
	origin := strings.TrimSpace(c.GetHeader("Origin"))
	if origin != "" {
		return strings.TrimRight(origin, "/") + "/auth/callback"
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if xfProto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); xfProto != "" {
		scheme = strings.TrimSpace(strings.Split(xfProto, ",")[0])
	}
	host := strings.TrimSpace(c.Request.Host)
	if xfHost := strings.TrimSpace(c.GetHeader("X-Forwarded-Host")); xfHost != "" {
		host = strings.TrimSpace(strings.Split(xfHost, ",")[0])
	}
	return fmt.Sprintf("%s://%s/auth/callback", scheme, host)
}
