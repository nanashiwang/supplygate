//go:build unit

package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestIdentityAdminWritesRequireTrustedTransportAndAdminLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		method, role, auth, peer string
		want                     int
	}{
		{"PUT", service.RoleAdmin, "jwt", "192.0.2.1:8000", http.StatusForbidden},
		{"PUT", service.RoleUser, "jwt", "127.0.0.1:8000", http.StatusForbidden},
		{"DELETE", service.RoleAdmin, "admin_api_key", "127.0.0.1:8000", http.StatusForbidden},
		{"PUT", service.RoleAdmin, "jwt", "127.0.0.1:8000", http.StatusBadRequest},
		{"PUT", service.RoleAdmin, "jwt", "192.0.2.2:8000", http.StatusBadRequest},
	} {
		router := gin.New()
		g := router.Group("/admin", func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 12})
			c.Set(string(middleware.ContextKeyUserRole), tt.role)
			c.Set("auth_method", tt.auth)
			c.Next()
		})
		h := &handler.Handlers{Admin: &handler.AdminHandlers{Supplier: admin.NewSupplierHandler(nil)}}
		registerSupplierAdminRoutes(g, h, "192.0.2.2")
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tt.method, "/admin/suppliers/oauth/clients/openai", strings.NewReader(`{"client_secret":"sensitive-value","issuer":"untrusted"}`))
		r.RemoteAddr = tt.peer
		if strings.HasPrefix(tt.peer, "192.") {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		router.ServeHTTP(w, r)
		require.Equal(t, tt.want, w.Code)
		require.NotContains(t, w.Body.String(), "sensitive-value")
	}
}

func TestIdentityRejectsProjectGrantAndUserSuppliedSecrets(t *testing.T) {
	h := handler.NewSupplierHandler(nil)
	for _, req := range []struct{ path, body string }{
		{"start", `{"platform":"gemini","project_id":"old-project","consent":true}`},
		{"start", `{"platform":"openai","consent":true,"mode":"plan"}`},
		{"start", `{"platform":"anthropic","consent":true,"user_id":2}`},
		{"start", `{"platform":"openai","redirect_uri":"https://example.org","consent":true}`},
		{"complete", `{"platform":"openai","access_token":"sensitive-value"}`},
		{"complete", `{"platform":"anthropic","code":"sensitive-value"} {}`},
		{"complete", strings.Repeat("a", 8193)},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 12})
		c.Request = httptest.NewRequest("POST", "/supplier/oauth/"+req.path, strings.NewReader(req.body))
		if req.path == "start" {
			h.StartSupplyOAuth(c)
		} else {
			h.CompleteSupplyOAuth(c)
		}
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.NotContains(t, w.Body.String(), "sensitive-value")
	}
}
