package middleware

import (
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// AdminOnly 管理员权限中间件
// 必须在JWTAuth中间件之后使用
func AdminOnly() gin.HandlerFunc {
	return requireRole(func(role string) bool { return role == service.RoleAdmin }, "Admin access required")
}

// GatewayKeysOnly grants access to the signed-in user's own keys and their usage.
func GatewayKeysOnly() gin.HandlerFunc {
	return requireRole(service.CanUseGateway, "Gateway key access required")
}

func requireRole(allowed func(string) bool, message string) gin.HandlerFunc {
	return func(c *gin.Context) {
		role, ok := GetUserRoleFromContext(c)
		if !ok {
			AbortWithError(c, 401, "UNAUTHORIZED", "User not found in context")
			return
		}

		if !allowed(role) {
			AbortWithError(c, 403, "FORBIDDEN", message)
			return
		}

		c.Next()
	}
}
