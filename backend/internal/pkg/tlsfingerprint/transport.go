package tlsfingerprint

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/http2"
)

// TransportSettings 描述带 TLS 指纹传输层的连接池参数。
type TransportSettings struct {
	MaxIdleConns          int
	MaxIdleConnsPerHost   int
	MaxConnsPerHost       int
	IdleConnTimeout       time.Duration
	ResponseHeaderTimeout time.Duration
}

// DialTLSFunc 建立一个已完成 TLS 握手的连接。
type DialTLSFunc func(ctx context.Context, network, addr string) (net.Conn, error)

type connectionStater interface {
	ConnectionState() tls.ConnectionState
}

type utlsConnectionStater interface {
	ConnectionState() utls.ConnectionState
}

// tlsStateConn 让 uTLS 连接对 net/http 与 x/net/http2 暴露 crypto/tls 的连接状态，
// 使 HTTP/2 传输层能够识别协商结果。
type tlsStateConn struct {
	net.Conn
	state tls.ConnectionState
}

func (c *tlsStateConn) ConnectionState() tls.ConnectionState { return c.state }

// ALPNRoundTripper 按 TLS 指纹配置协商 ALPN：服务端支持 h2 时使用 HTTP/2，
// 否则回退到 HTTP/1.1。uTLS 连接无法被 net/http.Transport 的原生 ALPN
// 分发识别，因此这里对每个主机做一次协商探测并缓存结果。
type ALPNRoundTripper struct {
	dial      DialTLSFunc
	h1        *http.Transport
	h2        *http2.Transport
	h2Enabled bool

	mu      sync.Mutex
	proto   map[string]string
	pending map[string][]net.Conn
}

// NewALPNRoundTripper 根据 profile 的 ALPN 列表构建支持 h2 与 http/1.1 的传输层。
func NewALPNRoundTripper(profile *Profile, settings TransportSettings, dial DialTLSFunc) *ALPNRoundTripper {
	rt := &ALPNRoundTripper{
		proto:   make(map[string]string),
		pending: make(map[string][]net.Conn),
	}
	rt.dial = wrapDialWithTLSState(dial)

	h1 := &http.Transport{
		MaxIdleConns:          settings.MaxIdleConns,
		MaxIdleConnsPerHost:   settings.MaxIdleConnsPerHost,
		MaxConnsPerHost:       settings.MaxConnsPerHost,
		IdleConnTimeout:       settings.IdleConnTimeout,
		ResponseHeaderTimeout: settings.ResponseHeaderTimeout,
		// 禁用默认 TLS，使用自定义指纹拨号
		ForceAttemptHTTP2: false,
		DialTLSContext:    rt.dialForTransport,
	}
	rt.h1 = h1

	if profileAdvertisesH2(profile) {
		rt.h2Enabled = true
		rt.h2 = &http2.Transport{
			DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
				return rt.dialForTransport(ctx, network, addr)
			},
			IdleConnTimeout: settings.IdleConnTimeout,
		}
	}
	return rt
}

func profileAdvertisesH2(profile *Profile) bool {
	if profile == nil {
		return false
	}
	for _, p := range profile.ALPNProtocols {
		if p == "h2" {
			return true
		}
	}
	return false
}

// wrapDialWithTLSState 为 uTLS 连接补充 crypto/tls 连接状态。
func wrapDialWithTLSState(dial DialTLSFunc) DialTLSFunc {
	if dial == nil {
		return nil
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		if _, ok := conn.(connectionStater); ok {
			return conn, nil
		}
		if cs, ok := conn.(utlsConnectionStater); ok {
			st := cs.ConnectionState()
			return &tlsStateConn{
				Conn: conn,
				state: tls.ConnectionState{
					Version:                     st.Version,
					HandshakeComplete:           st.HandshakeComplete,
					DidResume:                   st.DidResume,
					CipherSuite:                 st.CipherSuite,
					NegotiatedProtocol:          st.NegotiatedProtocol,
					NegotiatedProtocolIsMutual:  st.NegotiatedProtocolIsMutual,
					ServerName:                  st.ServerName,
					PeerCertificates:            st.PeerCertificates,
					VerifiedChains:              st.VerifiedChains,
					SignedCertificateTimestamps: st.SignedCertificateTimestamps,
					OCSPResponse:                st.OCSPResponse,
				},
			}, nil
		}
		return conn, nil
	}
}

func (t *ALPNRoundTripper) dialForTransport(ctx context.Context, network, addr string) (net.Conn, error) {
	if conn := t.takePending(addr); conn != nil {
		return conn, nil
	}
	return t.dial(ctx, network, addr)
}

func (t *ALPNRoundTripper) takePending(addr string) net.Conn {
	t.mu.Lock()
	defer t.mu.Unlock()
	conns := t.pending[addr]
	if len(conns) == 0 {
		return nil
	}
	conn := conns[0]
	if len(conns) == 1 {
		delete(t.pending, addr)
	} else {
		t.pending[addr] = conns[1:]
	}
	return conn
}

func (t *ALPNRoundTripper) storePending(addr string, conn net.Conn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// 并发探测时只保留一条待复用连接，多余连接直接关闭。
	if len(t.pending[addr]) > 0 {
		_ = conn.Close()
		return
	}
	t.pending[addr] = []net.Conn{conn}
}

// RoundTrip 实现 http.RoundTripper。
func (t *ALPNRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.h2Enabled || req.URL == nil || req.URL.Scheme != "https" {
		return t.h1.RoundTrip(req)
	}
	addr := requestAddr(req.URL.Host)

	t.mu.Lock()
	proto, ok := t.proto[addr]
	t.mu.Unlock()
	if !ok {
		conn, err := t.dial(req.Context(), "tcp", addr)
		if err != nil {
			return nil, err
		}
		proto = "http/1.1"
		if cs, ok := conn.(connectionStater); ok && cs.ConnectionState().NegotiatedProtocol == "h2" {
			proto = "h2"
		}
		t.mu.Lock()
		t.proto[addr] = proto
		t.mu.Unlock()
		t.storePending(addr, conn)
	}

	if proto == "h2" {
		return t.h2.RoundTrip(req)
	}
	return t.h1.RoundTrip(req)
}

func requestAddr(host string) string {
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	return net.JoinHostPort(host, "443")
}

// CloseIdleConnections 关闭空闲连接与尚未消费的探测连接。
func (t *ALPNRoundTripper) CloseIdleConnections() {
	if t.h1 != nil {
		t.h1.CloseIdleConnections()
	}
	if t.h2 != nil {
		t.h2.CloseIdleConnections()
	}
	t.mu.Lock()
	for addr, conns := range t.pending {
		for _, conn := range conns {
			_ = conn.Close()
		}
		delete(t.pending, addr)
	}
	t.mu.Unlock()
}
