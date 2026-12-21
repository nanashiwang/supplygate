//go:build unit

package routes

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRegisterSupplierRoutesRemovesApplyAndKeepsDashboardProfileScoped(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	v1 := router.Group("/api/v1")
	jwt := middleware.JWTAuthMiddleware(func(c *gin.Context) { c.Next() })

	RegisterSupplierRoutes(v1, &handler.Handlers{
		Admin:    &handler.AdminHandlers{},
		Supplier: handler.NewSupplierHandler(nil),
	}, jwt)

	routes := map[string]bool{}
	for _, route := range router.Routes() {
		routes[route.Method+" "+route.Path] = true
	}

	require.False(t, routes[http.MethodPost+" /api/v1/supplier/apply"])
	require.True(t, routes[http.MethodPut+" /api/v1/supplier/profile"])
	require.True(t, routes[http.MethodGet+" /api/v1/supplier/dashboard/stats"])
	require.True(t, routes[http.MethodGet+" /api/v1/supplier/usage/summary"])
	require.True(t, routes[http.MethodPost+" /api/v1/supplier/accounts"])
	require.True(t, routes[http.MethodPost+" /api/v1/supplier/accounts/:id/reauthorize"])
	require.True(t, routes[http.MethodGet+" /api/v1/supplier/default-pricing"])
	require.True(t, routes[http.MethodDelete+" /api/v1/supplier/accounts/:id"])
	allowed := map[string]bool{
		"GET /api/v1/supplier/oauth/providers":                   true,
		"POST /api/v1/supplier/oauth/start":                      true,
		"POST /api/v1/supplier/oauth/complete":                   true,
		"POST /api/v1/supplier/oauth/cancel":                     true,
		"GET /api/v1/supplier/oauth/links":                       true,
		"DELETE /api/v1/supplier/oauth/links/:id":                true,
		"GET /api/v1/supplier/oauth/links/:id/models":            true,
		"POST /api/v1/supplier/oauth/links/:id/invoke":           true,
		"POST /api/v1/supplier/accounts/generate-auth-url":       true,
		"POST /api/v1/supplier/accounts/generate-setup-token-url": true,
		"POST /api/v1/supplier/accounts/exchange-code":           true,
		"POST /api/v1/supplier/accounts/exchange-setup-token-code": true,
		"POST /api/v1/supplier/openai/generate-auth-url":         true,
		"POST /api/v1/supplier/openai/exchange-code":             true,
		"POST /api/v1/supplier/gemini/oauth/auth-url":            true,
		"POST /api/v1/supplier/gemini/oauth/exchange-code":       true,
		"GET /api/v1/supplier/gemini/oauth/capabilities":         true,
	}
	for route := range allowed {
		require.True(t, routes[route], route)
	}
	for route := range routes {
		if allowed[route] {
			continue
		}
		for _, forbidden := range []string{"/oauth", "/exchange-code", "/cookie-auth", "/refresh-token", "/generate-auth-url", "/groups", "/proxies"} {
			require.NotContains(t, route, forbidden)
		}
	}
}
