import type { SupplierPricingRow } from './supplierPricing'
import type { SupplyOAuthPlatform, SupplyOAuthStart } from '@/api/supplier'

const callbackPath = '/supplier/oauth/callback'
const draftKey = 'starpool.supply.oauth.v1'

export interface SupplyOAuthDraft {
  platform?: SupplyOAuthPlatform
  accountId?: number
  name: string
  concurrency: number
  project: string
  rows: SupplierPricingRow[]
  expiry: string
}

type SupplyReturn =
  | { status: 'invalid' }
  | { status: 'cancelled'; draft: SupplyOAuthDraft }
  | { status: 'complete'; draft: SupplyOAuthDraft; code: string; state: string; issuer?: string }

const endpoints: Record<SupplyOAuthPlatform, string> = {
  gemini: 'https://accounts.google.com/o/oauth2/v2/auth',
  openai: 'https://auth.openai.com/api/accounts/authorize',
  anthropic: 'https://auth.claude.com/oauth/authorize'
}

function callbackFor(platform: SupplyOAuthPlatform) {
  return platform === 'gemini' ? callbackPath : callbackPath + '/' + platform
}

export function supplyCallbackURL(platform: SupplyOAuthPlatform = 'gemini') {
  return window.location.origin + callbackFor(platform)
}

export function beginSupplyOAuth(start: SupplyOAuthStart, draft: SupplyOAuthDraft) {
  const platform = draft.platform ?? 'gemini'
  const url = new URL(start.authorization_url)
  const q = url.searchParams
  // Claude Platform uses a pushed authorization request. Its callback and
  // state are bound on the server, never in the outgoing browser URL.
  const validParams = platform === 'anthropic'
    ? q.size === 2 && !!q.get('client_id') && !!q.get('request_uri')
    : q.getAll('state').length === 1 && q.get('state') === start.state &&
      q.getAll('redirect_uri').length === 1 && q.get('redirect_uri') === supplyCallbackURL(platform)
  if (!window.isSecureContext || url.origin + url.pathname !== endpoints[platform] ||
    url.username || url.password || url.hash || q.has('client_secret') ||
    !validParams || !/^[\w-]{43}$/.test(start.state)) {
    throw new Error('Invalid authorization endpoint')
  }

  // No key, authorization code or token is part of this per-tab draft.
  sessionStorage.setItem(draftKey, JSON.stringify({ state: start.state, draft, until: Date.now() + 300_000 }))
  window.location.assign(url.href)
}

function captureReturn(): SupplyReturn | undefined {
  if (typeof window === 'undefined') return
  const path = window.location.pathname
  const platform = (Object.keys(endpoints) as SupplyOAuthPlatform[]).find(p => callbackFor(p) === path)
  if (!platform) return
  const query = new URLSearchParams(window.location.search)
  history.replaceState(null, '', '/supplier/tasks?connect=1')
  try {
    const raw = sessionStorage.getItem(draftKey)
    sessionStorage.removeItem(draftKey)
    if (!window.isSecureContext || !raw) return { status: 'invalid' }
    const { state, draft, until } = JSON.parse(raw)
    if (!state || state !== query.get('state') || query.getAll('state').length !== 1 ||
      !draft || (draft.platform ?? 'gemini') !== platform || (platform === 'gemini' && !draft.project) ||
      !Array.isArray(draft.rows) || !(until > Date.now()) || query.getAll('iss').length > 1) return { status: 'invalid' }
    if (query.has('error')) return { status: 'cancelled', draft }
    const code = query.get('code')
    const issuer = query.get('iss')
    if (platform === 'anthropic' && issuer !== 'https://identity.anthropic.com/users') return { status: 'invalid' }
    if (platform === 'openai' && issuer !== null && issuer !== 'https://auth.openai.com') return { status: 'invalid' }
    if (code && query.getAll('code').length === 1) {
      return { status: 'complete', draft, code, state, ...(issuer ? { issuer } : {}) }
    }
  } catch {
    // Session storage may be disabled or the sign-in tab was closed.
  }
  return { status: 'invalid' }
}

let pending = captureReturn()

export function takeSupplyOAuthReturn() {
  const result = pending
  pending = undefined
  return result
}
