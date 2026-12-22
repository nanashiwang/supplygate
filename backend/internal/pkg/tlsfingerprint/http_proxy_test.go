package tlsfingerprint

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestHTTPProxyDialerConnectTunnel(t *testing.T) {
	const target = "target.invalid:443"
	for _, scheme := range []string{"https", "http"} {
		t.Run(scheme, func(t *testing.T) {
			proxy := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if (r.TLS != nil) != (scheme == "https") {
					t.Errorf("unexpected proxy transport for %s", scheme)
				}
				if r.Method != http.MethodConnect || r.Host != target {
					t.Errorf("unexpected request: %s %s", r.Method, r.Host)
				}
				if r.Header.Get("Proxy-Authorization") != "Basic dXNlcjpwYXNz" {
					t.Error("missing or incorrect proxy authorization")
				}
				w.WriteHeader(http.StatusOK)
			}))
			if scheme == "https" {
				proxy.StartTLS()
			} else {
				proxy.Start()
			}
			defer proxy.Close()

			dialer := NewHTTPProxyDialer(nil, &url.URL{
				Scheme: scheme, Host: proxy.Listener.Addr().String(), User: url.UserPassword("user", "pass"),
			})
			if scheme == "https" {
				dialer.proxyRootCAs = x509.NewCertPool()
				dialer.proxyRootCAs.AddCert(proxy.Certificate())
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			conn, err := dialer.connectTunnel(ctx, target)
			if err != nil {
				t.Fatalf("CONNECT failed: %v", err)
			}
			_ = conn.Close()
		})
	}
}

func TestHTTPProxyDialerRejectsUntrustedHTTPSProxy(t *testing.T) {
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("received HTTP request before proxy certificate was trusted")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer proxy.Close()

	dialer := NewHTTPProxyDialer(nil, &url.URL{
		Scheme: "https", Host: proxy.Listener.Addr().String(), User: url.UserPassword("user", "pass"),
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := dialer.DialTLSContext(ctx, "tcp", "target.invalid:443")
	if conn != nil {
		_ = conn.Close()
	}
	var certErr *tls.CertificateVerificationError
	if !errors.As(err, &certErr) {
		t.Fatalf("expected proxy certificate verification error, got %v", err)
	}
}
