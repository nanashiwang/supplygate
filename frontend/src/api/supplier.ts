import { apiClient } from './client'
import type { Account, PaginatedResponse, AccountPlatform, AccountType, Group, Proxy, CreateAccountRequest, UsageLog, ChannelModelPricing } from '@/types'
import type { TrendParams, TrendResponse, ModelStatsResponse } from './usage'

export type SupplierStatus = 'pending' | 'approved' | 'rejected'

export interface SupplierUserSummary {
  id: number
  email: string
  username: string
  role: string
  status: string
}

export interface SupplierProfile {
  id: number
  user_id: number
  company_name: string
  contact_name?: string
  contact_email?: string
  contact_phone?: string
  status: SupplierStatus
  account_submission_enabled?: boolean
  settlement_config?: Record<string, unknown>
  notes?: string
  review_note?: string
  reviewed_at?: string | null
  reviewed_by?: number | null
  created_at: string
  updated_at: string
  user?: SupplierUserSummary | null
}

export interface SupplierProfileInput {
  company_name: string
  contact_name?: string
  contact_email?: string
  contact_phone?: string
  notes?: string
  settlement_config?: Record<string, unknown>
}

export type SupplyKind = 'oauth' | 'api'
export type SupplyOAuthPlatform = 'openai' | 'anthropic' | 'gemini'
export type LinkMode = 'identity' | 'plan' | 'organization'

export interface PersonalLink {
  id: number
  user_id: number
  platform: SupplyOAuthPlatform
  mode: LinkMode
  status: 'identity' | 'approved' | 'pending' | 'rejected' | 'disconnected'
  created_at: string
  last_used_at?: string
  requests: number
  input_tokens: number
  output_tokens: number
}

export interface PersonalAnswer {
  text: string
  input_tokens: number
  output_tokens: number
}

export interface SupplyOAuthStart {
  authorization_url: string
  state: string
  session_id: string
}

export interface SupplyOAuthProvider {
  platform: SupplyOAuthPlatform
  redirect_uri: string
  mode: 'identity'
  source?: 'site' | 'server' | 'sub2api'
}

export interface SupplierClaudeAuthURL {
  auth_url: string
  session_id: string
}

export interface SupplierClaudeTokenInfo {
  access_token?: string
  refresh_token?: string
  token_type?: string
  expires_in?: number
  expires_at?: number
  scope?: string
  org_uuid?: string
  account_uuid?: string
  email_address?: string
  [key: string]: unknown
}

export interface SupplierOpenAIAuthURL {
  auth_url: string
  session_id: string
}

export interface SupplierOpenAITokenInfo {
  access_token?: string
  refresh_token?: string
  client_id?: string
  id_token?: string
  token_type?: string
  expires_in?: number
  expires_at?: number
  scope?: string
  email?: string
  name?: string
  plan_type?: string
  privacy_mode?: string
  chatgpt_account_id?: string
  chatgpt_user_id?: string
  organization_id?: string
  [key: string]: unknown
}

export interface SupplierGeminiOAuthCapabilities {
  ai_studio_oauth_enabled: boolean
  code_assist_oauth_enabled: boolean
  required_redirect_uris: string[]
}

export interface SupplierGeminiAuthURL {
  auth_url: string
  session_id: string
  state: string
}

export interface SupplierGeminiTokenInfo {
  access_token?: string
  refresh_token?: string
  token_type?: string
  scope?: string
  expires_at?: number | string
  project_id?: string
  oauth_type?: string
  tier_id?: string
  extra?: Record<string, unknown>
  [key: string]: unknown
}

export interface SupplyEndpoint {
  platform: AccountPlatform
  base_url: string
  official: boolean
}

export interface SupplierAccountInput {
  authorized: boolean
  connection_kind: SupplyKind
  name: string
  notes?: string | null
  platform: AccountPlatform
  type: AccountType
  credentials?: Record<string, unknown>
  extra?: Record<string, unknown>
  proxy_id?: number | null
  concurrency?: number
  load_factor?: number | null
  priority?: number
  group_ids?: number[]
  expires_at?: number | null
  auto_pause_on_expired?: boolean
  supported_models?: string[]
  test_token?: string
  settlement_pricing?: ChannelModelPricing[]
  submit_note?: string
}

