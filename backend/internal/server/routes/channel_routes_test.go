//go:build unit

package routes

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestChannelRoutesKeepPricingAndAccountHealthWithoutProbes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	v1 := router.Group("/api/v1")
	h := &handler.Handlers{Admin: &handler.AdminHandlers{}}
	auth := func(c *gin.Context) { c.Next() }
	RegisterAdminRoutes(v1, h, auth)
	RegisterUserRoutes(v1, h, auth, nil)

	registered := map[string]bool{}
	for _, route := range router.Routes() {
		require.NotContains(t, route.Path, "/channel-monitor")
		registered[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{
		"GET /api/v1/admin/suppliers/catalog",
		"GET /api/v1/admin/channels",
		"GET /api/v1/channels/available",
		"GET /api/v1/admin/ops/account-availability",
		"POST /api/v1/admin/accounts/:id/test",
		"GET /api/v1/admin/accounts/:id/scheduled-test-plans",
	} {
		require.True(t, registered[route], route)
	}
}
