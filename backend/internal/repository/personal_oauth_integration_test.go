//go:build integration

package repository

import (
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestPersonalOAuthOwnershipReviewUsageAndRemoval(t *testing.T) {
	ctx := t.Context()
	db := testEntClient(t)
	owner := mustCreateUser(t, db, &service.User{})
	other := mustCreateUser(t, db, &service.User{})
	admin := mustCreateUser(t, db, &service.User{Role: service.RoleAdmin})
	repo := NewPersonalOAuthRepository(integrationDB)
	a := &service.PersonalOAuthLink{UserID: owner.ID, Platform: "openai", Mode: "plan", Status: "pending", Binding: fmt.Sprintf("%064d", owner.ID), Sealed: "private-demo-ciphertext"}
	require.NoError(t, repo.AddLink(ctx, a))
	require.Positive(t, a.ID)
	b := *a
	b.UserID = other.ID
	require.ErrorIs(t, repo.AddLink(ctx, &b), service.ErrPersonalLinkChanged)
	rows, total, err := repo.ListLinks(ctx, owner.ID, "active", 2, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, rows, 1)
	require.Empty(t, rows[0].Sealed)
	raw, err := json.Marshal(a)
	require.NoError(t, err)
	require.NotContains(t, string(raw), a.Sealed)
	require.NotContains(t, string(raw), a.Binding)
	_, err = repo.ClaimLink(ctx, a.ID, owner.ID, "pending")
	require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
	_, err = repo.ReviewLink(ctx, a.ID, owner.ID, true)
	require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
	_, err = repo.ReviewLink(ctx, a.ID, admin.ID, true)
	require.NoError(t, err)
	_, err = repo.ReviewLink(ctx, a.ID, admin.ID, false)
	require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
	for _, uid := range []int64{other.ID, admin.ID} {
		_, err = repo.RemoveLink(ctx, a.ID, uid)
		require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
		_, err = repo.ClaimLink(ctx, a.ID, uid, "wrong")
		require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
	}
	claimed, err := repo.ClaimLink(ctx, a.ID, owner.ID, "lease1")
	require.NoError(t, err)
	require.Equal(t, a.Sealed, claimed.Sealed)
	_, err = repo.ClaimLink(ctx, a.ID, owner.ID, "lease2")
	require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
	require.ErrorIs(t, repo.SaveLinkGrant(ctx, a.ID, owner.ID, "wrong", "x"), service.ErrPersonalLinkChanged)
	require.NoError(t, repo.SaveLinkGrant(ctx, a.ID, owner.ID, "lease1", "rotated"))
	removed, err := repo.RemoveLink(ctx, a.ID, owner.ID)
	require.NoError(t, err)
	require.Equal(t, "rotated", removed.Sealed)
	require.ErrorIs(t, repo.SaveLinkGrant(ctx, a.ID, owner.ID, "lease1", "stale"), service.ErrPersonalLinkChanged)
	require.NoError(t, repo.FinishLink(ctx, a.ID, owner.ID, "lease1", &service.PersonalOAuthAnswer{Text: "do not save", InputTokens: 9, OutputTokens: 4}))
	require.ErrorIs(t, repo.FinishLink(ctx, a.ID, owner.ID, "lease1", nil), service.ErrPersonalLinkChanged)
	rows, total, err = repo.ListLinks(ctx, owner.ID, "disconnected", 2, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.EqualValues(t, 1, rows[0].Requests)
	require.EqualValues(t, 9, rows[0].InputTokens)
	require.EqualValues(t, 4, rows[0].OutputTokens)
	var saved string
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT sealed FROM supplier_oauth_links WHERE id=$1", a.ID).Scan(&saved))
	require.Empty(t, saved)
	require.NoError(t, repo.AddLink(ctx, a))
	denied, err := repo.ReviewLink(ctx, a.ID, admin.ID, false)
	require.NoError(t, err)
	require.Equal(t, a.Sealed, denied.Sealed)
	_, err = repo.ClaimLink(ctx, a.ID, owner.ID, "denied")
	require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
	_, err = repo.RemoveLink(ctx, a.ID, owner.ID)
	require.NoError(t, err)
	for _, platform := range []string{"openai", "anthropic", "gemini"} {
		identity := &service.PersonalOAuthLink{UserID: owner.ID, Platform: platform, Mode: "identity", Status: "identity", Binding: a.Binding}
		require.NoError(t, repo.AddLink(ctx, identity))
		_, err = repo.ReviewLink(ctx, identity.ID, admin.ID, true)
		require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
		_, err = repo.ClaimLink(ctx, identity.ID, owner.ID, "identity")
		require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
		_, err = repo.RemoveLink(ctx, identity.ID, other.ID)
		require.ErrorIs(t, err, service.ErrPersonalLinkChanged)
	}
	rows, total, err = repo.ListLinks(ctx, owner.ID, "active", 3, 0)
	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Len(t, rows, 3)
	_, err = repo.RemoveLink(ctx, rows[0].ID, owner.ID)
	require.NoError(t, err)
	var retained bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT binding=$1 FROM supplier_oauth_links WHERE id=$2", a.Binding, rows[0].ID).Scan(&retained))
	require.False(t, retained)
	b.Platform = "gemini"
	b.Binding = fmt.Sprintf("%064d", other.ID)
	require.Error(t, repo.AddLink(ctx, &b), "Google cannot be stored as a billable connection")
}

func TestPersonalOAuthOneClaudeCustomerAcrossTabs(t *testing.T) {
	ctx := t.Context()
	user := mustCreateUser(t, testEntClient(t), &service.User{})
	repo := NewPersonalOAuthRepository(integrationDB)
	var count atomic.Int32
	create := func() (string, error) { count.Add(1); return "uprof_test", nil }
	var wg sync.WaitGroup
	ids := make([]string, 5)
	errs := make([]error, 5)
	for i := range ids {
		wg.Go(func() { ids[i], errs[i] = repo.ClaudeProfile(ctx, user.ID, "web", create) })
	}
	wg.Wait()
	for i := range ids {
		require.NoError(t, errs[i])
		require.Equal(t, "uprof_test", ids[i])
	}
	require.EqualValues(t, 1, count.Load())
}

func TestIdentityReverificationKeepsSameBinding(t *testing.T) {
	ctx := t.Context()
	owner := mustCreateUser(t, testEntClient(t), &service.User{})
	repo := NewPersonalOAuthRepository(integrationDB)
	link := &service.PersonalOAuthLink{UserID: owner.ID, Platform: "openai", Mode: "identity", Status: "identity", Binding: fmt.Sprintf("%064d", owner.ID)}
	require.NoError(t, repo.AddLink(ctx, link))
	created := link.CreatedAt
	changed := *link
	changed.Binding = fmt.Sprintf("%064d", owner.ID+1)
	require.ErrorIs(t, repo.AddLink(ctx, &changed), service.ErrPersonalLinkChanged)
	require.NoError(t, repo.AddLink(ctx, link))
	require.Equal(t, created, link.CreatedAt)
	require.NotNil(t, link.LastUsedAt)
	_, err := repo.RemoveLink(ctx, link.ID, owner.ID)
	require.NoError(t, err)
	require.ErrorIs(t, repo.AddLink(ctx, link), service.ErrPersonalLinkChanged)
}
