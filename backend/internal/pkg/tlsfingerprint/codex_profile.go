package tlsfingerprint

// CodexCLIRustlsProfile 返回贴近官方 Codex CLI（Rust reqwest + rustls）
// 的 ClientHello 模板：TLS1.3/1.2 套件顺序、X25519/secp256r1/secp384r1、
// 常见签名算法与 h2/http1.1 ALPN。
//
// 注意：仓库当前 TLS 指纹传输层只发送 HTTP/1.1，使用时 ALPN 会被
// HTTP1OnlyProfile 收敛为 http/1.1；该模板用于避免 Chrome/Node.js
// 指纹与 codex_exec UA 混搭造成更明显的错配。
func CodexCLIRustlsProfile() *Profile {
	return &Profile{
		Name:         "Codex CLI (rustls)",
		EnableGREASE: false,
		CipherSuites: []uint16{0x1302, 0x1301, 0x1303, 0xc02c, 0xc02b, 0xcca9, 0xc030, 0xc02f, 0xcca8},
		Curves:       []uint16{29, 23, 24},
		PointFormats: []uint16{0},
		SignatureAlgorithms: []uint16{
			0x0403, 0x0503, 0x0603, 0x0807, 0x0808,
			0x0804, 0x0805, 0x0806,
			0x0401, 0x0501, 0x0601,
		},
		ALPNProtocols:     []string{"h2", "http/1.1"},
		SupportedVersions: []uint16{0x0304, 0x0303},
		KeyShareGroups:    []uint16{29, 23},
		PSKModes:          []uint16{1},
		Extensions:        []uint16{0, 23, 10, 11, 13, 16, 5, 43, 51, 45, 35},
	}
}
