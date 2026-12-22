import type { ProjectStart } from '@/api/supplyCatalog'
import type { SupplyOAuthPlatform, SupplyOAuthStart } from '@/api/supplier'

const callbackPath = '/supplier/oauth/callback'
const draftKey = 'starpool.personal.oauth.v2'
const randomID = /^[\w-]{43}$/

type SupplyReturn =
  | { status: 'invalid' }
  | { status: 'cancelled'; platform: SupplyOAuthPlatform; session: string; state: string }
  | { status: 'complete'; platform: SupplyOAuthPlatform; session: string; code: string; state: string; issuer?: string }

const endpoints: Record<SupplyOAuthPlatform, string> = {
  gemini: 'https://accounts.google.com/o/oauth2/v2/auth',
  openai: 'https://auth.openai.com/api/accounts/authorize',
  anthropic: 'https://auth.claude.com/oauth/authorize'
}
const issuers: Record<SupplyOAuthPlatform, string> = {
  gemini: 'https://accounts.google.com',
  openai: 'https://auth.openai.com',
  anthropic: 'https://identity.anthropic.com/users'
}

function callbackFor(platform: SupplyOAuthPlatform) {
  return platform === 'gemini' ? callbackPath : callbackPath + '/' + platform
}

export function supplyCallbackURL(platform: SupplyOAuthPlatform) {
  return window.location.origin + callbackFor(platform)
}

export function beginSupplyOAuth(start: SupplyOAuthStart, platform: SupplyOAuthPlatform) {
  const url = new URL(start.authorization_url)
  const q = url.searchParams
  // Claude sends a pushed authorization request. The other providers send
  // the identity-only request in the URL, which must match this origin.
  const validParams = platform === 'anthropic'
    ? q.size === 2 && !!q.get('request_uri')
    : q.get('state') === start.state && q.get('redirect_uri') === supplyCallbackURL(platform) &&
      q.get('scope') === (platform === 'gemini' ? 'openid email' : 'openid profile email') &&
      q.get('response_type') === 'code' && q.get('code_challenge_method') === 'S256' &&
      randomID.test(q.get('code_challenge') ?? '') && randomID.test(q.get('nonce') ?? '') &&
      !q.has('resource') && (platform !== 'gemini' ||
        (q.get('access_type') === 'online' && q.get('include_granted_scopes') === 'false'))
  if (!window.isSecureContext || url.origin + url.pathname !== endpoints[platform] ||
    url.username || url.password || url.hash || q.has('client_secret') || !q.get('client_id') ||
    new Set(q.keys()).size !== q.size || !validParams ||
    !randomID.test(start.state) || !randomID.test(start.session_id)) {
    throw new Error('Invalid authorization endpoint')
  }
  // Keep only the two one-use challenges and the platform in this tab.
  sessionStorage.setItem(draftKey, JSON.stringify({
    state: start.state, session: start.session_id, platform, until: Date.now() + 300_000
  }))
  window.location.assign(url.href)
}

type ProjectReturn = { state: string; code: string; channel: string; model: string; revision: number; account?: number }
let projectCallback: ProjectReturn | undefined

export function beginProjectOAuth(start: ProjectStart, channel: string, model: string, revision: number, account?: number) {
  const url = new URL(start.authorization_url)
  const q = url.searchParams
  if (!window.isSecureContext || url.origin + url.pathname !== endpoints.gemini || url.username || url.password || url.hash ||
      !randomID.test(start.state) || q.get('state') !== start.state || !q.get('client_id') || q.has('client_secret') ||
      q.get('redirect_uri') !== supplyCallbackURL('gemini') || q.get('response_type') !== 'code' ||
      q.get('scope') !== 'https://www.googleapis.com/auth/generative-language.retriever' ||
      q.get('include_granted_scopes') !== 'false' || q.get('access_type') !== 'offline' || q.get('prompt') !== 'consent' ||
      !randomID.test(q.get('code_challenge') || '') || q.get('code_challenge_method') !== 'S256' || new Set(q.keys()).size !== q.size) {
    throw new Error('Invalid project authorization endpoint')
  }
  // No reusable credentials or user-entered form fields in browser storage.
  sessionStorage.setItem(draftKey, JSON.stringify({
    state: start.state, platform: 'gemini', purpose: 'project', channel, model, revision, account, until: Date.now() + 300_000
  }))
  window.location.assign(url.href)
}

export function takeProjectReturn() {
  const result = projectCallback
  projectCallback = undefined
  return result
}

export function hasSupplyOAuthReturn() {
  return !!pending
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
    sessionStorage.removeItem('starpool.supply.oauth.v1')
    if (!window.isSecureContext || !raw) return { status: 'invalid' }
    const draft = JSON.parse(raw)
    const { state, session, until } = draft
    if (!randomID.test(state) || state !== query.get('state') ||
      draft.platform !== platform || !Number.isFinite(until) || until <= Date.now() ||
      new Set(query.keys()).size !== query.size) return { status: 'invalid' }
    const issuer = query.get('iss')
    if ((issuer !== null || platform === 'anthropic') && issuer !== issuers[platform]) return { status: 'invalid' }
    if (draft.purpose === 'project') {
      const code = query.get('code')
      if (platform !== 'gemini' || !code || code.length > 4096 || query.has('error') ||
          typeof draft.channel !== 'string' || typeof draft.model !== 'string' || !Number.isSafeInteger(draft.revision) ||
          (draft.account !== undefined && !Number.isSafeInteger(draft.account))) return { status: 'invalid' }
      projectCallback = { code, state, channel: draft.channel, model: draft.model, revision: draft.revision, account: draft.account }
      return
    }
    if (!randomID.test(session)) return { status: 'invalid' }
    if (query.has('error')) {
      if (query.has('code')) return { status: 'invalid' }
      return { status: 'cancelled', platform, session, state }
    }
    const code = query.get('code')
    if (code && code.length <= 4096) {
      return { status: 'complete', platform, session, code, state, ...(issuer ? { issuer } : {}) }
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

export interface ParsedOAuthCallback {
  code: string
  state: string
}

/**
 * Parses a pasted OAuth callback URL or raw authorization code.
 * Supports:
 * - Full callback URLs (e.g. http://localhost:1455/auth/callback?code=...&state=...)
 * - Claude's "code#state" format or callback URL (converts URL params to "code#state")
 * - Raw authorization codes
 */
export function parseOAuthCallbackInput(raw: string, platform: SupplyOAuthPlatform): ParsedOAuthCallback {
  const trimmed = raw.trim()
  if (!trimmed) return { code: '', state: '' }

  if (trimmed.includes('?') && trimmed.includes('code=')) {
    try {
      const url = new URL(trimmed)
      const code = url.searchParams.get('code')?.trim() || ''
      const state = url.searchParams.get('state')?.trim() || ''
      if (code) {
        if (platform === 'anthropic') {
          return { code: state ? `${code}#${state}` : code, state }
        }
        return { code, state }
      }
    } catch {
      const codeMatch = trimmed.match(/[?&]code=([^&#]+)/)
      const stateMatch = trimmed.match(/[?&]state=([^&#]+)/)
      const code = codeMatch?.[1] ? decodeURIComponent(codeMatch[1]).trim() : ''
      const state = stateMatch?.[1] ? decodeURIComponent(stateMatch[1]).trim() : ''
      if (code) {
        if (platform === 'anthropic') {
          return { code: state ? `${code}#${state}` : code, state }
        }
        return { code, state }
      }
    }
  }

  return { code: trimmed, state: '' }
}