export interface SupplierAccountPretestResult {
  test_token: string
  expires_at: string
  models: string[]
  tested_at: string
}

export interface SupplierUsageSummary {
  requests: number
  total_cost: number
  actual_cost: number
  settlement_cost: number
  input_tokens: number
  output_tokens: number
}

export interface SupplierDashboardStats {
  total_accounts: number
  active_accounts: number
  pending_accounts: number
  returned_accounts: number
  rejected_accounts: number
  total_requests: number
  total_input_tokens: number
  total_output_tokens: number
  total_cache_creation_tokens: number
  total_cache_read_tokens: number
  total_tokens: number
  total_cost: number
  total_actual_cost: number
  total_settlement_cost: number
  today_requests: number
  today_input_tokens: number
  today_output_tokens: number
  today_cache_creation_tokens: number
  today_cache_read_tokens: number
  today_tokens: number
  today_cost: number
  today_actual_cost: number
  today_settlement_cost: number
  average_duration_ms: number
  rpm: number
  tpm: number
}

export interface PlatformLoad {
  platform: AccountPlatform | ''
  accounts: number
  available: number
  limited: number
  invalid: number
  pending: number
  returned: number
  rejected: number
  rpm: number
  tpm: number
  today_requests: number
  today_tokens: number
  today_amount: number
  yesterday_amount: number
  average_ms: number
  requests: number[]
  tokens: number[]
}

export interface Workload {
  observed_at: string
  timezone: string
  total: PlatformLoad
  platforms: PlatformLoad[]
}

export interface SupplierReportPoint {
  date: string
  requests: number
  total_tokens: number
  input_tokens: number
  output_tokens: number
  cost: number
  settlement: number
  active_accounts: number
}

export interface SupplierReportParams {
  start_date: string
  end_date: string
  platform?: AccountPlatform | ''
  search?: string
  granularity?: 'day' | 'hour'
}

export interface SupplierAccountFilters {
  platform?: AccountPlatform | ''
  status?: string
  search?: string
  type?: string
  sort?: string
  scope?: string
}

export interface SupplierAccountPricingRevision {
  id: number
  account_id: number
  supplier_id: number
  revision_kind?: 'initial' | 'change'
  status: 'pending' | 'approved' | 'rejected'
  pricing: ChannelModelPricing[]
  submit_note?: string
  review_note?: string
  reviewed_by?: number | null
  reviewed_at?: string | null
  effective_at?: string | null
  created_at: string
  updated_at: string
}

export type SupplierSettlementStatus = 'draft' | 'confirmed' | 'paid' | 'voided'

export interface SupplierSettlementPayment {
  id: number
  statement_id: number
  supplier_id: number
  paid_amount: number
  paid_at: string
  payment_reference?: string
  payment_note?: string
  created_by: number
  created_at: string
}

export interface SupplierSettlementStatement {
  id: number
  supplier_id: number
  period_start: string
  period_end: string
  status: SupplierSettlementStatus
  usage_amount: number
  adjustment_amount: number
  adjustment_reason?: string
  payable_amount: number
  request_count: number
  input_tokens: number
  output_tokens: number
  total_tokens: number
  created_by: number
  confirmed_by?: number | null
  confirmed_at?: string | null
  paid_by?: number | null
  paid_at?: string | null
  voided_by?: number | null
  voided_at?: string | null
  created_at: string
  updated_at: string
  supplier?: SupplierProfile | null
  payment?: SupplierSettlementPayment | null
}

function normalizePricingNumber(value: unknown): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  return null
}

