import type { SupplyEndpoint } from '@/api/supplier'

export const AZURE_OPENAI_ENDPOINT_TEMPLATE = 'https://{resource}.openai.azure.com/openai/v1'
export const AZURE_ANTHROPIC_ENDPOINT_TEMPLATE = 'https://{resource}.services.ai.azure.com/anthropic'

const AZURE_RESOURCE_LABEL = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/
const AZURE_OPENAI_SUFFIXES = [
  '.openai.azure.com',
  '.services.ai.azure.com',
  '.cognitiveservices.azure.com'
] as const
const AZURE_ANTHROPIC_SUFFIXES = ['.services.ai.azure.com'] as const

export type AzurePlatform = 'openai' | 'anthropic'

export function isAzureOpenAITemplate(baseUrl?: string | null): boolean {
  return (baseUrl || '').trim() === AZURE_OPENAI_ENDPOINT_TEMPLATE
}

export function isAzureAnthropicTemplate(baseUrl?: string | null): boolean {
  return (baseUrl || '').trim() === AZURE_ANTHROPIC_ENDPOINT_TEMPLATE
}

export function isAzureEndpointTemplate(baseUrl?: string | null): boolean {
  return isAzureOpenAITemplate(baseUrl) || isAzureAnthropicTemplate(baseUrl)
}

function matchAzureHost(host: string, suffixes: readonly string[]): { resource: string; host: string } | null {
  const lower = host.trim().toLowerCase()
  if (!lower || lower.endsWith('.')) return null
  for (const suffix of suffixes) {
    if (!lower.endsWith(suffix)) continue
    const resource = lower.slice(0, -suffix.length)
    if (AZURE_RESOURCE_LABEL.test(resource)) {
      return { resource, host: lower }
    }
  }
  return null
}

export function isAzureResourceUrl(baseUrl?: string | null): boolean {
  const raw = (baseUrl || '').trim()
  if (!raw || isAzureEndpointTemplate(raw)) return false
  try {
    const parsed = new URL(raw)
    return !!matchAzureHost(parsed.hostname, AZURE_OPENAI_SUFFIXES)
  } catch {
    return false
  }
}

export function formatAzureEndpointHost(baseUrl?: string | null): string {
  const raw = (baseUrl || '').trim()
  if (!raw) return ''
  try {
    const parsed = new URL(raw)
    return parsed.host + parsed.pathname.replace(/\/+$/, '')
  } catch {
    return raw
  }
}

export type AzureEndpointResult =
  | { ok: true; normalized: string; host: string; resource: string }
  | { ok: false; reason: 'empty' | 'https' | 'host' | 'invalid' }

export function normalizeAzureEndpointInput(raw: string, platform: AzurePlatform): AzureEndpointResult {
  const trimmed = raw.trim()
  if (!trimmed) return { ok: false, reason: 'empty' }
  if (/[{}\s\\]/.test(trimmed)) return { ok: false, reason: 'invalid' }

  const hasScheme = /^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(trimmed)
  if (hasScheme && !/^https:\/\//i.test(trimmed)) {
    return { ok: false, reason: 'https' }
  }
  const candidate = hasScheme ? trimmed : `https://${trimmed}`

  let parsed: URL
  try {
    parsed = new URL(candidate)
  } catch {
    return { ok: false, reason: 'invalid' }
  }

  if (parsed.protocol !== 'https:' || parsed.username || parsed.password) {
    return { ok: false, reason: 'invalid' }
  }
  if (parsed.port && parsed.port !== '443') {
    return { ok: false, reason: 'invalid' }
  }

  const suffixes = platform === 'anthropic' ? AZURE_ANTHROPIC_SUFFIXES : AZURE_OPENAI_SUFFIXES
  const matched = matchAzureHost(parsed.hostname, suffixes)
  if (!matched) {
    return { ok: false, reason: 'host' }
  }

  const path = parsed.pathname.replace(/\/+$/, '').toLowerCase()
  if (path.includes('..')) {
    return { ok: false, reason: 'invalid' }
  }

  if (platform === 'openai') {
    const allowedOpenAIPath =
      path === '' ||
      path === '/openai' ||
      path === '/v1' ||
      path === '/openai/v1' ||
      path.startsWith('/openai/v1/') ||
      path.startsWith('/openai/deployments/')
    if (!allowedOpenAIPath) {
      return { ok: false, reason: 'invalid' }
    }
    return {
      ok: true,
      normalized: `https://${matched.host}/openai/v1`,
      host: matched.host,
      resource: matched.resource
    }
  }

  const allowedAnthropicPath =
    path === '' ||
    path === '/anthropic' ||
    path === '/anthropic/v1' ||
    path.startsWith('/anthropic/v1/')
  if (!allowedAnthropicPath) {
    return { ok: false, reason: 'invalid' }
  }
  return {
    ok: true,
    normalized: `https://${matched.host}/anthropic`,
    host: matched.host,
    resource: matched.resource
  }
}

