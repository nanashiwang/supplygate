export type SupplyProxyMode = 'system' | 'custom' | 'keep'
// Avoid displaying raw upstream errors that can contain tokens or proxy credentials.
export function antigravitySupplyErrorKey(reason?: string): string | undefined {
  switch (reason) {
    case 'SUPPLY_ANTIGRAVITY_RATE_LIMITED': return 'market.antigravityRateLimited'
    case 'ANTIGRAVITY_CLIENT_OUTDATED': return 'market.antigravityClientOutdated'
    case 'SUPPLIER_ACCOUNT_TEST_FAILED': return 'market.antigravityTestFailed'
    case 'SUPPLY_ANTIGRAVITY_MODEL_FORBIDDEN': return 'market.rtForbidden'
    case 'SUPPLY_ANTIGRAVITY_AUTH_CODE': return 'market.rtCode'
    case 'ANTIGRAVITY_CONNECTION_FAILED': return 'market.rtNetwork'
    case 'ANTIGRAVITY_OAUTH_CONFIG':
    case 'SUPPLY_ANTIGRAVITY_UNAVAILABLE': return 'market.rtConfig'
    case 'ANTIGRAVITY_UPSTREAM_ERROR': return 'market.rtUpstream'
    case 'ANTIGRAVITY_INVALID_RT':
    case 'SUPPLY_ANTIGRAVITY_FAILED': return 'market.rtInvalid'
    case 'NO_AVAILABLE_SYSTEM_PROXY': return 'market.rtProxyFull'
    case 'SUPPLIER_PROXY_INVALID': return 'supplyProxy.incomplete'
    default: return undefined
  }
}

export type SupplyProxyProtocol = 'socks5' | 'socks5h' | 'http' | 'https'

export const PROXY_ID_AUTO = -1
export const PROXY_ID_CLEAR = 0

export function isSupplierScopedProxyName(name?: string | null): boolean {
  if (!name) return false
  return /^供号#\d+ · /.test(name)
}

export function boundProxyVendors(counts?: Record<string, number>, history: string[] = []): string {
  const names: Record<string, string> = {
    gemini: 'Google', antigravity: 'Google', google: 'Google',
    openai: 'OpenAI', gpt: 'OpenAI', anthropic: 'Anthropic', claude: 'Anthropic'
  }
  const vendors = Object.entries(counts ?? {})
    .filter(([, count]) => count > 0)
    .map(([platform]) => platform)
    .concat(history)
    .map(platform => names[platform.trim().toLowerCase()] ?? platform)
  return [...new Set(vendors)].sort().join(' · ')
}

export interface SupplyProxyConfigValue {
  mode: SupplyProxyMode
  protocol: SupplyProxyProtocol
  host: string
  port: string
  showAuth: boolean
  username: string
  password: string
}

export interface SupplierProxyPayload {
  protocol: SupplyProxyProtocol
  host: string
  port: number
  username?: string
  password?: string
}

export interface StoredSupplyProxyMeta {
  protocol?: string
  host?: string
  port?: number
  has_auth?: boolean
}

export interface ParsedProxyResult {
  ok: true
  protocol: SupplyProxyProtocol
  host: string
  port: string
  username: string
  password: string
}

export interface ParsedProxyError {
  ok: false
}

export function createDefaultProxyConfig(mode: SupplyProxyMode = 'system'): SupplyProxyConfigValue {
  return {
    mode,
    protocol: 'socks5',
    host: '',
    port: '',
    showAuth: false,
    username: '',
    password: ''
  }
}

export function readAccountProxyMeta(extra?: Record<string, unknown> | null): StoredSupplyProxyMeta | null {
  if (!extra || extra.supply_proxy_mode !== 'custom') {
    return null
  }
  const raw = extra.supply_proxy
  if (raw && typeof raw === 'object') {
    const obj = raw as Record<string, unknown>
    const protocol = typeof obj.protocol === 'string' ? obj.protocol : undefined
    const host = typeof obj.host === 'string' ? obj.host : undefined
    const port = typeof obj.port === 'number' ? obj.port : undefined
    if (protocol && host && port) {
      return {
        protocol,
        host,
        port,
        has_auth: Boolean(obj.has_auth)
      }
    }
  }
  return null
}

function formatProxyHost(host: string): string {
  return host.includes(':') && !host.startsWith('[') ? `[${host}]` : host
}

export function formatProxyMetaSummary(meta?: StoredSupplyProxyMeta | null): string {
  if (!meta?.protocol || !meta?.host || !meta?.port) return ''
  return `${meta.protocol}://${formatProxyHost(meta.host)}:${meta.port}`
}

function isValidPortNumber(raw: string): boolean {
  if (!/^\d{1,5}$/.test(raw)) return false
  const n = Number(raw)
  return Number.isInteger(n) && n >= 1 && n <= 65535
}

function safeDecode(value: string): string {
  try {
    return decodeURIComponent(value)
  } catch {
    return value
  }
}

/**
 * Parses proxy strings modeled on CRS ProxyConfig.vue plus common vendor shorthands:
 * - protocol://[user:pass@]host:port[#alias] (socks5, socks5h, http, https; supports [IPv6])
 * - user:pass@host:port
 * - host:port:user:pass (defaults to socks5)
 * - host:port (defaults to socks5)
 */