function normalizeChannelPricing(raw: any): ChannelModelPricing {
  return {
    id: raw?.id ?? raw?.ID,
    platform: raw?.platform ?? raw?.Platform ?? '',
    models: Array.isArray(raw?.models) ? raw.models : (Array.isArray(raw?.Models) ? raw.Models : []),
    billing_mode: raw?.billing_mode ?? raw?.BillingMode ?? 'token',
    input_price: normalizePricingNumber(raw?.input_price ?? raw?.InputPrice),
    output_price: normalizePricingNumber(raw?.output_price ?? raw?.OutputPrice),
    cache_write_price: normalizePricingNumber(raw?.cache_write_price ?? raw?.CacheWritePrice),
    cache_read_price: normalizePricingNumber(raw?.cache_read_price ?? raw?.CacheReadPrice),
    image_output_price: normalizePricingNumber(raw?.image_output_price ?? raw?.ImageOutputPrice),
    per_request_price: normalizePricingNumber(raw?.per_request_price ?? raw?.PerRequestPrice),
    intervals: Array.isArray(raw?.intervals) ? raw.intervals : (Array.isArray(raw?.Intervals) ? raw.Intervals : [])
  }
}

export function normalizeSupplierPricingRevision(revision: SupplierAccountPricingRevision): SupplierAccountPricingRevision {
  return {
    ...revision,
    pricing: Array.isArray(revision.pricing)
      ? revision.pricing.map((item) => normalizeChannelPricing(item))
      : []
  }
}

export function normalizeSupplierPricingRevisions(revisions: SupplierAccountPricingRevision[]): SupplierAccountPricingRevision[] {
  return Array.isArray(revisions) ? revisions.map(normalizeSupplierPricingRevision) : []
}

export type SupplierPoolAccount = Account & { pricing_revisions?: SupplierAccountPricingRevision[] }

