package middleware

import (
	"context"
	"net/http"
	"net/netip"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type supplyWorkspaceService interface {
	EnsureSupplyWorkspace(ctx context.Context, userID int64) (*service.SupplierProfile, bool, error)
}

const canSubmitSupply = "supply_submission_allowed"

// SupplyWorkspace always derives ownership from the JWT. A restriction on new
// submissions must never prevent viewing settlement history or withdrawing access.
func SupplyWorkspace(suppliers supplyWorkspaceService) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := GetAuthSubjectFromContext(c)
		role, found := GetUserRoleFromContext(c)
		if !ok || !found {
			AbortWithError(c, http.StatusUnauthorized, "UNAUTHORIZED", "Sign in to continue")
			return
		}
		if role != service.RoleUser && role != service.RoleSupplier {
			AbortWithError(c, http.StatusForbidden, "PROVIDER_REQUIRED", "仅普通用户可访问供给工作台")
			return
		}
		_, allowed, err := suppliers.EnsureSupplyWorkspace(c.Request.Context(), subject.UserID)
		if err != nil {
			AbortWithError(c, http.StatusServiceUnavailable, "SUPPLY_WORKSPACE_UNAVAILABLE", "暂时无法打开工作台，请稍后重试")
			return
		}
		c.Set(canSubmitSupply, allowed)
		c.Next()
	}
}

func SupplySubmissionAllowed() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !c.GetBool(canSubmitSupply) {
			AbortWithError(c, http.StatusForbidden, "SUPPLY_SUBMISSION_DISABLED", "当前账号暂停录入，请通过工单联系管理员")
			return
		}
		c.Next()
	}
}

// SecureSupplyTransport permits local development or an explicitly trusted
// TLS terminator. A client-supplied forwarding header alone is insufficient.
func SecureSupplyTransport(trustedProxies []string) gin.HandlerFunc {
	var prefixes []netip.Prefix
	for _, raw := range trustedProxies {
		if addr, err := netip.ParseAddr(raw); err == nil {
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
		} else if prefix, err := netip.ParsePrefix(raw); err == nil {
			prefixes = append(prefixes, prefix)
		}
	}
	return func(c *gin.Context) {
		peer, _ := netip.ParseAddr(c.RemoteIP())
		peer = peer.Unmap()
		secure := c.Request.TLS != nil || (peer.IsLoopback() && c.GetHeader("X-Forwarded-For") == "" && c.GetHeader("X-Forwarded-Proto") == "")
		if strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
			for _, prefix := range prefixes {
				if prefix.Contains(peer) {
					secure = true
					break
				}
			}
		}
		if !secure {
			AbortWithError(c, http.StatusForbidden, "SECURE_SUPPLY_REQUIRED", "请通过 HTTPS 安全连接录入授权")
			return
		}
		c.Next()
	}
}
