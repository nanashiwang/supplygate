import type { SupplierPricingRow } from './supplierPricing'
import type { SupplyOAuthStart } from '@/api/supplier'

const callbackPath = '/supplier/oauth/callback'
const draftKey = 'starpool.supply.oauth.v1'

export interface SupplyOAuthDraft {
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
  | { status: 'complete'; draft: SupplyOAuthDraft; code: string; state: string }

export function supplyCallbackURL() {
  return window.location.origin + callbackPath
}

export function beginSupplyOAuth(start: SupplyOAuthStart, draft: SupplyOAuthDraft) {
  const url = new URL(start.authorization_url)
  if (!window.isSecureContext || url.origin !== 'https://accounts.google.com' ||
    url.pathname !== '/o/oauth2/v2/auth' || url.username || url.password ||
    url.searchParams.get('redirect_uri') !== supplyCallbackURL() ||
    url.searchParams.get('state') !== start.state || !/^[\w-]{43}$/.test(start.state)) {
    throw new Error('Invalid authorization endpoint')
  }

  // This per-tab draft never includes an API key, authorization code or token.
  sessionStorage.setItem(draftKey, JSON.stringify({ state: start.state, draft, until: Date.now() + 300_000 }))
  window.location.assign(url.href)
}

function captureReturn(): SupplyReturn | undefined {
  if (typeof window === 'undefined' || window.location.pathname !== callbackPath) return
  const query = new URLSearchParams(window.location.search)
  // Strip provider parameters before Vue Router, analytics or sign-in redirects
  // can see them. Never put the code into storage or a router query.
  history.replaceState(null, '', '/supplier/tasks?connect=1')
  try {
    const raw = sessionStorage.getItem(draftKey)
    sessionStorage.removeItem(draftKey)
    if (!window.isSecureContext || !raw) return { status: 'invalid' }
    const { state, draft, until } = JSON.parse(raw)
    if (!state || state !== query.get('state') || query.getAll('state').length !== 1 ||
      !draft?.project || !Array.isArray(draft.rows) || !(until > Date.now())) return { status: 'invalid' }
    if (query.has('error')) return { status: 'cancelled', draft }
    const code = query.get('code')
    if (code && query.getAll('code').length === 1) return { status: 'complete', draft, code, state }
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