export interface ParsedAzureSupplyItem {
  rawLine: string
  endpoint: string
  host: string
  resource: string
  key: string
  hasInlineEndpoint: boolean
  validEndpoint: boolean
  endpointErrorReason?: 'empty' | 'https' | 'host' | 'invalid'
  validKey: boolean
}

export interface ParsedAzureBatchResult {
  items: ParsedAzureSupplyItem[]
  duplicates: number
  missingEndpoint: boolean
  invalidEndpoint: boolean
  invalidKeyLength: boolean
  distinctEndpoints: string[]
}

function isValidSupplyKey(key: string): boolean {
  if (key.length < 8 || key.length > 1024) return false
  for (let i = 0; i < key.length; i++) {
    const code = key.charCodeAt(i)
    if (code < 33 || code > 126) return false
  }
  return true
}

function looksLikeEndpointToken(token: string): boolean {
  const lower = token.trim().toLowerCase()
  return (
    lower.startsWith('https://') ||
    lower.startsWith('http://') ||
    lower.includes('.azure.com') ||
    lower.includes('.openai.') ||
    lower.includes('/')
  )
}

function splitAzureLine(line: string): { endpointRaw?: string; keyRaw: string } {
  let parts: string[] = []
  if (line.includes('|')) {
    parts = line.split('|').map(s => s.trim()).filter(Boolean)
  } else if (line.includes(',')) {
    parts = line.split(',').map(s => s.trim()).filter(Boolean)
  } else if (/\s+/.test(line)) {
    parts = line.split(/\s+/).map(s => s.trim()).filter(Boolean)
  }

  if (parts.length === 2) {
    const [first, second] = parts
    if (looksLikeEndpointToken(first) && !looksLikeEndpointToken(second)) {
      return { endpointRaw: first, keyRaw: second }
    }
    if (!looksLikeEndpointToken(first) && looksLikeEndpointToken(second)) {
      return { endpointRaw: second, keyRaw: first }
    }
    return { endpointRaw: first, keyRaw: second }
  }
  if (parts.length > 2) {
    return { endpointRaw: parts[0], keyRaw: parts.slice(1).join(' ') }
  }
  return { keyRaw: line }
}

export function parseAzureSupplyLines(
  rawInput: string,
  defaultEndpointRaw: string,
  platform: AzurePlatform
): ParsedAzureBatchResult {
  const rawLines = rawInput
    .split(/\r?\n/)
    .map(line => line.trim())
    .filter(Boolean)

  const defaultRes = normalizeAzureEndpointInput(defaultEndpointRaw, platform)
  const seen = new Set<string>()
  const items: ParsedAzureSupplyItem[] = []
  const endpointSet = new Set<string>()
  let duplicates = 0

  for (const line of rawLines) {
    const { endpointRaw, keyRaw } = splitAzureLine(line)
    const hasInlineEndpoint = endpointRaw !== undefined
    const epRes = hasInlineEndpoint ? normalizeAzureEndpointInput(endpointRaw, platform) : defaultRes
    const endpoint = epRes.ok ? epRes.normalized : (endpointRaw || defaultEndpointRaw).trim()
    const dedupKey = `${endpoint}\u0000${keyRaw}`
    if (seen.has(dedupKey)) {
      duplicates++
      continue
    }
    seen.add(dedupKey)
    if (epRes.ok) endpointSet.add(epRes.normalized)
    items.push({
      rawLine: line,
      endpoint: epRes.ok ? epRes.normalized : endpoint,
      host: epRes.ok ? epRes.host : '',
      resource: epRes.ok ? epRes.resource : '',
      key: keyRaw,
      hasInlineEndpoint,
      validEndpoint: epRes.ok,
      endpointErrorReason: epRes.ok ? undefined : epRes.reason,
      validKey: isValidSupplyKey(keyRaw)
    })
  }

  return {
    items,
    duplicates,
    missingEndpoint: items.some(item => !item.validEndpoint && item.endpointErrorReason === 'empty'),
    invalidEndpoint: items.some(item => !item.validEndpoint && item.endpointErrorReason !== 'empty'),
    invalidKeyLength: items.some(item => !item.validKey),
    distinctEndpoints: Array.from(endpointSet)
  }
}

export function formatSupplyEndpointLabel(ep: Pick<SupplyEndpoint, 'platform' | 'base_url' | 'dynamic' | 'provider'>): string {
  if (ep.dynamic && ep.provider === 'azure') {
    if (ep.platform === 'openai') {
      return `Azure OpenAI（自定义资源地址 · ${ep.base_url}）`
    }
    if (ep.platform === 'anthropic') {
      return `Azure Claude（自定义资源地址 · ${ep.base_url}）`
    }
  }
  return ep.base_url
}
