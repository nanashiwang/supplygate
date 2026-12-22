package service

import (
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/model"
	"github.com/stretchr/testify/require"
)

func TestTLSFingerprintProfileService_ProfileAssignmentIsStablePerAccount(t *testing.T) {
	profiles := map[int64]*model.TLSFingerprintProfile{
		30: {ID: 30, Name: "profile-30"},
		10: {ID: 10, Name: "profile-10"},
		20: {ID: 20, Name: "profile-20"},
	}
	svc := &TLSFingerprintProfileService{localCache: profiles}

	first := svc.getProfileForAccount(123)
	second := svc.getProfileForAccount(123)
	require.NotNil(t, first)
	require.NotNil(t, second)
	require.Equal(t, first.Name, second.Name, "同一账号必须稳定使用同一个模板")
	other := svc.getProfileForAccount(124)
	require.NotNil(t, other)
	require.NotEqual(t, first.Name, other.Name, "模板数量足够时，相邻账号应分配到不同模板")
}

func TestTLSFingerprintProfileService_ResolveUnboundAccountUsesAssignedProfile(t *testing.T) {
	svc := &TLSFingerprintProfileService{
		localCache: map[int64]*model.TLSFingerprintProfile{
			1: {ID: 1, Name: "profile-1"},
		},
	}
	account := &Account{
		ID:       42,
		Platform: PlatformAnthropic,
		Type:     AccountTypeOAuth,
		Extra: map[string]any{
			"enable_tls_fingerprint": true,
		},
	}

	profile := svc.ResolveTLSProfile(account)
	require.NotNil(t, profile)
	require.True(t, strings.HasPrefix(profile.Name, "profile-1/account-42"))
}

func TestTLSFingerprintProfileService_NoTemplatesStillDerivesPerAccount(t *testing.T) {
	svc := &TLSFingerprintProfileService{localCache: map[int64]*model.TLSFingerprintProfile{}}
	account := func(id int64) *Account {
		return &Account{
			ID:       id,
			Platform: PlatformAnthropic,
			Type:     AccountTypeOAuth,
			Extra:    map[string]any{"enable_tls_fingerprint": true},
		}
	}

	first := svc.ResolveTLSProfile(account(100))
	firstAgain := svc.ResolveTLSProfile(account(100))
	other := svc.ResolveTLSProfile(account(101))
	require.Equal(t, first.CacheKey(), firstAgain.CacheKey())
	require.NotEqual(t, first.CacheKey(), other.CacheKey())
}
