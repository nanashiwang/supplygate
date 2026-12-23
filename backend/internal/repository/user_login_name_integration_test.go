//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestLoginNameMigrationPreservesUsersAndResolvesConflicts(t *testing.T) {
	tx := testTx(t)
	ctx := t.Context()
	// A temporary copy keeps the real users and all dependent tables untouched.
	_, err := tx.ExecContext(ctx, `
CREATE TEMP TABLE users (
  id BIGINT PRIMARY KEY, username VARCHAR(100) NOT NULL DEFAULT '', email VARCHAR(255) NOT NULL,
  signup_source VARCHAR(20) NOT NULL DEFAULT 'email', role VARCHAR(20) NOT NULL DEFAULT 'user',
  password_hash TEXT NOT NULL DEFAULT 'unchanged', deleted_at timestamptz
) ON COMMIT DROP;
CREATE UNIQUE INDEX users_email_unique_active ON users(email) WHERE deleted_at IS NULL;
INSERT INTO users(id,username,email,role) VALUES
  (1, 'StarPool', 'member@example.com', 'user'),
  (2, 'starpool', 'root@example.com', 'admin'),
  (3, '', 'Member@other.example', 'user'),
  (4, '账号.01', 'member4@example.com', 'user'),
  (5, 'invalid name', 'foo+bar@example.com', 'user'),
  (6, 'user-3', 'member6@example.com', 'user');
INSERT INTO users(id,username,email,deleted_at) VALUES (7,'former','deleted@example.com',now());
CREATE TEMP TABLE initial_users AS SELECT * FROM users;`)
	require.NoError(t, err)
	script, err := migrations.FS.ReadFile("147_user_login_names.sql")
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		_, err = tx.ExecContext(ctx, string(script))
		require.NoError(t, err)
	}
	var names string
	err = tx.QueryRowContext(ctx, "SELECT string_agg(login_name, ',' ORDER BY id) FROM users").Scan(&names)
	require.NoError(t, err)
	require.Equal(t, "member,starpool,user-3-1,账号.01,user-5,user-3,", names)
	var changed int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM users u JOIN initial_users i USING(id)
WHERE to_jsonb(u)-'login_name' <> to_jsonb(i)`).Scan(&changed)
	require.NoError(t, err)
	require.Zero(t, changed)
}

func (s *UserRepoSuite) TestProviderAccountsGetIndependentLoginNames() {
	for _, mail := range []string{"member@example.org", "member@example.net"} {
		account := &service.User{
			Email: mail, Username: "same nickname", Role: service.RoleUser,
			Status: service.StatusActive, SignupSource: "google", PasswordHash: "hash",
		}
		s.Require().NoError(s.repo.Create(s.ctx, account))
		s.Require().Regexp("^user-[a-z2-7]{12}$", account.LoginName)
		account.Username = "updated"
		s.Require().NoError(s.repo.Update(s.ctx, account))
		got, err := s.repo.GetByLoginName(s.ctx, account.LoginName)
		s.Require().NoError(err)
		s.Require().Equal(account.ID, got.ID)
		s.Require().Equal(mail, got.Email)
		s.Require().Equal("google", got.SignupSource)
	}
}

func (s *UserRepoSuite) TestLoginNamesWithoutEmail() {
	newAccount := func(name string) *service.User {
		return &service.User{LoginName: name, Username: "same nickname", Role: service.RoleUser, Status: service.StatusActive, SignupSource: "account", PasswordHash: "hash"}
	}
	one, two := newAccount("UserA"), newAccount("UserB")
	s.Require().NoError(s.repo.Create(s.ctx, one))
	s.Require().NoError(s.repo.Create(s.ctx, two))
	s.Require().ErrorIs(s.repo.Create(s.ctx, newAccount("UsErA")), service.ErrLoginNameExists)
	got, err := s.repo.GetByLoginName(s.ctx, " usera ")
	s.Require().NoError(err)
	s.Require().Equal(one.ID, got.ID)
	s.Require().Empty(got.Email)
	s.Require().Equal("account", got.SignupSource)
	_, err = s.repo.GetByEmail(s.ctx, "")
	s.Require().ErrorIs(err, service.ErrUserNotFound)
	has, err := s.repo.ExistsByEmail(s.ctx, " ")
	s.Require().NoError(err)
	s.Require().False(has)
	identities, err := s.repo.ListUserAuthIdentities(s.ctx, got.ID)
	s.Require().NoError(err)
	s.Require().Empty(identities)
	two.LoginName = "userA"
	s.Require().ErrorIs(s.repo.Update(s.ctx, two), service.ErrLoginNameExists)
	two.LoginName = "New-Name"
	s.Require().NoError(s.repo.Update(s.ctx, two))
	_, err = s.repo.GetByLoginName(s.ctx, "UserB")
	s.Require().ErrorIs(err, service.ErrUserNotFound)
	users, _, err := s.repo.ListWithFilters(s.ctx, pagination.PaginationParams{Page: 1, PageSize: 10}, service.UserListFilters{Search: "new-name"})
	s.Require().NoError(err)
	s.Require().Len(users, 1)
	s.Require().Equal(two.ID, users[0].ID)
	s.Require().NoError(s.repo.Delete(s.ctx, one.ID))
	_, err = s.repo.GetByLoginName(s.ctx, "UserA")
	s.Require().ErrorIs(err, service.ErrUserNotFound)
	s.Require().NoError(s.repo.Create(s.ctx, newAccount("UserA")))
}
