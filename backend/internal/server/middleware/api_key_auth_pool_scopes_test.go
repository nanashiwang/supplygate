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

func TestAPIKeyAuthAttachesPoolScopesToContext(t *testing.T) {
	gin.SetMode(gin.TestMode)

	adminUser := &service.User{
		ID:          1,
		Role:        service.RoleAdmin,
		Status:      service.StatusActive,
		Balance:     100,
		Concurrency: 5,
	}
	scopedKey := &service.APIKey{
		ID:         201,
		UserID:     adminUser.ID,
		Key:        "sk-scoped-admin-key",
		Status:     service.StatusActive,
		PoolScopes: []string{service.PoolScopeAnthropicSubscription, service.PoolScopeGeminiAPI},
		User:       adminUser,
	}
	allPoolKey := &service.APIKey{
		ID:     202,
		UserID: adminUser.ID,
		Key:    "sk-allpool-admin-key",
		Status: service.StatusActive,
		User:   adminUser,
	}

	repo := &stubApiKeyRepo{
		getByKey: func(_ context.Context, key string) (*service.APIKey, error) {
			switch key {
			case scopedKey.Key:
				cp := *scopedKey
				return &cp, nil
			case allPoolKey.Key:
				cp := *allPoolKey
				return &cp, nil
			default:
				return nil, service.ErrAPIKeyNotFound
			}
		},
	}

	cfg := &config.Config{RunMode: config.RunModeStandard}
	apiKeyService := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)

	t.Run("standard api key auth attaches bound pool scopes", func(t *testing.T) {
		router := gin.New()
		var gotAllPool bool
		var gotScopes []string
		router.GET("/v1/messages", gin.HandlerFunc(NewAPIKeyAuthMiddleware(apiKeyService, nil, cfg)), func(c *gin.Context) {
			gotAllPool = service.IsAllPoolScheduling(c.Request.Context())
			gotScopes = service.PoolScopesFromContext(c.Request.Context())
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/v1/messages", nil)
		req.Header.Set("Authorization", "Bearer "+scopedKey.Key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.True(t, gotAllPool)
		require.Equal(t, []string{service.PoolScopeAnthropicSubscription, service.PoolScopeGeminiAPI}, gotScopes)
	})

	t.Run("google api key auth attaches bound pool scopes", func(t *testing.T) {
		router := gin.New()
		var gotAllPool bool
		var gotScopes []string
		router.GET("/v1beta/models", APIKeyAuthGoogle(apiKeyService, cfg), func(c *gin.Context) {
			gotAllPool = service.IsAllPoolScheduling(c.Request.Context())
			gotScopes = service.PoolScopesFromContext(c.Request.Context())
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/v1beta/models", nil)
		req.Header.Set("x-goog-api-key", scopedKey.Key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.True(t, gotAllPool)
		require.Equal(t, []string{service.PoolScopeAnthropicSubscription, service.PoolScopeGeminiAPI}, gotScopes)
	})

	t.Run("all-pool key leaves pool scopes unrestricted", func(t *testing.T) {
		router := gin.New()
		var gotAllPool bool
		var gotScopes []string
		router.GET("/v1/messages", gin.HandlerFunc(NewAPIKeyAuthMiddleware(apiKeyService, nil, cfg)), func(c *gin.Context) {
			gotAllPool = service.IsAllPoolScheduling(c.Request.Context())
			gotScopes = service.PoolScopesFromContext(c.Request.Context())
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/v1/messages", nil)
		req.Header.Set("Authorization", "Bearer "+allPoolKey.Key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.True(t, gotAllPool)
		require.Empty(t, gotScopes)
	})
}