export const supplierAPI = {
  async oauthProviders(): Promise<SupplyOAuthProvider[]> {
    const { data } = await apiClient.get<SupplyOAuthProvider[]>('/supplier/oauth/providers')
    return data
  },

  async startPersonalOAuth(platform: SupplyOAuthPlatform): Promise<SupplyOAuthStart> {
    const { data } = await apiClient.post<SupplyOAuthStart>('/supplier/oauth/start', { platform, consent: true }, { timeout: 90000 })
    return data
  },

  async completePersonalOAuth(platform: SupplyOAuthPlatform, session: string, state: string, code: string, issuer?: string): Promise<PersonalLink> {
    const { data } = await apiClient.post<PersonalLink>('/supplier/oauth/complete', { platform, session_id: session, state, code, issuer }, { timeout: 90000 })
    return data
  },

  async cancelPersonalOAuth(platform: SupplyOAuthPlatform, session: string, state: string) {
    await apiClient.post('/supplier/oauth/cancel', { platform, session_id: session, state })
  },

  async personalLinks(): Promise<PersonalLink[]> {
    const { data } = await apiClient.get<PersonalLink[]>('/supplier/oauth/links')
    return data
  },

  async disconnectLink(id: number) {
    const { data } = await apiClient.delete<{ remote_revoked: boolean }>(`/supplier/oauth/links/${id}`)
    return data
  },

  async personalModels(id: number): Promise<string[]> {
    const { data } = await apiClient.get<string[]>(`/supplier/oauth/links/${id}/models`, { timeout: 90000 })
    return data
  },

  async invokePersonal(id: number, model: string, prompt: string): Promise<PersonalAnswer> {
    const { data } = await apiClient.post<PersonalAnswer>(`/supplier/oauth/links/${id}/invoke`, {
      model, prompt, consent: true
    }, { timeout: 90000 })
    return data
  },

  async generateClaudeAuthUrl(setupToken = false): Promise<SupplierClaudeAuthURL> {
    const endpoint = setupToken ? '/supplier/accounts/generate-setup-token-url' : '/supplier/accounts/generate-auth-url'
    const { data } = await apiClient.post<SupplierClaudeAuthURL>(endpoint, {}, { timeout: 60000 })
    return data
  },

  async exchangeClaudeCode(sessionId: string, code: string, setupToken = false): Promise<SupplierClaudeTokenInfo> {
    const endpoint = setupToken ? '/supplier/accounts/exchange-setup-token-code' : '/supplier/accounts/exchange-code'
    const { data } = await apiClient.post<SupplierClaudeTokenInfo>(endpoint, { session_id: sessionId, code }, { timeout: 90000 })
    return data
  },

  async generateOpenAIAuthUrl(redirectUri?: string): Promise<SupplierOpenAIAuthURL> {
    const payload = redirectUri ? { redirect_uri: redirectUri } : {}
    const { data } = await apiClient.post<SupplierOpenAIAuthURL>('/supplier/openai/generate-auth-url', payload, { timeout: 60000 })
    return data
  },

  async exchangeOpenAICode(sessionId: string, code: string, state: string, redirectUri?: string): Promise<SupplierOpenAITokenInfo> {
    const payload: Record<string, string> = { session_id: sessionId, code, state }
    if (redirectUri) payload.redirect_uri = redirectUri
    const { data } = await apiClient.post<SupplierOpenAITokenInfo>('/supplier/openai/exchange-code', payload, { timeout: 90000 })
    return data
  },

  async geminiOAuthCapabilities(): Promise<SupplierGeminiOAuthCapabilities> {
    const { data } = await apiClient.get<SupplierGeminiOAuthCapabilities>('/supplier/gemini/oauth/capabilities')
    return data
  },

  async generateGeminiAuthUrl(payload: { project_id?: string; oauth_type?: string; tier_id?: string }): Promise<SupplierGeminiAuthURL> {
    const { data } = await apiClient.post<SupplierGeminiAuthURL>('/supplier/gemini/oauth/auth-url', payload, { timeout: 60000 })
    return data
  },

  async exchangeGeminiCode(payload: { session_id: string; state: string; code: string; oauth_type?: string; tier_id?: string }): Promise<SupplierGeminiTokenInfo> {
    const { data } = await apiClient.post<SupplierGeminiTokenInfo>('/supplier/gemini/oauth/exchange-code', payload, { timeout: 90000 })
    return data
  },

  async endpoints(): Promise<SupplyEndpoint[]> {
    const { data } = await apiClient.get<SupplyEndpoint[]>('/supplier/endpoints')
    return data
  },

  async withdrawAccount(id: number): Promise<void> {
    await apiClient.delete(`/supplier/accounts/${id}`)
  },

  async getProfile(): Promise<SupplierProfile> {
    const { data } = await apiClient.get<SupplierProfile>('/supplier/profile')
    return data
  },

  async updateProfile(input: SupplierProfileInput): Promise<SupplierProfile> {
    const { data } = await apiClient.put<SupplierProfile>('/supplier/profile', input)
    return data
  },

  async listAccounts(page = 1, pageSize = 20, filters?: SupplierAccountFilters, signal?: AbortSignal): Promise<PaginatedResponse<SupplierPoolAccount>> {
    const { data } = await apiClient.get<PaginatedResponse<SupplierPoolAccount>>('/supplier/accounts', {
      params: { page, page_size: pageSize, include_pricing: true, ...filters }, signal
    })
    for (const item of data.items) {
      item.pricing_revisions = normalizeSupplierPricingRevisions(item.pricing_revisions ?? [])
    }
    return data
  },

  async listGroups(platform?: AccountPlatform | ''): Promise<Group[]> {
    const { data } = await apiClient.get<Group[]>('/supplier/groups', {
      params: platform ? { platform } : undefined
    })
    return data
  },

  async listProxies(): Promise<Proxy[]> {
    const { data } = await apiClient.get<Proxy[]>('/supplier/proxies')
    return data
  },

  async listModels(platform: AccountPlatform, type?: AccountType): Promise<string[]> {
    const { data } = await apiClient.get<string[]>('/supplier/models', {
      params: { platform, type }
    })
    return data
  },

  async modelPricing(model: string): Promise<ChannelModelPricing> {
    const { data } = await apiClient.get<ChannelModelPricing>('/supplier/model-pricing', {
      params: { model }
    })
    return normalizeChannelPricing(data)
  },

  async defaultPricing(): Promise<ChannelModelPricing[]> {
    const { data } = await apiClient.get<ChannelModelPricing[]>('/supplier/default-pricing')
    return (Array.isArray(data) ? data : []).map(normalizeChannelPricing)
  },

  async reauthorizeAccount(
    id: number,
    input: { credentials: Record<string, unknown>; extra?: Record<string, unknown>; expires_at?: number | null }
  ): Promise<Account> {
    const { data } = await apiClient.post<Account>(`/supplier/accounts/${id}/reauthorize`, input, {
      timeout: 120000
    })
    return data
  },

  async testAccount(input: SupplierAccountInput | CreateAccountRequest): Promise<SupplierAccountPretestResult> {
    const { data } = await apiClient.post<SupplierAccountPretestResult>('/supplier/accounts/test', input, {
      timeout: 120000
    })
    return data
  },

  async testAccountUpdate(id: number, input: SupplierAccountInput | CreateAccountRequest): Promise<SupplierAccountPretestResult> {
    const { data } = await apiClient.post<SupplierAccountPretestResult>(`/supplier/accounts/${id}/test`, input, {
      timeout: 120000
    })
    return data
  },

  async createAccount(input: SupplierAccountInput | CreateAccountRequest): Promise<Account> {
    const { data } = await apiClient.post<Account>('/supplier/accounts', input)
    return data
  },

  async updateAccount(id: number, input: SupplierAccountInput | CreateAccountRequest): Promise<Account> {
    const { data } = await apiClient.put<Account>(`/supplier/accounts/${id}`, input)
    return data
  },

  async listPricingRevisions(accountId: number): Promise<SupplierAccountPricingRevision[]> {
    const { data } = await apiClient.get<SupplierAccountPricingRevision[]>(`/supplier/accounts/${accountId}/pricing-revisions`)
    return normalizeSupplierPricingRevisions(data)
  },

  async submitPricingChange(accountId: number, input: { settlement_pricing: ChannelModelPricing[]; submit_note?: string }): Promise<SupplierAccountPricingRevision> {
    const { data } = await apiClient.post<SupplierAccountPricingRevision>(`/supplier/accounts/${accountId}/pricing-change`, input)
    return normalizeSupplierPricingRevision(data)
  },

  async requestAccountEdit(id: number, reason: string): Promise<Account> {
    const { data } = await apiClient.post<Account>(`/supplier/accounts/${id}/edit-request`, { reason })
    return data
  },

  async usageSummary(): Promise<SupplierUsageSummary> {
    const { data } = await apiClient.get<SupplierUsageSummary>('/supplier/usage/summary')
    return data
  },

  async workload(signal?: AbortSignal): Promise<Workload> {
    const { data } = await apiClient.get<Workload>('/supplier/dashboard/workload', { signal })
    return data
  },

  async report(params: SupplierReportParams, signal?: AbortSignal): Promise<SupplierReportPoint[]> {
    const { data } = await apiClient.get<SupplierReportPoint[]>('/supplier/dashboard/report', { params, signal })
    return data
  },

  async dashboardStats(): Promise<SupplierDashboardStats> {
    const { data } = await apiClient.get<SupplierDashboardStats>('/supplier/dashboard/stats')
    return data
  },

  async dashboardTrend(params?: TrendParams): Promise<TrendResponse> {
    const { data } = await apiClient.get<TrendResponse>('/supplier/dashboard/trend', { params })
    return data
  },

  async dashboardModels(params?: {
    start_date?: string
    end_date?: string
  }): Promise<ModelStatsResponse> {
    const { data } = await apiClient.get<ModelStatsResponse>('/supplier/dashboard/models', { params })
    return data
  },

  async dashboardRecent(params?: TrendParams & { page_size?: number }): Promise<PaginatedResponse<UsageLog>> {
    const { data } = await apiClient.get<PaginatedResponse<UsageLog>>('/supplier/dashboard/recent', {
      params: {
        page: 1,
        page_size: 5,
        ...params
      }
    })
    return data
  },

  async listSettlementStatements(page = 1, pageSize = 20): Promise<PaginatedResponse<SupplierSettlementStatement>> {
    const { data } = await apiClient.get<PaginatedResponse<SupplierSettlementStatement>>('/supplier/settlement-statements', {
      params: { page, page_size: pageSize }
    })
    return data
  }
}

export default supplierAPI
