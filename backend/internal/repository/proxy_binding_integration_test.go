//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSystemProxyVendorConcurrentBindings(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	repo := newAccountRepositoryWithSQL(client, integrationDB, nil)
	proxy := mustCreateProxy(t, client, &service.Proxy{Name: "shared-system", Host: "192.0.2.91"})
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DELETE FROM accounts WHERE proxy_id=$1 OR name LIKE 'vendor-concurrent-%'", proxy.ID)
		require.NoError(t, err)
		_, err = integrationDB.Exec("DELETE FROM proxies WHERE id=$1", proxy.ID)
		require.NoError(t, err)
	})
	account := func(platform string) *service.Account {
		return &service.Account{Name: "vendor-concurrent-" + platform, Platform: platform, Type: service.AccountTypeAPIKey,
			Status: service.StatusActive, ProxyID: &proxy.ID, Concurrency: 1, Priority: 1}
	}
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, platform := range []string{service.PlatformGemini, service.PlatformAntigravity} {
		go func() {
			<-start
			done <- repo.Create(ctx, account(platform))
		}()
	}
	close(start)
	first, second := <-done, <-done
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, service.ErrSupplySystemProxyFull)

	gpt := account(service.PlatformOpenAI)
	require.NoError(t, repo.Create(ctx, gpt))
	another := mustCreateAccount(t, client, &service.Account{Name: "vendor-concurrent-second-gpt", Platform: service.PlatformOpenAI})
	another.ProxyID = &proxy.ID
	require.ErrorIs(t, repo.Update(ctx, another), service.ErrSupplySystemProxyFull)
	require.NoError(t, repo.Create(ctx, account(service.PlatformAnthropic)))
	require.NoError(t, repo.Update(ctx, gpt), "saving the existing account is not a new use")
	gpt.Status = service.StatusDisabled
	require.NoError(t, repo.Update(ctx, gpt))
	require.ErrorIs(t, repo.Create(ctx, account(service.PlatformOpenAI)), service.ErrSupplySystemProxyFull)
	saved, err := client.Proxy.Get(ctx, proxy.ID)
	require.NoError(t, err)
	require.Equal(t, int64(3), saved.UsedAccountCount)
}

func TestSystemProxyVendorBulkAndRelease(t *testing.T) {
	ctx := t.Context()
	client := testEntTx(t).Client()
	repo := newAccountRepositoryWithSQL(client, client, nil)
	p := mustCreateProxy(t, client, &service.Proxy{Name: "bulk-system", Host: "192.0.2.92"})
	google := mustCreateAccount(t, client, &service.Account{Name: "bulk-gemini", Platform: service.PlatformGemini})
	ag := mustCreateAccount(t, client, &service.Account{Name: "bulk-ag", Platform: service.PlatformAntigravity})
	claude := mustCreateAccount(t, client, &service.Account{Name: "bulk-claude", Platform: service.PlatformAnthropic})
	bind := func(ids ...int64) error {
		_, err := repo.BulkUpdate(ctx, ids, service.AccountBulkUpdate{ProxyID: &p.ID})
		return err
	}
	require.ErrorIs(t, bind(google.ID, ag.ID), service.ErrSupplySystemProxyFull)
	require.NoError(t, bind(google.ID, claude.ID))
	require.NoError(t, bind(google.ID, claude.ID))
	require.ErrorIs(t, bind(ag.ID), service.ErrSupplySystemProxyFull)
	clear := service.ProxyIDClear
	_, err := repo.BulkUpdate(ctx, []int64{google.ID}, service.AccountBulkUpdate{ProxyID: &clear})
	require.NoError(t, err)
	require.NoError(t, bind(ag.ID))
	saved, err := client.Proxy.Get(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, int64(3), saved.UsedAccountCount)

	custom := mustCreateProxy(t, client, &service.Proxy{Name: "供号#42 · 私有代理", Host: "192.0.2.93"})
	_, err = repo.BulkUpdate(ctx, []int64{google.ID, ag.ID}, service.AccountBulkUpdate{ProxyID: &custom.ID})
	require.NoError(t, err)
}
