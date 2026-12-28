//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestSystemProxyVendorConcurrentBindings(t *testing.T) {
	t.Run("same endpoint", func(t *testing.T) { testConcurrentVendorBindings(t, false) })
	t.Run("different ports", func(t *testing.T) { testConcurrentVendorBindings(t, true) })
}

func testConcurrentVendorBindings(t *testing.T, multiplePorts bool) {
	ctx := t.Context()
	client := testEntClient(t)
	repo := newAccountRepositoryWithSQL(client, integrationDB, nil)
	proxy := mustCreateProxy(t, client, &service.Proxy{Name: "shared-system", Host: "192.0.2.91"})
	other := proxy
	if multiplePorts {
		other = mustCreateProxy(t, client, &service.Proxy{Name: "shared-alias", Host: proxy.Host, Port: proxy.Port + 1})
	}
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DELETE FROM accounts WHERE proxy_id=$1 OR name LIKE 'vendor-concurrent-%'", proxy.ID)
		require.NoError(t, err)
		_, err = integrationDB.Exec("DELETE FROM system_proxy_ip_usage WHERE ip_key=$1", proxy.Host)
		require.NoError(t, err)
		_, err = integrationDB.Exec("DELETE FROM proxies WHERE id IN ($1, $2)", proxy.ID, other.ID)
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
			a := account(platform)
			if platform == service.PlatformAntigravity {
				a.ProxyID = &other.ID
			}
			done <- repo.Create(ctx, a)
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
	require.ErrorIs(t, bind(ag.ID), service.ErrSupplySystemProxyFull)
	require.ErrorIs(t, bind(google.ID), service.ErrSupplySystemProxyFull)
	gpt := mustCreateAccount(t, client, &service.Account{Name: "bulk-gpt", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": "original"}})
	require.NoError(t, bind(gpt.ID))
	for _, target := range []*int64{nil, &p.ID} {
		update := service.AccountBulkUpdate{ProxyID: target, Credentials: map[string]any{"api_key": "original"}}
		_, err = repo.BulkUpdate(ctx, []int64{gpt.ID}, update)
		require.NoError(t, err)
		update.Credentials["api_key"] = "replacement"
		_, err = repo.BulkUpdate(ctx, []int64{gpt.ID}, update)
		require.ErrorIs(t, err, service.ErrSupplySystemProxyFull)
	}
	saved, err := client.Proxy.Get(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, int64(3), saved.UsedAccountCount)

	custom := mustCreateProxy(t, client, &service.Proxy{Name: "供号#42 · 私有代理", Host: "192.0.2.93"})
	_, err = repo.BulkUpdate(ctx, []int64{google.ID, ag.ID}, service.AccountBulkUpdate{ProxyID: &custom.ID})
	require.NoError(t, err)
}

func TestSystemProxyVendorHistorySurvivesEndpointChanges(t *testing.T) {
	ctx := t.Context()
	client := testEntTx(t).Client()
	proxies := newProxyRepositoryWithSQL(client, client)
	accounts := newAccountRepositoryWithSQL(client, client, nil)
	p := mustCreateProxy(t, client, &service.Proxy{Name: "history", Host: "192.0.2.94"})
	a := mustCreateAccount(t, client, &service.Account{Name: "history-google", Platform: service.PlatformGemini})
	a.ProxyID = &p.ID
	require.NoError(t, accounts.Update(ctx, a))
	require.NoError(t, accounts.Update(ctx, a))
	a.ProxyKeyReplaced = true
	require.ErrorIs(t, accounts.Update(ctx, a), service.ErrSupplySystemProxyFull)
	a.ProxyKeyReplaced = false
	a.ProxyID = nil
	require.NoError(t, accounts.Update(ctx, a))
	p.Port++
	require.NoError(t, proxies.Update(ctx, p))
	require.Equal(t, int64(1), p.UsedAccountCount)
	a.ProxyID = &p.ID
	require.ErrorIs(t, accounts.Update(ctx, a), service.ErrSupplySystemProxyFull)
	require.NoError(t, proxies.Delete(ctx, p.ID))

	readded := mustCreateProxy(t, client, &service.Proxy{Name: "readded", Host: p.Host, Port: 9090})
	all, err := proxies.ListActiveWithAccountCount(ctx)
	require.NoError(t, err)
	var found bool
	for _, item := range all {
		if item.ID == readded.ID {
			found = true
			require.Empty(t, item.PlatformAccountCounts)
			require.Equal(t, []string{service.PlatformGemini}, item.UsedVendors)
			require.Equal(t, int64(1), item.UsedAccountCount)
		}
	}
	require.True(t, found)
	ag := mustCreateAccount(t, client, &service.Account{Name: "history-ag", Platform: service.PlatformAntigravity})
	ag.ProxyID = &readded.ID
	require.ErrorIs(t, accounts.Update(ctx, ag), service.ErrSupplySystemProxyFull)
	readded.Host = "192.0.2.95"
	require.NoError(t, proxies.Update(ctx, readded))
	require.NoError(t, accounts.Update(ctx, ag))
	readded.Host = p.Host
	require.ErrorIs(t, proxies.Update(ctx, readded), service.ErrSupplySystemProxyFull)
	readded.Host = "192.0.2.96"
	require.NoError(t, proxies.Update(ctx, readded))
	require.Equal(t, int64(1), readded.UsedAccountCount)
	a.ProxyID = &readded.ID
	require.ErrorIs(t, accounts.Update(ctx, a), service.ErrSupplySystemProxyFull)
}

func TestSystemProxyVendorBackfill(t *testing.T) {
	ctx := t.Context()
	tx := testEntTx(t)
	client := tx.Client()
	known := mustCreateProxy(t, client, &service.Proxy{Name: "legacy-google", Host: "192.0.2.97"})
	unknown := mustCreateProxy(t, client, &service.Proxy{Name: "legacy-released", Host: "192.0.2.98"})
	mustCreateAccount(t, client, &service.Account{Name: "legacy-ag", Platform: service.PlatformAntigravity, ProxyID: &known.ID})
	_, err := tx.ExecContext(ctx, "UPDATE proxies SET used_account_count = 1 WHERE id IN ($1,$2)", known.ID, unknown.ID)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("152_system_proxy_vendor_history.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = tx.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	all, err := newProxyRepositoryWithSQL(client, client).ListActiveWithAccountCount(ctx)
	require.NoError(t, err)
	byID := map[int64]service.ProxyWithAccountCount{}
	for _, p := range all {
		byID[p.ID] = p
	}
	require.Equal(t, []string{service.PlatformGemini}, byID[known.ID].UsedVendors)
	require.False(t, byID[known.ID].HistoryIncomplete)
	require.True(t, byID[unknown.ID].HistoryIncomplete)
	require.Empty(t, byID[unknown.ID].UsedVendors)
	_, err = claimProxyVendors(ctx, tx, "::ffff:192.0.2.97", []string{service.PlatformGemini})
	require.ErrorIs(t, err, service.ErrSupplySystemProxyFull)
	_, err = claimProxyVendors(ctx, tx, unknown.Host, []string{service.PlatformOpenAI})
	require.ErrorIs(t, err, service.ErrSupplySystemProxyFull)
	count, err := claimProxyVendors(ctx, tx, known.Host, []string{service.PlatformOpenAI})
	require.NoError(t, err)
	require.Equal(t, int64(2), count)
}

func TestSystemProxyVendorRollback(t *testing.T) {
	ctx := t.Context()
	for range 2 {
		tx := testEntTx(t)
		count, err := claimProxyVendors(ctx, tx, "192.0.2.99", []string{service.PlatformOpenAI})
		require.NoError(t, err)
		require.Equal(t, int64(1), count)
		require.NoError(t, tx.Rollback())
	}
}
