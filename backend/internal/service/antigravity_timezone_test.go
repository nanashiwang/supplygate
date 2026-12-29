package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type stubProxyLatencyCache struct {
	infos map[int64]*ProxyLatencyInfo
}

func (s *stubProxyLatencyCache) GetProxyLatencies(_ context.Context, ids []int64) (map[int64]*ProxyLatencyInfo, error) {
	out := make(map[int64]*ProxyLatencyInfo)
	for _, id := range ids {
		if info, ok := s.infos[id]; ok {
			out[id] = info
		}
	}
	return out, nil
}

func (s *stubProxyLatencyCache) SetProxyLatency(context.Context, int64, *ProxyLatencyInfo) error {
	return nil
}

func TestParseAntigravityTimezone(t *testing.T) {
	require.Equal(t, time.UTC, ParseAntigravityTimezone("UTC"))
	loc := ParseAntigravityTimezone("+05:30")
	require.NotNil(t, loc)
	_, offset := time.Now().In(loc).Zone()
	require.Equal(t, 5*3600+30*60, offset)

	loc = ParseAntigravityTimezone("-0800")
	require.NotNil(t, loc)
	_, offset = time.Now().In(loc).Zone()
	require.Equal(t, -8*3600, offset)

	loc = ParseAntigravityTimezone("Asia/Tokyo")
	require.NotNil(t, loc)
	_, offset = time.Now().In(loc).Zone()
	require.Equal(t, 9*3600, offset)

	require.Nil(t, ParseAntigravityTimezone(""))
	require.Nil(t, ParseAntigravityTimezone("Not/A/Timezone"))
	require.Nil(t, ParseAntigravityTimezone("+25:00"))
}

func TestAntigravityTimezone_PrefersExplicitExtra(t *testing.T) {
	svc := &AntigravityGatewayService{proxyLatencyCache: &stubProxyLatencyCache{infos: map[int64]*ProxyLatencyInfo{
		10: {CountryCode: "US"},
	}}}
	account := &Account{ID: 1, ProxyID: int64Ptr(10), Extra: map[string]any{"antigravity_timezone": "Asia/Tokyo"}}
	loc := svc.AntigravityTimezone(context.Background(), account)
	_, offset := time.Now().In(loc).Zone()
	require.Equal(t, 9*3600, offset)
}

func TestAntigravityTimezone_UsesProxyExitCountry(t *testing.T) {
	svc := &AntigravityGatewayService{proxyLatencyCache: &stubProxyLatencyCache{infos: map[int64]*ProxyLatencyInfo{
		10: {CountryCode: "US"},
		11: {CountryCode: "JP"},
	}}}
	us := &Account{ID: 1, ProxyID: int64Ptr(10)}
	jp := &Account{ID: 2, ProxyID: int64Ptr(11)}

	usLoc := svc.AntigravityTimezone(context.Background(), us)
	_, usOffset := time.Now().In(usLoc).Zone()
	require.Equal(t, "America/New_York", usLoc.String())
	require.Equal(t, usLoc, svc.AntigravityTimezone(context.Background(), us))

	jpLoc := svc.AntigravityTimezone(context.Background(), jp)
	require.Equal(t, "Asia/Tokyo", jpLoc.String())
	require.NotEqual(t, usOffset, func() int { _, o := time.Now().In(jpLoc).Zone(); return o }())
}

func TestAntigravityTimezone_FallsBackToServerLocal(t *testing.T) {
	svc := &AntigravityGatewayService{proxyLatencyCache: &stubProxyLatencyCache{infos: map[int64]*ProxyLatencyInfo{}}}
	account := &Account{ID: 1, ProxyID: int64Ptr(10)}
	require.Equal(t, time.Local, svc.AntigravityTimezone(context.Background(), account))

	require.Equal(t, time.Local, svc.AntigravityTimezone(context.Background(), &Account{ID: 2}))
}

func TestAntigravityProxyURL(t *testing.T) {
	url, err := AntigravityProxyURL(&Account{ID: 1})
	require.NoError(t, err)
	require.Empty(t, url)

	url, err = AntigravityProxyURL(&Account{ID: 1, ProxyID: int64Ptr(0)})
	require.NoError(t, err)
	require.Empty(t, url)

	active := &Proxy{ID: 10, Protocol: "http", Host: "127.0.0.1", Port: 8080, Status: StatusActive}
	url, err = AntigravityProxyURL(&Account{ID: 1, ProxyID: int64Ptr(10), Proxy: active})
	require.NoError(t, err)
	require.Equal(t, "http://127.0.0.1:8080", url)

	_, err = AntigravityProxyURL(&Account{ID: 1, ProxyID: int64Ptr(10)})
	require.ErrorIs(t, err, ErrAntigravityProxyUnavailable)

	_, err = AntigravityProxyURL(&Account{ID: 1, ProxyID: int64Ptr(10), Proxy: &Proxy{ID: 10, Status: StatusDisabled}})
	require.ErrorIs(t, err, ErrAntigravityProxyUnavailable)

	_, err = AntigravityProxyURL(&Account{ID: 1, ProxyID: int64Ptr(11), Proxy: active})
	require.ErrorIs(t, err, ErrAntigravityProxyUnavailable)
}
