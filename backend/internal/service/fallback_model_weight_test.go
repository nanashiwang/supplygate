//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFallbackModelWeightDraw(t *testing.T) {
	low, normal, next := nativeGeminiFallback(), nativeGeminiFallback(), nativeGeminiFallback()
	low.ID, normal.ID, next.ID = 1, 2, 3
	low.Extra[FallbackModelWeightsKey] = map[string]any{"gemini-4-neon": float64(70)}
	sub := &Account{ID: 4, Platform: PlatformAntigravity, Type: AccountTypeOAuth, Extra: low.Extra}
	require.Equal(t, 100, sub.fallbackModelWeight("gemini-4-neon"))
	same := func(a *Account) *Account { return a }
	var first int
	for ticket := range 270 {
		order := []*Account{&low, sub, &normal, &next}
		k := ticket
		weightFallbackTier(order, "gemini-4-neon", same, func(total int) int {
			if total == 270 {
				return k
			}
			return 0
		})
		if order[0] == &low {
			first++
		}
		require.Same(t, sub, order[1])
		var rest []int64
		for _, a := range order {
			if a != sub && a != &low {
				rest = append(rest, a.ID)
			}
		}
		require.Equal(t, []int64{2, 3}, rest)
	}
	require.Equal(t, 70, first)
	for _, model := range []string{"gemini-4-carbon", "gemini-4-neon-preview", ""} {
		original := []*Account{&low, &normal}
		weightFallbackTier(original, model, same, func(int) int { t.Fatal("unexpected draw"); return 0 })
		require.Same(t, &low, original[0])
	}
}

func TestFallbackModelWeightScheduling(t *testing.T) {
	a, b := nativeGeminiFallback(), nativeGeminiFallback()
	a.ID, b.ID = 1, 2
	a.Extra[FallbackModelWeightsKey] = map[string]any{"gemini-4-neon": 70}
	now := time.Now()
	b.LastUsedAt = &now
	cc := NewConcurrencyService(&reservationTestCache{})
	for _, tc := range []struct {
		model          string
		priority, load int
	}{
		{"gemini-4-carbon", a.Priority, 0},
		{"gemini-4-neon", a.Priority + 1, 0},
		{"gemini-4-neon", a.Priority, 1},
	} {
		b.Priority = tc.priority
		list := []accountWithLoad{{&a, &AccountLoadInfo{}}, {&b, &AccountLoadInfo{LoadRate: tc.load}}}
		weightLoadedFallbacks(list, tc.model)
		require.Same(t, &a, list[0].account)
		if tc.load == 0 {
			ordered := cc.orderForReservation(t.Context(), nil, []*Account{&a, &b}, reservationPolicy{model: tc.model})
			require.Same(t, &a, ordered[0])
			require.Same(t, &a, pickLegacyFallback(&a, []*Account{&a, &b}, tc.model))
		}
	}
	b.Priority = a.Priority
	// Verify that the actual reservation path can still choose either account
	// despite the newer last-used time of the default-weight peer.
	var lower int
	for range 4000 {
		order := cc.orderForReservation(t.Context(), nil, []*Account{&a, &b}, reservationPolicy{model: "gemini-4-neon"})
		if order[0] == &a {
			lower++
		}
	}
	require.InDelta(t, 70.0/170, float64(lower)/4000, 0.06)
	require.Same(t, &a, pickLegacyFallback(&a, []*Account{&a}, "gemini-4-neon"))
	require.Nil(t, pickLegacyFallback(nil, nil, "gemini-4-neon"))
}

type fallbackWeightRepo struct {
	accountRepoStubForBulkUpdate
	updates AccountBulkUpdate
}

func (r *fallbackWeightRepo) BulkUpdate(_ context.Context, ids []int64, u AccountBulkUpdate) (int64, error) {
	r.updates = u
	return int64(len(ids)), nil
}
func TestFallbackModelWeightsAdmin(t *testing.T) {
	a := nativeGeminiFallback()
	repo := &fallbackWeightRepo{}
	repo.getByIDsAccounts = []*Account{&a}
	svc := &adminServiceImpl{accountRepo: repo}
	in := &BulkUpdateAccountsInput{AccountIDs: []int64{a.ID}, FallbackModelWeights: map[string]int{"gemini-4-neon": 70}}
	result, err := svc.BulkUpdateAccounts(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, 1, result.Success)
	require.Equal(t, AccountBulkUpdate{FallbackModelWeights: in.FallbackModelWeights}, repo.updates)
	repo.updates = AccountBulkUpdate{}
	for _, v := range []map[string]int{{"gemini-4-neon": 0}, {"gemini-4-neon": 101}, {"gemini-4-neon-extra": 70}} {
		in.FallbackModelWeights = v
		_, err = svc.BulkUpdateAccounts(t.Context(), in)
		require.Error(t, err)
	}
	in.FallbackModelWeights = map[string]int{"gemini-4-neon": 70}
	in.Extra = map[string]any{"mixed_scheduling": false}
	_, err = svc.BulkUpdateAccounts(t.Context(), in)
	require.Error(t, err)
	in.Extra = nil
	a.OwnerType = AccountOwnerTypeSupplier
	_, err = svc.BulkUpdateAccounts(t.Context(), in)
	require.Error(t, err)
	require.Empty(t, repo.updates)
}
