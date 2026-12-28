import { exactUSD } from '@/utils/supplyOperations'
import { apiClient } from './client'
import type { SupplyEndpoint, SupplierAccountInput } from './supplier'

export type SupplyMode = 'api' | 'subscription'
export type SupplyProtocol = 'openai' | 'anthropic' | 'gemini' | 'antigravity'
export type SupplyBase = {
  input: number
  output: number
  cache_read: number
  cache_write: number
  cache_hour?: number
  image_output?: number
  per_request?: number
  per_image?: number
  priority_input?: number
  priority_output?: number
  priority_cache_read?: number
  long_context?: number
  long_input?: number
  long_output?: number
}
export interface SupplyQuote {
  mode: SupplyMode
  channel: string
  model: string
  platform: SupplyProtocol | ''
  auth: 'key' | 'project' | 'refresh_token' | 'gemini_oauth'
  base_url: string
  discount: number | null
  enabled: boolean
  family?: string
  condition?: string
  reference_cny?: number
  reference_unit?: 'USD' | 'CNY'
  manual?: SupplyBase
  base?: SupplyBase
  issue?: string
}

export interface SupplyCatalog {
  revision: number
  published_revision: number
  published_at?: string
  draft: SupplyQuote[]
  live: SupplyQuote[]
  endpoints: SupplyEndpoint[]
  project_ready: boolean
  gemini_ready?: boolean
  antigravity_ready?: boolean
}

export interface SupplyOffer extends SupplyQuote {
  platform: SupplyProtocol
  discount: number
  base: SupplyBase
}

export interface SupplyMarket {
  revision: number
  configured: boolean
  offers: SupplyOffer[]
}

export interface ProjectStart {
  authorization_url: string
  state: string
}

export interface ProjectGrant {
  grant_id: string
  project_id: string
  expires_at: string
}

type AntigravityProxy = Pick<SupplierAccountInput, 'proxy_mode' | 'custom_proxy'> & { account_id?: number }

export interface AntigravityGrant {
  grant_id: string
  project_id?: string
  email?: string
  plan_type?: string
  expires_at: string
}

export interface SupplyPayout {
  method: 'paypal' | 'wise' | 'contact'
  recipient: string
  email: string
}

export const supplyCatalogAPI = {
  async market() {
    return (await apiClient.get<SupplyMarket>('/supplier/catalog')).data
  },
  async startProject(channel: string, project: string) {
    return (await apiClient.post<ProjectStart>('/supplier/project/start', { channel, project_id: project, consent: true })).data
  },
  async completeProject(state: string, code: string) {
    return (await apiClient.post<ProjectGrant>('/supplier/project/complete', { state, code }, { timeout: 90000 })).data
  },
  async startGemini(channel: string, oauthType: 'google_one' | 'code_assist', projectId: string) {
    return (await apiClient.post<ProjectStart>('/supplier/gemini/oauth/start', {
      channel, oauth_type: oauthType, project_id: projectId, consent: true
    })).data
  },
  async completeGemini(state: string, code: string) {
    return (await apiClient.post<ProjectGrant>('/supplier/gemini/oauth/complete', { state, code }, { timeout: 90000 })).data
  },
  async startAntigravityOAuth(channel: string) {
    return (await apiClient.post<ProjectStart>('/supplier/antigravity/oauth/start', { channel, consent: true })).data
  },
  async completeAntigravityOAuth(state: string, code: string, proxy: AntigravityProxy) {
    return (await apiClient.post<AntigravityGrant>('/supplier/antigravity/oauth/complete', {
      state, code, ...proxy
    }, { timeout: 90000 })).data
  },
  async startAntigravity(
    channel: string, refreshToken: string, consent: boolean,
    proxy: AntigravityProxy
  ) {
    return (await apiClient.post<AntigravityGrant>('/supplier/antigravity/oauth/refresh-token', {
      channel, refresh_token: refreshToken, consent, ...proxy
    }, { timeout: 90000 })).data
  },
  async cancelProject(grant: string) {
    await apiClient.post('/supplier/oauth/cancel', { grant_id: grant })
  },
  async requestPayout(id: number, payout: SupplyPayout) {
    await apiClient.post('/supplier/settlement-statements/' + id + '/payout', payout)
  },
  async acknowledge(id: number) {
    await apiClient.post('/supplier/settlement-statements/' + id + '/received')
  },
  async payoutDetails(id: number) {
    return (await apiClient.get<SupplyPayout>('/admin/supplier-settlement-statements/' + id + '/payout')).data
  },
  async read() {
    return (await apiClient.get<SupplyCatalog>('/admin/suppliers/catalog')).data
  },
  async save(revision: number, rows: SupplyQuote[]) {
    const draft = rows.map(row => ({ ...row, issue: undefined, base: undefined }))
    return (await apiClient.put<SupplyCatalog>('/admin/suppliers/catalog/draft', { revision, draft })).data
  },
  async publish(revision: number) {
    return (await apiClient.post<SupplyCatalog>('/admin/suppliers/catalog/publish', { revision })).data
  }
}

export function formatPercent(discount?: number | null) {
  return discount ? Number((discount * 100).toFixed(2)) + '%' : '—'
}

export const priceUSD = exactUSD

export function flowPrice(quote: SupplyQuote, factor = 1) {
  const b = quote.manual || quote.base
  if (!b) return ''
  if (b.per_request) return priceUSD(b.per_request * factor) + ' / 次'
  if (b.per_image) return priceUSD(b.per_image * factor) + ' / 张'
  return priceUSD(b.input * factor) + ' / ' + priceUSD(b.output * factor)
}
