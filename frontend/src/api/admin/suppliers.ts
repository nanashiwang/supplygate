import { apiClient } from '../client'
import type { Account, ChannelModelPricing, PaginatedResponse } from '@/types'
import {
  normalizeSupplierPricingRevision,
  normalizeSupplierPricingRevisions,
  type SupplyOAuthProvider,
  type SupplyOAuthPlatform,
  type PersonalLink,
  type SupplierAccountPricingRevision,
  type SupplierProfile,
  type SupplierPoolAccount,
  type SupplierSettlementStatement,
  type SupplierSettlementStatus,
  type SupplierStatus
} from '../supplier'

export interface SupplierAccountApprovalInput {
  group_ids?: number[]
  priority?: number
  rate_multiplier?: number
  schedulable?: boolean
}

export interface SupplierSettlementListParams {
  page?: number
  page_size?: number
  supplier_id?: number | null
  status?: SupplierSettlementStatus | ''
  period_month?: string
}

export interface SupplierSettlementGenerateInput {
  reprice_pending?: boolean
  supplier_id: number
  period_month: string
}

export interface SupplierSettlementConfirmInput {
  adjustment_amount?: number
  adjustment_reason?: string
}

export interface SupplierSettlementPaymentInput {
  paid_amount: number
  paid_at?: string
  payment_reference?: string
  payment_note?: string
}

export type ReportPreset = 'today' | 'yesterday' | '7d' | 'month' | 'last_month'
export interface SupplyQuery {
  preset?: ReportPreset
  start_date?: string
  end_date?: string
  search?: string
  user_id?: number
  page?: number
  page_size?: number
}

export interface SupplyAmounts {
  requests: number
  tokens: number
  standard: number
  charged: number
  supply: number
}

interface ResourceTotals {
  accounts: number
  available: number
  pending: number
}

export interface SupplyProvider extends SupplyAmounts, ResourceTotals {
  login_name?: string
  supplier_id: number
  user_id: number
  username: string
  company: string
  email: string
  last_used: string | null
  statement_status: SupplierSettlementStatus | ''
  payable: number
  paid: number
}

interface SupplyPeriod {
  start_date: string
  end_date: string
  statement_month: string
  timezone: string
  page: number
  page_size: number
}

export interface SupplyReport extends SupplyPeriod {
  summary: SupplyAmounts & ResourceTotals & {
    providers: number
    active: number
    drafts: number
    confirmed: number
    outstanding: number
    paid: number
  }
  items: SupplyProvider[]
  trend: (SupplyAmounts & { bucket: string })[]
}

export interface SupplyBreakdown extends SupplyAmounts {
  name: string
  account_id?: number
  withdrawn?: boolean
}

export interface SupplyDetail extends SupplyPeriod {
  total: number
  accounts: SupplyBreakdown[]
  models: SupplyBreakdown[]
  calls: (Omit<SupplyAmounts, 'requests'> & {
    id: number
    created_at: string
    supply_mode?: string
    channel?: string
    discount?: number
    pending?: boolean
    request_id: string
    account_id: number
    account_name: string
    key_id: number
    model: string
  })[]
}

