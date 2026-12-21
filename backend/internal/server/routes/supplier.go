package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func RegisterSupplierRoutes(
	v1 *gin.RouterGroup,
	h *handler.Handlers,
	jwtAuth middleware.JWTAuthMiddleware,
	trustedProxies ...string,
) {
	workspace := v1.Group("/supplier")
	workspace.Use(gin.HandlerFunc(jwtAuth), middleware.SupplyWorkspace(h.SupplierService))

	workspace.GET("/endpoints", func(c *gin.Context) { response.Success(c, service.SupplyEndpoints()) })
	workspace.GET("/oauth/providers", h.Supplier.SupplyOAuthProviders)
	workspace.GET("/oauth/links", h.Supplier.PersonalLinks)
	workspace.DELETE("/oauth/links/:id", middleware.SecureSupplyTransport(trustedProxies), h.Supplier.DisconnectPersonalLink)
	workspace.POST("/oauth/cancel", middleware.SecureSupplyTransport(trustedProxies), h.Supplier.CancelSupplyOAuth)
	workspace.GET("/model-pricing", h.Supplier.ModelPricing)
	workspace.GET("/default-pricing", h.Supplier.GetDefaultPricing)
	workspace.GET("/profile", h.Supplier.GetProfile)
	workspace.PUT("/profile", h.Supplier.ApplyProfile)
	workspace.GET("/usage/summary", h.Supplier.UsageSummary)
	workspace.GET("/dashboard/stats", h.Supplier.DashboardStats)
	workspace.GET("/dashboard/workload", h.Supplier.Workload)
	workspace.GET("/dashboard/report", h.Supplier.UsageReport)
	workspace.GET("/dashboard/trend", h.Supplier.DashboardTrend)
	workspace.GET("/dashboard/models", h.Supplier.DashboardModels)
	workspace.GET("/dashboard/recent", h.Supplier.DashboardRecent)
	workspace.GET("/settlement-statements", h.Supplier.ListSettlementStatements)

	workspace.GET("/accounts", h.Supplier.ListAccounts)
	workspace.GET("/accounts/:id/pricing-revisions", h.Supplier.ListPricingRevisions)
	workspace.DELETE("/accounts/:id", h.Supplier.WithdrawAccount)

	supplier := workspace.Group("")
	supplier.Use(middleware.SupplySubmissionAllowed())
	{
		supplier.GET("/models", h.Supplier.ListModels)
		supplier.GET("/gemini/oauth/capabilities", h.Supplier.GetGeminiOAuthCapabilities)
		secure := supplier.Group("", middleware.SecureSupplyTransport(trustedProxies))
		secure.POST("/oauth/start", h.Supplier.StartSupplyOAuth)
		secure.POST("/oauth/complete", h.Supplier.CompleteSupplyOAuth)
		secure.GET("/oauth/links/:id/models", h.Supplier.PersonalModels)
		secure.POST("/oauth/links/:id/invoke", h.Supplier.InvokePersonalModel)

		// Sub2API built-in OAuth flows (no web app registration required)
		secure.POST("/accounts/generate-auth-url", h.Supplier.GenerateClaudeAuthURL)
		secure.POST("/accounts/generate-setup-token-url", h.Supplier.GenerateClaudeSetupTokenURL)
		secure.POST("/accounts/exchange-code", h.Supplier.ExchangeClaudeCode)
		secure.POST("/accounts/exchange-setup-token-code", h.Supplier.ExchangeClaudeCode)
		secure.POST("/openai/generate-auth-url", h.Supplier.GenerateOpenAIAuthURL)
		secure.POST("/openai/exchange-code", h.Supplier.ExchangeOpenAICode)
		secure.POST("/gemini/oauth/auth-url", h.Supplier.GenerateGeminiAuthURL)
		secure.POST("/gemini/oauth/exchange-code", h.Supplier.ExchangeGeminiCode)

		secure.POST("/accounts/test", h.Supplier.TestAccount)
		secure.POST("/accounts/:id/test", h.Supplier.TestAccountUpdate)
		secure.POST("/accounts", h.Supplier.CreateAccount)
		secure.PUT("/accounts/:id", h.Supplier.UpdateAccount)
		secure.POST("/accounts/:id/reauthorize", h.Supplier.ReauthorizeAccount)
		supplier.POST("/accounts/:id/edit-request", h.Supplier.RequestAccountEdit)
		supplier.POST("/accounts/:id/pricing-change", h.Supplier.SubmitPricingChange)
	}
}
