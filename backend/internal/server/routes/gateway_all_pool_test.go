//go:build unit

package routes

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestShouldRouteToOpenAIGateway_AllPoolAndGroupedKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)

	makeContext := func(apiKey *service.APIKey, allPool bool, body string) *gin.Context {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(body))
		if allPool {
			req = req.WithContext(service.WithAllPoolScheduling(req.Context()))
		}
		c.Request = req
		if apiKey != nil {
			c.Set(string(middleware.ContextKeyAPIKey), apiKey)
		}
		return c
	}

	t.Run("openai group always routes to OpenAI", func(t *testing.T) {
		c := makeContext(&service.APIKey{Group: &service.Group{Platform: service.PlatformOpenAI}}, false, `{"model":"claude-sonnet-4-6"}`)
		require.True(t, shouldRouteToOpenAIGateway(c))
	})

	t.Run("anthropic group routes to Anthropic gateway", func(t *testing.T) {
		c := makeContext(&service.APIKey{Group: &service.Group{Platform: service.PlatformAnthropic}}, false, `{"model":"gpt-5.4"}`)
		require.False(t, shouldRouteToOpenAIGateway(c))
	})

	t.Run("admin all-pool key with gpt model routes to OpenAI and preserves body", func(t *testing.T) {
		body := `{"model":"gpt-5.4","messages":[]}`
		c := makeContext(&service.APIKey{}, true, body)
		require.True(t, shouldRouteToOpenAIGateway(c))
		restored, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		require.Equal(t, body, string(restored))
	})

	t.Run("admin all-pool key with claude model routes to Anthropic and preserves body", func(t *testing.T) {
		body := `{"model":"claude-sonnet-4-6","messages":[]}`
		c := makeContext(&service.APIKey{}, true, body)
		require.False(t, shouldRouteToOpenAIGateway(c))
		restored, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		require.Equal(t, body, string(restored))
	})
}