export function parseSupplyProxyUrl(raw: string): ParsedProxyResult | ParsedProxyError {
  const cleaned = raw.split('#')[0].trim()
  if (!cleaned) return { ok: false }

  // 1. Standard protocol://[user:pass@]host:port (including [IPv6]:port)
  const fullMatch = cleaned.match(/^(socks5h?|https?):\/\/(?:([^:@\s]+):([^@\s]+)@)?(\[[^\]]+\]|[^:/\s]+):(\d{1,5})\/?$/i)
  if (fullMatch) {
    const [, rawProto, rawUser, rawPass, rawHost, port] = fullMatch
    if (!isValidPortNumber(port)) return { ok: false }
    const protocol = rawProto.toLowerCase() as SupplyProxyProtocol
    const host = rawHost.startsWith('[') && rawHost.endsWith(']') ? rawHost.slice(1, -1) : rawHost
    if (!host) return { ok: false }
    return {
      ok: true,
      protocol: protocol === 'socks5h' ? 'socks5' : protocol,
      host,
      port,
      username: rawUser ? safeDecode(rawUser) : '',
      password: rawPass ? safeDecode(rawPass) : ''
    }
  }

  // 2. user:pass@host:port (defaults to socks5)
  const authShortMatch = cleaned.match(/^([^:@\s]+):([^@\s]+)@(\[[^\]]+\]|[^:/\s]+):(\d{1,5})$/)
  if (authShortMatch) {
    const [, rawUser, rawPass, rawHost, port] = authShortMatch
    if (!isValidPortNumber(port)) return { ok: false }
    const host = rawHost.startsWith('[') && rawHost.endsWith(']') ? rawHost.slice(1, -1) : rawHost
    if (!host) return { ok: false }
    return {
      ok: true,
      protocol: 'socks5',
      host,
      port,
      username: safeDecode(rawUser),
      password: safeDecode(rawPass)
    }
  }

  // 3. host:port:user:pass (common proxy vendor export format, defaults to socks5)
  const colonFourMatch = cleaned.match(/^([^:\s]+):(\d{1,5}):([^:\s]+):(.+)$/)
  if (colonFourMatch) {
    const [, host, port, username, password] = colonFourMatch
    if (!isValidPortNumber(port) || !host || !username || !password.trim()) return { ok: false }
    return {
      ok: true,
      protocol: 'socks5',
      host,
      port,
      username,
      password
    }
  }

  // 4. host:port (CRS shorthand, defaults to socks5)
  const simpleMatch = cleaned.match(/^(\[[^\]]+\]|[^:/\s]+):(\d{1,5})$/)
  if (simpleMatch) {
    const [, rawHost, port] = simpleMatch
    if (!isValidPortNumber(port)) return { ok: false }
    const host = rawHost.startsWith('[') && rawHost.endsWith(']') ? rawHost.slice(1, -1) : rawHost
    if (!host) return { ok: false }
    return {
      ok: true,
      protocol: 'socks5',
      host,
      port,
      username: '',
      password: ''
    }
  }

  return { ok: false }
}

export function buildSupplierProxyPayload(cfg: SupplyProxyConfigValue): {
  proxy_mode: SupplyProxyMode
  custom_proxy?: SupplierProxyPayload
} | null {
  if (cfg.mode === 'system') return { proxy_mode: 'system' }
  if (cfg.mode === 'keep') return { proxy_mode: 'keep' }
  const host = cfg.host.trim()
  const portRaw = String(cfg.port ?? '').trim()
  if (!host || /[\s/@?#\\]/.test(host) || !isValidPortNumber(portRaw)) return null
  const username = cfg.showAuth ? cfg.username.trim() : ''
  const password = cfg.showAuth ? cfg.password : ''
  if (cfg.showAuth && (!username || !password)) return null
  return {
    proxy_mode: 'custom',
    custom_proxy: {
      protocol: cfg.protocol,
      host,
      port: Number(portRaw),
      ...(username && password ? { username, password } : {})
    }
  }
}

export function isProxyConfigReady(cfg: SupplyProxyConfigValue): boolean {
  return buildSupplierProxyPayload(cfg) !== null
}

export function formatProxyConfigSummary(cfg: SupplyProxyConfigValue): string {
  return formatProxyMetaSummary(buildSupplierProxyPayload(cfg)?.custom_proxy)
}

function hasControlOrWhitespace(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code <= 0x20 || code === 0x7f) return true
  }
  return false
}

export function parseBatchApiKeys(raw: string): { keys: string[]; duplicates: number; invalid: number } {
  const seen = new Set<string>()
  const keys: string[] = []
  let duplicates = 0
  let invalid = 0
  for (const line of raw.split(/\r?\n/)) {
    const key = line.trim()
    if (!key) continue
    if (key.length < 8 || key.length > 1024 || hasControlOrWhitespace(key)) {
      invalid++
      continue
    }
    if (seen.has(key)) {
      duplicates++
      continue
    }
    seen.add(key)
    keys.push(key)
  }
  return { keys, duplicates, invalid }
}

export function maskApiKey(key: string): string {
  const trimmed = key.trim()
  if (trimmed.length <= 10) return `${trimmed.slice(0, 3)}***`
  return `${trimmed.slice(0, 6)}...${trimmed.slice(-4)}`
}
