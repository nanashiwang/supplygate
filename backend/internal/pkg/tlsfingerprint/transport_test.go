package tlsfingerprint

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	utls "github.com/refraction-networking/utls"
	"github.com/stretchr/testify/require"
)

func newInsecureUTLSDial(profile *Profile) DialTLSFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			host = addr
		}
		raw, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		tlsConn := utls.UClient(raw, &utls.Config{ServerName: host, InsecureSkipVerify: true}, utls.HelloCustom)
		if err := tlsConn.ApplyPreset(buildClientHelloSpecFromProfile(profile)); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, err
		}
		return tlsConn, nil
	}
}

func testTransportSettings() TransportSettings {
	return TransportSettings{
		MaxIdleConns:          4,
		MaxIdleConnsPerHost:   2,
		MaxConnsPerHost:       4,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
	}
}

func doGet(t *testing.T, client *http.Client, url string) *http.Response {
	t.Helper()
	resp, err := client.Get(url)
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	return resp
}

func TestProfileAdvertisesH2(t *testing.T) {
	require.False(t, profileAdvertisesH2(nil))
	require.False(t, profileAdvertisesH2(&Profile{}))
	require.False(t, profileAdvertisesH2(&Profile{ALPNProtocols: []string{"http/1.1"}}))
	require.True(t, profileAdvertisesH2(&Profile{ALPNProtocols: []string{"h2", "http/1.1"}}))
	require.True(t, profileAdvertisesH2(CodexCLIRustlsProfile()))
}

func TestALPNRoundTripperNegotiatesHTTP2(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Proto))
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	profile := CodexCLIRustlsProfile()
	rt := NewALPNRoundTripper(profile, testTransportSettings(), newInsecureUTLSDial(profile))
	defer rt.CloseIdleConnections()
	require.True(t, rt.h2Enabled)

	client := &http.Client{Transport: rt, Timeout: 10 * time.Second}
	resp := doGet(t, client, server.URL)
	require.Equal(t, 2, resp.ProtoMajor)

	// 第二次请求应命中协商结果缓存并继续走 h2
	resp = doGet(t, client, server.URL)
	require.Equal(t, 2, resp.ProtoMajor)
	rt.mu.Lock()
	require.Equal(t, "h2", rt.proto[requestAddr(server.Listener.Addr().String())])
	rt.mu.Unlock()
}

func TestALPNRoundTripperFallsBackToHTTP1(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Proto))
	}))
	defer server.Close()

	profile := CodexCLIRustlsProfile()
	rt := NewALPNRoundTripper(profile, testTransportSettings(), newInsecureUTLSDial(profile))
	defer rt.CloseIdleConnections()

	client := &http.Client{Transport: rt, Timeout: 10 * time.Second}
	resp := doGet(t, client, server.URL)
	require.Equal(t, 1, resp.ProtoMajor)

	rt.mu.Lock()
	require.Equal(t, "http/1.1", rt.proto[requestAddr(server.Listener.Addr().String())])
	rt.mu.Unlock()
}

func TestALPNRoundTripperHTTP1OnlyProfileStaysHTTP1(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Proto))
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	profile := &Profile{Name: "http1-only", ALPNProtocols: []string{"http/1.1"}}
	rt := NewALPNRoundTripper(profile, testTransportSettings(), newInsecureUTLSDial(profile))
	defer rt.CloseIdleConnections()
	require.False(t, rt.h2Enabled)
	require.Nil(t, rt.h2)

	client := &http.Client{Transport: rt, Timeout: 10 * time.Second}
	resp := doGet(t, client, server.URL)
	require.Equal(t, 1, resp.ProtoMajor)
}

func TestWrapDialWithTLSStateExposesNegotiatedProtocol(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	profile := CodexCLIRustlsProfile()
	dial := wrapDialWithTLSState(newInsecureUTLSDial(profile))
	conn, err := dial(context.Background(), "tcp", server.Listener.Addr().String())
	require.NoError(t, err)
	defer conn.Close()

	stater, ok := conn.(connectionStater)
	require.True(t, ok)
	cs := stater.ConnectionState()
	require.Equal(t, "h2", cs.NegotiatedProtocol)
	require.True(t, cs.HandshakeComplete)
	require.NotZero(t, cs.Version)
	require.NotZero(t, cs.CipherSuite)
}
