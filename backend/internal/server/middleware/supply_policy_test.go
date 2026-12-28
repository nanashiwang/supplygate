//go:build unit

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLegacyContributorKeysCannotCallGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, role := range []string{service.RoleUser, service.RoleSupplier} {
		for _, mode := range []string{config.RunModeSimple, config.RunModeStandard} {
			t.Run(role+"/"+mode, func(t *testing.T) {
				svc := newTestAPIKeyService(fakeAPIKeyRepo{getByKey: func(_ context.Context, key string) (*service.APIKey, error) {
					return &service.APIKey{ID: 91, Key: key, UserID: 44, Status: service.StatusActive, User: &service.User{ID: 44, Status: service.StatusActive, Role: role, Balance: 100}}, nil
				}})
				cfg := &config.Config{RunMode: mode}
				r := gin.New()
				r.GET("/v1/models", gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)), func(c *gin.Context) { c.Status(200) })
				r.GET("/v1beta/models", APIKeyAuthWithSubscriptionGoogle(svc, nil, cfg), func(c *gin.Context) { c.Status(200) })
				for _, route := range []string{"/v1/models", "/v1beta/models"} {
					w := httptest.NewRecorder()
					req := httptest.NewRequest(http.MethodGet, route, nil)
					req.Header.Set("Authorization", "Bearer old-test-key")
					req.Header.Set("X-Goog-Api-Key", "old-test-key")
					r.ServeHTTP(w, req)
					require.Equal(t, http.StatusForbidden, w.Code, route)
					require.Contains(t, w.Body.String(), "administrator")
				}
			})
		}
	}
}

func TestSupplyConnectionRequiresSecureTransport(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/connect", SecureSupplyTransport([]string{"192.0.2.8/32"}), func(c *gin.Context) { c.Status(204) })
	for _, tt := range []struct {
		peer, scheme, proto string
		status              int
	}{
		{"127.0.0.1:8080", "http", "", 204},
		{"192.0.2.9:8080", "https", "", 204},
		{"192.0.2.8:8080", "http", "https", 204},
		{"192.0.2.8:8080", "http", "http", 403},
		{"192.0.2.9:8080", "http", "https", 403},
		{"192.0.2.9:8080", "http", "", 403},
	} {
		req := httptest.NewRequest(http.MethodPost, tt.scheme+"://example.test/connect", nil)
		req.RemoteAddr = tt.peer
		req.Header.Set("X-Forwarded-Proto", tt.proto)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, tt.status, w.Code, tt)
	}
}

type supplyAccessStub struct{ enabled bool }

func (s supplyAccessStub) EnsureSupplyWorkspace(_ context.Context, id int64) (*service.SupplierProfile, bool, error) {
	return &service.SupplierProfile{UserID: id}, s.enabled, nil
}
func TestSupplyWorkspaceSeparatesReadWithdrawAndSubmit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		role        string
		enabled     bool
		read, write int
	}{
		{service.RoleUser, true, 204, 204},
		{service.RoleSupplier, true, 204, 204},
		{service.RoleKeyAdmin, true, 204, 204},
		{service.RoleKeyAdmin, false, 204, 403},
		{service.RoleUser, false, 204, 403},
		{service.RoleAdmin, true, 403, 403},
	} {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set(string(ContextKeyUserRole), tc.role)
			c.Set(string(ContextKeyUser), AuthSubject{UserID: 5})
		}, SupplyWorkspace(supplyAccessStub{tc.enabled}))
		pass := func(c *gin.Context) { c.Status(204) }
		r.GET("/accounts", pass)
		r.DELETE("/accounts", pass)
		r.POST("/accounts", SupplySubmissionAllowed(), pass)
		for method, expected := range map[string]int{"GET": tc.read, "DELETE": tc.read, "POST": tc.write} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(method, "/accounts", nil))
			require.Equal(t, expected, w.Code)
		}
	}
}

func TestKeyAdminCanCallScopedGatewayWithoutAdminAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, mode := range []string{config.RunModeSimple, config.RunModeStandard} {
		t.Run(mode, func(t *testing.T) {
			cfg := &config.Config{RunMode: mode}
			svc := newTestAPIKeyService(fakeAPIKeyRepo{getByKey: func(_ context.Context, key string) (*service.APIKey, error) {
				return &service.APIKey{ID: 91, Key: key, UserID: 44, Status: service.StatusActive, PoolScopes: []string{service.PoolScopeGeminiAPI},
					User: &service.User{ID: 44, Status: service.StatusActive, Role: service.RoleKeyAdmin, Concurrency: 3}}, nil
			}})
			r := gin.New()
			check := func(c *gin.Context) {
				role, _ := GetUserRoleFromContext(c)
				require.Equal(t, service.RoleKeyAdmin, role)
				require.True(t, service.IsAllPoolScheduling(c.Request.Context()))
				require.Equal(t, []string{service.PoolScopeGeminiAPI}, service.PoolScopesFromContext(c.Request.Context()))
				subject, _ := GetAuthSubjectFromContext(c)
				require.Equal(t, 3, subject.Concurrency)
				c.Status(204)
			}
			r.GET("/v1/models", gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)), RequireGroupAssignment(nil, AnthropicErrorWriter), check)
			r.GET("/v1beta/models", APIKeyAuthGoogle(svc, cfg), RequireGroupAssignment(nil, GoogleErrorWriter), check)
			for _, path := range []string{"/v1/models", "/v1beta/models"} {
				req := httptest.NewRequest(http.MethodGet, path, nil)
				req.Header.Set("Authorization", "Bearer gateway-test-key")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				require.Equal(t, 204, w.Code, w.Body.String())
			}
		})
	}
}