export const suppliersAPI = {
  async oauthLinks(status: string, page: number): Promise<{
    items: PersonalLink[]
    total: number
    page_size: number
    callback_base: string
    providers: SupplyOAuthProvider[]
  }> {
    const { data } = await apiClient.get('/admin/suppliers/oauth', { params: { status, page } })
    return data
  },

  async setIdentityClient(platform: SupplyOAuthPlatform, id: string, secret: string, basic: boolean) {
    await apiClient.put(`/admin/suppliers/oauth/clients/${platform}`, { client_id: id, client_secret: secret, client_secret_basic: basic })
  },

  async removeIdentityClient(platform: SupplyOAuthPlatform) {
    await apiClient.delete(`/admin/suppliers/oauth/clients/${platform}`)
  },

  async reviewOAuthLink(id: number, decision: 'approve' | 'reject') {
    const { data } = await apiClient.post<{ remote_revoked: boolean }>(`/admin/suppliers/oauth/${id}/review`, { decision })
    return data
  },

  async report(params: SupplyQuery, signal?: AbortSignal): Promise<SupplyReport> {
    const { data } = await apiClient.get<SupplyReport>('/admin/suppliers/operations', { params, signal })
    return data
  },

  async detail(supplierID: number, params: SupplyQuery, signal?: AbortSignal): Promise<SupplyDetail> {
    const { data } = await apiClient.get<SupplyDetail>(`/admin/suppliers/operations/${supplierID}`, { params, signal })
    return data
  },

  async listProfiles(page = 1, pageSize = 20, status?: SupplierStatus | ''): Promise<PaginatedResponse<SupplierProfile>> {
    const { data } = await apiClient.get<PaginatedResponse<SupplierProfile>>('/admin/suppliers', {
      params: { page, page_size: pageSize, status: status || undefined }
    })
    return data
  },

  async reviewProfile(id: number, status: SupplierStatus, reviewNote = ''): Promise<SupplierProfile> {
    const { data } = await apiClient.put<SupplierProfile>(`/admin/suppliers/${id}/review`, {
      status,
      review_note: reviewNote
    })
    return data
  },

  async listAccounts(
    page = 1,
    pageSize = 20,
    approvalStatus?: '' | 'pending' | 'approved' | 'rejected' | 'returned',
    supplierID?: number,
    extra?: { pool?: '' | 'candidate' | 'dispatch' | 'pending'; supply_mode?: string; platform?: string; search?: string }
  ): Promise<PaginatedResponse<SupplierPoolAccount>> {
    const { data } = await apiClient.get<PaginatedResponse<SupplierPoolAccount>>('/admin/supplier-accounts', {
      params: {
        page,
        page_size: pageSize,
        approval_status: approvalStatus || undefined,
        supplier_id: supplierID || undefined,
        pool: extra?.pool || undefined,
        supply_mode: extra?.supply_mode || undefined,
        platform: extra?.platform || undefined,
        search: extra?.search || undefined
      }
    })
    for (const item of data.items) {
      item.pricing_revisions = normalizeSupplierPricingRevisions(item.pricing_revisions ?? [])
    }
    return data
  },

  async dispatchAccounts(input: {
    account_ids: number[]
    group_ids?: number[]
    priority?: number
    rate_multiplier?: number
  }): Promise<{ updated: number }> {
    const { data } = await apiClient.post<{ updated: number }>('/admin/supplier-accounts/dispatch', input)
    return data
  },

  async parkAccounts(accountIDs: number[]): Promise<{ updated: number }> {
    const { data } = await apiClient.post<{ updated: number }>('/admin/supplier-accounts/park', {
      account_ids: accountIDs
    })
    return data
  },

  async getDefaultPricing(): Promise<ChannelModelPricing[]> {
    const { data } = await apiClient.get<ChannelModelPricing[]>('/admin/suppliers/default-pricing')
    if (!Array.isArray(data)) throw new Error('统一单价数据异常，请重新加载')
    return data
  },

  async setDefaultPricing(pricing: ChannelModelPricing[]): Promise<ChannelModelPricing[]> {
    const { data } = await apiClient.put<ChannelModelPricing[]>('/admin/suppliers/default-pricing', { pricing })
    if (!Array.isArray(data)) throw new Error('统一单价数据异常，请重新加载')
    return data
  },

  async getPoolPolicy(): Promise<{ auto_dispatch: boolean }> {
    const { data } = await apiClient.get<{ auto_dispatch: boolean }>('/admin/suppliers/pool-policy')
    return data
  },

  async setPoolPolicy(autoDispatch: boolean): Promise<{ auto_dispatch: boolean }> {
    const { data } = await apiClient.put<{ auto_dispatch: boolean }>('/admin/suppliers/pool-policy', {
      auto_dispatch: autoDispatch
    })
    return data
  },

  async approveAccount(id: number, input: SupplierAccountApprovalInput): Promise<Account> {
    const { data } = await apiClient.post<Account>(`/admin/supplier-accounts/${id}/approve`, input)
    return data
  },

  async rejectAccount(id: number, rejectReason: string): Promise<Account> {
    const { data } = await apiClient.post<Account>(`/admin/supplier-accounts/${id}/reject`, {
      reject_reason: rejectReason
    })
    return data
  },

  async returnAccountForEdit(id: number, reviewNote = ''): Promise<Account> {
    const { data } = await apiClient.post<Account>(`/admin/supplier-accounts/${id}/return`, {
      review_note: reviewNote
    })
    return data
  },

  async rejectAccountEditRequest(id: number, reviewNote = ''): Promise<Account> {
    const { data } = await apiClient.post<Account>(`/admin/supplier-accounts/${id}/edit-request/reject`, {
      review_note: reviewNote
    })
    return data
  },

  async listPricingRevisions(accountId: number): Promise<SupplierAccountPricingRevision[]> {
    const { data } = await apiClient.get<SupplierAccountPricingRevision[]>(`/admin/supplier-accounts/${accountId}/pricing-revisions`)
    return normalizeSupplierPricingRevisions(data)
  },

  async approvePricingRevision(revisionId: number, reviewNote = ''): Promise<SupplierAccountPricingRevision> {
    const { data } = await apiClient.post<SupplierAccountPricingRevision>(`/admin/supplier-account-pricing-revisions/${revisionId}/approve`, {
      review_note: reviewNote
    })
    return normalizeSupplierPricingRevision(data)
  },

  async rejectPricingRevision(revisionId: number, reviewNote = ''): Promise<SupplierAccountPricingRevision> {
    const { data } = await apiClient.post<SupplierAccountPricingRevision>(`/admin/supplier-account-pricing-revisions/${revisionId}/reject`, {
      review_note: reviewNote
    })
    return normalizeSupplierPricingRevision(data)
  },

  async listSettlementStatements(params: SupplierSettlementListParams = {}): Promise<PaginatedResponse<SupplierSettlementStatement>> {
    const { data } = await apiClient.get<PaginatedResponse<SupplierSettlementStatement>>('/admin/supplier-settlement-statements', {
      params: {
        page: params.page ?? 1,
        page_size: params.page_size ?? 20,
        supplier_id: params.supplier_id || undefined,
        status: params.status || undefined,
        period_month: params.period_month || undefined
      }
    })
    return data
  },

  async generateSettlementStatement(input: SupplierSettlementGenerateInput): Promise<SupplierSettlementStatement> {
    const { data } = await apiClient.post<SupplierSettlementStatement>('/admin/supplier-settlement-statements/generate', input)
    return data
  },

  async confirmSettlementStatement(id: number, input: SupplierSettlementConfirmInput): Promise<SupplierSettlementStatement> {
    const { data } = await apiClient.post<SupplierSettlementStatement>(`/admin/supplier-settlement-statements/${id}/confirm`, input)
    return data
  },

  async markSettlementStatementPaid(id: number, input: SupplierSettlementPaymentInput): Promise<SupplierSettlementStatement> {
    const { data } = await apiClient.post<SupplierSettlementStatement>(`/admin/supplier-settlement-statements/${id}/mark-paid`, input)
    return data
  },

  async voidSettlementStatement(id: number): Promise<SupplierSettlementStatement> {
    const { data } = await apiClient.post<SupplierSettlementStatement>(`/admin/supplier-settlement-statements/${id}/void`)
    return data
  }
}

export type { ChannelModelPricing }

export default suppliersAPI
