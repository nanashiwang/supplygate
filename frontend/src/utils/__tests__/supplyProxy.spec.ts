import { describe, expect, it } from 'vitest'
import {
  boundProxyVendors,
  buildSupplierProxyPayload,
  createDefaultProxyConfig,
  formatProxyConfigSummary,
  formatProxyMetaSummary,
  isProxyConfigReady,
  isSupplierScopedProxyName,
  maskApiKey,
  parseBatchApiKeys,
  parseSupplyProxyUrl,
  readAccountProxyMeta
} from '../supplyProxy'

describe('supplyProxy utils', () => {
  it('groups active proxy slots by vendor', () => {
    expect(boundProxyVendors({ gemini: 1, antigravity: 1, anthropic: 0, openai: 1 })).toBe('Google · OpenAI')
    expect(boundProxyVendors({ anthropic: 1, antigravity: 1 })).toBe('Anthropic · Google')
    expect(boundProxyVendors(undefined, ['gemini', 'openai'])).toBe('Google · OpenAI')
    expect(boundProxyVendors({ antigravity: 1 }, ['gemini', 'anthropic'])).toBe('Anthropic · Google')
    expect(boundProxyVendors()).toBe('')
  })

  it('parses CRS-style proxy URLs, IPv6, aliases, and shorthand formats', () => {
    expect(parseSupplyProxyUrl('socks5://user:p%40ss@1.2.3.4:1080#us-node')).toEqual({
      ok: true,
      protocol: 'socks5',
      host: '1.2.3.4',
      port: '1080',
      username: 'user',
      password: 'p@ss'
    })
    expect(parseSupplyProxyUrl('socks5h://proxy.example.com:1080')).toEqual({
      ok: true,
      protocol: 'socks5',
      host: 'proxy.example.com',
      port: '1080',
      username: '',
      password: ''
    })
    expect(parseSupplyProxyUrl('https://[2001:4860:4860::8888]:8443')).toEqual({
      ok: true,
      protocol: 'https',
      host: '2001:4860:4860::8888',
      port: '8443',
      username: '',
      password: ''
    })
    expect(parseSupplyProxyUrl('alice:secret@9.9.9.9:8080')).toEqual({
      ok: true,
      protocol: 'socks5',
      host: '9.9.9.9',
      port: '8080',
      username: 'alice',
      password: 'secret'
    })
    expect(parseSupplyProxyUrl('9.9.9.9:1080:alice:secret:pass')).toEqual({
      ok: true,
      protocol: 'socks5',
      host: '9.9.9.9',
      port: '1080',
      username: 'alice',
      password: 'secret:pass'
    })
    expect(parseSupplyProxyUrl('9.9.9.9:8080')).toEqual({
      ok: true,
      protocol: 'socks5',
      host: '9.9.9.9',
      port: '8080',
      username: '',
      password: ''
    })
  })

  it('rejects unsupported protocols and out-of-range ports', () => {
    expect(parseSupplyProxyUrl('ftp://1.2.3.4:21').ok).toBe(false)
    expect(parseSupplyProxyUrl('http://1.2.3.4:70000').ok).toBe(false)
    expect(parseSupplyProxyUrl('http://1.2.3.4').ok).toBe(false)
    expect(parseSupplyProxyUrl('').ok).toBe(false)
  })

  it('builds validated payloads for system, keep, and custom modes', () => {
    const sys = createDefaultProxyConfig('system')
    expect(isProxyConfigReady(sys)).toBe(true)
    expect(buildSupplierProxyPayload(sys)).toEqual({ proxy_mode: 'system' })

    const keep = createDefaultProxyConfig('keep')
    expect(isProxyConfigReady(keep)).toBe(true)
    expect(buildSupplierProxyPayload(keep)).toEqual({ proxy_mode: 'keep' })

    const custom = createDefaultProxyConfig('custom')
    expect(isProxyConfigReady(custom)).toBe(false)
    expect(buildSupplierProxyPayload(custom)).toBeNull()

    custom.host = '8.8.8.8'
    custom.port = '1080'
    custom.showAuth = true
    expect(isProxyConfigReady(custom)).toBe(false)
    expect(formatProxyConfigSummary(custom)).toBe('')
    custom.username = 'u1'
    expect(isProxyConfigReady(custom)).toBe(false)

    custom.password = 'p1'
    expect(isProxyConfigReady(custom)).toBe(true)
    expect(buildSupplierProxyPayload(custom)).toEqual({
      proxy_mode: 'custom',
      custom_proxy: { protocol: 'socks5', host: '8.8.8.8', port: 1080, username: 'u1', password: 'p1' }
    })
    expect(formatProxyConfigSummary(custom)).toBe('socks5://8.8.8.8:1080')
    custom.host = 'alice:pw123@proxy.example.com'
    expect(isProxyConfigReady(custom)).toBe(false)
    expect(formatProxyConfigSummary(custom)).toBe('')
  })

  it('reads stored proxy metadata safely without secrets', () => {
    expect(readAccountProxyMeta(undefined)).toBeNull()
    expect(readAccountProxyMeta({ supply_proxy_mode: 'system' })).toBeNull()
    const meta = readAccountProxyMeta({
      supply_proxy_mode: 'custom',
      supply_proxy: { protocol: 'socks5', host: '2001:4860::8888', port: 1080, has_auth: true }
    })
    expect(meta).toEqual({ protocol: 'socks5', host: '2001:4860::8888', port: 1080, has_auth: true })
    expect(formatProxyMetaSummary(meta)).toBe('socks5://[2001:4860::8888]:1080')
  })

  it('parses, deduplicates, filters, and masks multiline batch API keys', () => {
    const parsed = parseBatchApiKeys('  sk-first-valid-key  \n\nshort\nsk-first-valid-key\nsk-second-valid-key\n')
    expect(parsed).toEqual({
      keys: ['sk-first-valid-key', 'sk-second-valid-key'],
      duplicates: 1,
      invalid: 1
    })
    expect(maskApiKey('sk-proj-1234567890abcdef')).toBe('sk-pro...cdef')
    expect(maskApiKey('shortkey')).toBe('sho***')
  })

  it('detects supplier-scoped proxy names without false positives', () => {
    expect(isSupplierScopedProxyName('供号#42 · socks5://1.2.3.4:1080')).toBe(true)
    expect(isSupplierScopedProxyName('供号#1 · http://proxy.example.com:8080')).toBe(true)
    expect(isSupplierScopedProxyName('US-Node-01')).toBe(false)
    expect(isSupplierScopedProxyName('供号#abc · socks5://1.2.3.4:1080')).toBe(false)
    expect(isSupplierScopedProxyName(null)).toBe(false)
  })
})
