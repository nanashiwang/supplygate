//go:build unit

package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type keyAdminUsers struct{ service.UserRepository }

func (keyAdminUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	return &service.User{ID: id, Role: service.RoleKeyAdmin, Status: service.StatusActive}, nil
}

type personalKeys struct {
	service.APIKeyRepository
	created    *service.APIKey
	usageOwner int64
}

func (r *personalKeys) Create(_ context.Context, k *service.APIKey) error {
	r.created = k
	return nil
}
func (*personalKeys) GetByID(_ context.Context, id int64) (*service.APIKey, error) {
	return &service.APIKey{ID: id, UserID: 99, Key: "foreign-key"}, nil
}
func (*personalKeys) GetKeyAndOwnerID(_ context.Context, _ int64) (string, int64, error) {
	return "foreign-key", 99, nil
}
func (r *personalKeys) VerifyOwnership(_ context.Context, userID int64, _ []int64) ([]int64, error) {
	r.usageOwner = userID
	return nil, nil
}

func TestKeyAdminPersonalKeyRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	repo := &personalKeys{}
	svc := service.NewAPIKeyService(repo, keyAdminUsers{}, nil, nil, nil, nil, &config.Config{})
	role := service.RoleKeyAdmin
	RegisterUserRoutes(r.Group("/api/v1"), &handler.Handlers{
		APIKey: handler.NewAPIKeyHandler(svc), Usage: handler.NewUsageHandler(nil, svc),
	}, func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 12})
		c.Set(string(middleware.ContextKeyUserRole), role)
	}, nil)
	request := func(method, path, body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s: %s", method, path, w.Body.String())
		require.NotContains(t, w.Body.String(), "foreign-key")
	}
	request("POST", "/keys", `{"name":"personal","user_id":99}`, http.StatusOK)
	require.Equal(t, int64(12), repo.created.UserID)
	request("GET", "/keys/7", "", 403)
	request("PUT", "/keys/7", `{"name":"other"}`, 403)
	request("DELETE", "/keys/7", "", 403)
	request("POST", "/usage/dashboard/api-keys-usage", `{"api_key_ids":[7]}`, 200)
	require.Equal(t, int64(12), repo.usageOwner)
	for _, path := range []string{"/usage", "/usage/dashboard/stats", "/subscriptions", "/groups/available", "/channels/available", "/marketplace/suppliers", "/user/aff"} {
		request("GET", path, "", 403)
	}
	for _, role = range []string{service.RoleUser, service.RoleSupplier, "unknown"} {
		request("GET", "/keys", "", 403)
		request("POST", "/keys", `{"name":"personal"}`, 403)
		request("POST", "/usage/dashboard/api-keys-usage", `{"api_key_ids":[7]}`, 403)
	}
}
