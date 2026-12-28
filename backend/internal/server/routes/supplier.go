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
	workspace.GET("/catalog", h.Supplier.SupplyMarket)
	workspace.GET("/default-pricing", h.Supplier.GetDefaultPricing)
	workspace.GET("/usage/summary", h.Supplier.UsageSummary)
	workspace.GET("/dashboard/stats", h.Supplier.DashboardStats)
	workspace.GET("/dashboard/workload", h.Supplier.Workload)
	workspace.GET("/dashboard/report", h.Supplier.UsageReport)
	workspace.GET("/dashboard/bill-breakdown", h.Supplier.BillBreakdown)
	workspace.GET("/dashboard/trend", h.Supplier.DashboardTrend)
	workspace.GET("/dashboard/models", h.Supplier.DashboardModels)
	workspace.GET("/dashboard/recent", h.Supplier.DashboardRecent)
	workspace.GET("/settlement-statements", h.Supplier.ListSettlementStatements)
	workspace.GET("/settlement-statements/:id/accounts", h.Supplier.StatementAccountBreakdown)
	workspace.POST("/settlement-statements/:id/payout", middleware.SecureSupplyTransport(trustedProxies), h.Supplier.RequestPayout)
	workspace.POST("/settlement-statements/:id/received", middleware.SecureSupplyTransport(trustedProxies), h.Supplier.AcknowledgePayout)
	workspace.GET("/finance/overview", h.Supplier.FinanceOverview)
	workspace.GET("/finance/realtime-accounts", h.Supplier.RealtimeAccountBreakdown)
	workspace.GET("/finance/ledger", h.Supplier.BalanceLedger)
	workspace.PUT("/finance/payout-password", middleware.SecureSupplyTransport(trustedProxies), h.Supplier.SetPayoutPassword)
	workspace.GET("/withdrawals", h.Supplier.ListWithdrawals)
	workspace.POST("/withdrawals", middleware.SecureSupplyTransport(trustedProxies), h.Supplier.CreateWithdrawal)
	workspace.POST("/withdrawals/:id/cancel", h.Supplier.CancelWithdrawal)

	workspace.GET("/accounts", h.Supplier.ListAccounts)
	workspace.GET("/accounts/summary", h.Supplier.AccountsSummary)
	workspace.GET("/accounts/:id/pricing-revisions", h.Supplier.ListPricingRevisions)
	workspace.DELETE("/accounts/:id", h.Supplier.WithdrawAccount)

	supplier := workspace.Group("")
	supplier.Use(middleware.SupplySubmissionAllowed())
	{
		supplier.GET("/models", h.Supplier.ListModels)
		secure := supplier.Group("", middleware.SecureSupplyTransport(trustedProxies))
		secure.POST("/gemini/oauth/start", h.Supplier.StartGeminiSubscription)
		secure.POST("/gemini/oauth/complete", h.Supplier.CompleteGeminiSubscription)
		secure.POST("/antigravity/oauth/start", h.Supplier.StartAntigravityOAuth)
		secure.POST("/antigravity/oauth/complete", h.Supplier.CompleteAntigravityOAuth)
		secure.POST("/antigravity/oauth/refresh-token", h.Supplier.ImportAntigravityRefreshToken)
		secure.POST("/project/start", h.Supplier.StartProjectOAuth)
		secure.POST("/project/complete", h.Supplier.CompleteProjectOAuth)
		secure.POST("/oauth/start", h.Supplier.StartSupplyOAuth)
		secure.POST("/oauth/complete", h.Supplier.CompleteSupplyOAuth)
		secure.GET("/oauth/links/:id/models", h.Supplier.PersonalModels)
		secure.POST("/oauth/links/:id/invoke", h.Supplier.InvokePersonalModel)
		secure.POST("/proxy/test", h.Supplier.TestProxy)
		secure.POST("/accounts/test", h.Supplier.TestAccount)
		secure.POST("/accounts/:id/test", h.Supplier.TestAccountUpdate)
		secure.POST("/accounts", h.Supplier.CreateAccount)
		secure.PUT("/accounts/:id", h.Supplier.UpdateAccount)
	}
}
