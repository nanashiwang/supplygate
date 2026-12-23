//go:build unit

package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeLoginName(t *testing.T) {
	for _, login := range []string{"starpool", "用户-01", "A_2.a", strings.Repeat("名", 100)} {
		got, err := NormalizeLoginName(" " + login + " ")
		require.NoError(t, err)
		require.Equal(t, login, got)
	}
	for _, invalid := range []string{"", " ", "old@example.org", "a b", ".foo", strings.Repeat("名", 101)} {
		_, err := NormalizeLoginName(invalid)
		require.ErrorIs(t, err, ErrInvalidLoginName)
	}
}

func TestLocalAccountTotpNeverRequiresMissingEmail(t *testing.T) {
	repo := &userRepoStub{user: &User{ID: 42, LoginName: "Account"}}
	require.NoError(t, repo.user.SetPassword("password"))
	auth := newAuthService(repo, map[string]string{
		SettingKeyTotpEnabled: "true", SettingKeyEmailVerifyEnabled: "true",
	}, nil)
	svc := NewTotpService(repo, nil, nil, auth.settingService, nil, nil)
	method, err := svc.GetVerificationMethod(t.Context(), 42)
	require.NoError(t, err)
	require.Equal(t, "password", method.Method)
	require.Empty(t, MaskEmail(""))
	_, err = svc.InitiateSetup(t.Context(), 42, "", "")
	require.ErrorIs(t, err, ErrPasswordRequired)
	_, err = svc.InitiateSetup(t.Context(), 42, "", "wrong")
	require.ErrorIs(t, err, ErrPasswordIncorrect)
	require.Error(t, svc.SendVerifyCode(t.Context(), 42))
	repo.user.Email = "verified@example.com"
	method, err = svc.GetVerificationMethod(t.Context(), 42)
	require.NoError(t, err)
	require.Equal(t, "email", method.Method)
}
