//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestAdminService_CreateUser_Success(t *testing.T) {
	repo := &userRepoStub{nextID: 10}
	svc := &adminServiceImpl{userRepo: repo}

	input := &CreateUserInput{
		Email:         "user@test.com",
		Password:      "strong-pass",
		Username:      "tester",
		Notes:         "note",
		AllowedGroups: []int64{3, 5},
	}

	user, err := svc.CreateUser(context.Background(), input)
	require.NoError(t, err)
	require.NotNil(t, user)
	require.Equal(t, int64(10), user.ID)
	require.Equal(t, input.Email, user.Email)
	require.Equal(t, input.Username, user.Username)
	require.Equal(t, input.Username, user.LoginName)
	require.Equal(t, input.Notes, user.Notes)
	require.Zero(t, user.Balance, "ordinary users have no consumer balance")
	require.Zero(t, user.Concurrency, "ordinary users have no caller limit")
	require.Equal(t, input.AllowedGroups, user.AllowedGroups)
	require.Equal(t, RoleUser, user.Role)
	require.Equal(t, StatusActive, user.Status)
	require.True(t, user.CheckPassword(input.Password))
	require.Len(t, repo.created, 1)
	require.Equal(t, user, repo.created[0])
}

func TestAdminService_EditProviderIgnoresLegacyConcurrency(t *testing.T) {
	for _, role := range []string{RoleUser, RoleSupplier} {
		repo := &userRepoStub{user: &User{ID: 12, Role: role, Concurrency: 5}}
		svc := &adminServiceImpl{userRepo: repo}
		name, limit := "Updated", 24
		got, err := svc.UpdateUser(t.Context(), 12, &UpdateUserInput{Username: &name, Concurrency: &limit})
		require.NoError(t, err)
		require.Equal(t, name, got.Username)
		require.Equal(t, 5, got.Concurrency, "historical value must remain untouched")
		require.Zero(t, got.GatewayConcurrency())
	}
}

func TestAdminService_CreateUser_EmailExists(t *testing.T) {
	repo := &userRepoStub{createErr: ErrEmailExists}
	svc := &adminServiceImpl{userRepo: repo}

	_, err := svc.CreateUser(context.Background(), &CreateUserInput{
		Username: "dup",
		Email:    "dup@test.com",
		Password: "password",
	})
	require.ErrorIs(t, err, ErrEmailExists)
	require.Empty(t, repo.created)
}

func TestAdminService_CreateUser_CreateError(t *testing.T) {
	createErr := errors.New("db down")
	repo := &userRepoStub{createErr: createErr}
	svc := &adminServiceImpl{userRepo: repo}

	_, err := svc.CreateUser(context.Background(), &CreateUserInput{
		Username: "user",
		Email:    "user@test.com",
		Password: "password",
	})
	require.ErrorIs(t, err, createErr)
	require.Empty(t, repo.created)
}

func TestAdminService_CreateUser_AssignsDefaultSubscriptions(t *testing.T) {
	repo := &userRepoStub{nextID: 21}
	assigner := &defaultSubscriptionAssignerStub{}
	cfg := &config.Config{
		Default: config.DefaultConfig{
			UserBalance:     0,
			UserConcurrency: 1,
		},
	}
	settingService := NewSettingService(&settingRepoStub{values: map[string]string{
		SettingKeyDefaultSubscriptions: `[{"group_id":5,"validity_days":30}]`,
	}}, cfg)
	svc := &adminServiceImpl{
		userRepo:           repo,
		settingService:     settingService,
		defaultSubAssigner: assigner,
	}

	_, err := svc.CreateUser(context.Background(), &CreateUserInput{
		Username: "new-user",
		Email:    "new-user@test.com",
		Password: "password",
	})
	require.NoError(t, err)
	require.Len(t, assigner.calls, 1)
	require.Equal(t, int64(21), assigner.calls[0].UserID)
	require.Equal(t, int64(5), assigner.calls[0].GroupID)
	require.Equal(t, 30, assigner.calls[0].ValidityDays)
}

func TestAdminUserLoginNameIndependentOfNicknameAndEmail(t *testing.T) {
	repo := &userRepoStub{nextID: 7}
	svc := &adminServiceImpl{userRepo: repo}
	user, err := svc.CreateUser(t.Context(), &CreateUserInput{Username: "  Owner_1  ", Password: "password"})
	require.NoError(t, err)
	require.Empty(t, user.Email)
	require.Equal(t, "Owner_1", user.LoginName)
	require.Equal(t, "account", user.SignupSource)

	nickname := "新昵称"
	user, err = svc.UpdateUser(t.Context(), user.ID, &UpdateUserInput{Username: &nickname})
	require.NoError(t, err)
	require.Equal(t, "Owner_1", user.LoginName)
	name := " Owner_2 "
	user, err = svc.UpdateUser(t.Context(), user.ID, &UpdateUserInput{LoginName: &name})
	require.NoError(t, err)
	require.Equal(t, "Owner_2", user.LoginName)
	require.Equal(t, nickname, user.Username)
	require.True(t, user.CheckPassword("password"))
	for _, invalid := range []string{"", " ", "with space", "user@example.net"} {
		_, err := svc.UpdateUser(t.Context(), user.ID, &UpdateUserInput{LoginName: &invalid})
		require.ErrorIs(t, err, ErrInvalidLoginName)
		_, err = svc.CreateUser(t.Context(), &CreateUserInput{Username: invalid, Password: "password"})
		require.ErrorIs(t, err, ErrInvalidLoginName)
	}
}
