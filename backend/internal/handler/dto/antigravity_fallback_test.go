//go:build unit

package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAntigravityPlatformFallbackDTO(t *testing.T) {
	a := &service.Account{Platform: service.PlatformAntigravity, Type: service.AccountTypeAPIKey, OwnerType: service.AccountOwnerTypePlatform,
		Extra:       map[string]any{service.AntigravityFallbackKey: true, "fallback_tested_at": "2026-12-01T10:00:00Z", "fallback_tested_model": "gemini-4-neon", "other": "secret"},
		Credentials: map[string]any{"api_key": "secret", "supply_authorization_v1": "sealed-secret"}, ErrorMessage: "secret", TempUnschedulableReason: "secret"}
	out := AccountFromService(a)
	require.Equal(t, "api", out.ConnectionKind)
	require.Equal(t, service.SupplyModeSubscription, out.Extra["supply_mode"])
	require.NotNil(t, out.SupplierTestedAt)
	require.Equal(t, []string{"gemini-4-neon"}, out.SupplierTestedModels)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "secret")
}
