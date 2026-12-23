import { apiClient } from './client'
import type { PaginatedResponse } from '@/types'
import type { SupplierProfile } from './supplier'

export type PayeeMethod = 'usdt_trc20' | 'usdt_bep20' | 'usdt_erc20' | 'binance_uid' | 'okx_uid'
export type WithdrawalStatus = 'pending' | 'paid' | 'rejected' | 'cancelled'
export type LedgerEntryType = 'settlement' | 'withdrawal' | 'transfer'
export type BalanceTransferKind = 'transfer' | 'adjustment'

export interface SupplierRealtimeSettlementDay {
  date: string
  official_cost: number
  accrued_amount: number
  request_count: number
  total_tokens: number
  status: 'accrued' | 'draft_pending'
}

export interface SupplierFinanceOverview {
  timezone: string
  updated_at: string
  raw_balance: number
  withdrawable_balance: number
  confirmed_total: number
  realtime_total: number
  transfer_total: number
  withdrawn_total: number
  pending_withdrawal_usd: number
  has_pending_withdrawal: boolean
  today_withdrawal_used: boolean
  has_payout_password: boolean
  min_withdrawal_usd: number
  realtime_days: SupplierRealtimeSettlementDay[]
}

export interface SupplierPeriodAccountItem {
  account_id: number
  account_name: string
  platform: string
  supply_mode: string
  channel: string
  request_count: number
  total_tokens: number
  official_cost: number
  settled_amount: number
  effective_rate?: number | null
  withdrawn: boolean
}

export interface SupplierWithdrawal {
  id: number
  supplier_id: number
  amount: number
  payee_method: PayeeMethod
  payee_account: string
  payee_nickname: string
  status: WithdrawalStatus
  transfer_proof: string
  reject_reason: string
  admin_note?: string
  reviewed_by?: number | null
  reviewed_at?: string | null
  paid_at?: string | null
  cancelled_at?: string | null
  created_at: string
  updated_at: string
  supplier?: SupplierProfile | null
}

export interface SupplierWithdrawalCreateInput {
  amount: number
  payee_method: PayeeMethod
  payee_account: string
  confirm_payee_account: string
  payee_nickname?: string
  payout_password: string
}

export interface SupplierPayoutPasswordInput {
  current_password: string
  new_password: string
  confirm_password: string
}

export interface SupplierBalanceLedgerEntry {
  id: string
  occurred_at: string
  type: LedgerEntryType
  subtype: string
  delta: number
  balance_after: number
  title: string
  subtitle: string
  ref_id?: number
  ref_status?: string
  ref_date?: string
  ref_period?: string
  ref_total?: number
  ref_pre_booked?: number
  counterparty?: string
}

export interface SupplierBalanceLedgerSummary {
  start_date: string
  end_date: string
  opening_balance: number
  settlement_total: number
  transfer_total: number
  withdrawal_total: number
  closing_balance: number
}

export interface SupplierBalanceLedgerResponse {
  summary: SupplierBalanceLedgerSummary
  items: SupplierBalanceLedgerEntry[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface AdminWithdrawalsPage extends PaginatedResponse<SupplierWithdrawal> {
  pending_count: number
}

export interface SupplierBalanceTransfer {
  id: number
  supplier_id: number
  counterparty_supplier_id?: number | null
  transfer_group_id?: string
  amount: number
  kind: BalanceTransferKind
  note: string
  created_by: number
  created_at: string
  supplier?: SupplierProfile | null
  counterparty?: SupplierProfile | null
}

export interface AdminBalanceTransferInput {
  kind: BalanceTransferKind
  from_supplier_id?: number
  to_supplier_id?: number
  supplier_id?: number
  amount: number
  note: string
}

export const PAYEE_METHODS: ReadonlyArray<{
  value: PayeeMethod
  isExchangeUID: boolean
}> = [
  { value: 'usdt_trc20', isExchangeUID: false },
  { value: 'usdt_bep20', isExchangeUID: false },
  { value: 'usdt_erc20', isExchangeUID: false },
  { value: 'binance_uid', isExchangeUID: true },
  { value: 'okx_uid', isExchangeUID: true }
]

const usd2 = new Intl.NumberFormat('en-US', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2
})

export function formatFinanceUSD(value: number | null | undefined): string {
  const num = Number(value ?? 0)
  if (!Number.isFinite(num)) return '$0.00'
  const normalized = Math.abs(num) < 0.00005 ? 0 : num
  return normalized < 0 ? `-$${usd2.format(Math.abs(normalized))}` : `$${usd2.format(normalized)}`
}

export function formatSignedFinanceUSD(value: number | null | undefined): string {
  const num = Number(value ?? 0)
  if (!Number.isFinite(num) || Math.abs(num) < 0.00005) return '$0.00'
  return num > 0 ? `+$${usd2.format(num)}` : `-$${usd2.format(Math.abs(num))}`
}

export function formatStatementPeriod(start: string, end: string): string {
  const s = start.slice(0, 10)
  if (!end) return s
  const d = new Date(end.slice(0, 10) + 'T00:00:00Z')
  if (Number.isNaN(d.getTime())) return s
  d.setUTCDate(d.getUTCDate() - 1)
  const e = d.toISOString().slice(0, 10)
  return e < s ? s : `${s} ~ ${e}`
}

export function formatShortDateTime(iso?: string | null): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso.slice(0, 16).replace('T', ' ')
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export const supplierFinanceAPI = {
  async overview(): Promise<SupplierFinanceOverview> {
    const { data } = await apiClient.get<SupplierFinanceOverview>('/supplier/finance/overview')
    return data
  },

  async realtimeAccounts(date: string): Promise<SupplierPeriodAccountItem[]> {
    const { data } = await apiClient.get<SupplierPeriodAccountItem[]>('/supplier/finance/realtime-accounts', {
      params: { date }
    })
    return data
  },

  async statementAccounts(id: number): Promise<SupplierPeriodAccountItem[]> {
    const { data } = await apiClient.get<SupplierPeriodAccountItem[]>(`/supplier/settlement-statements/${id}/accounts`)
    return data
  },

  async setPayoutPassword(input: SupplierPayoutPasswordInput): Promise<void> {
    await apiClient.put('/supplier/finance/payout-password', input)
  },

  async listWithdrawals(page = 1, pageSize = 20): Promise<PaginatedResponse<SupplierWithdrawal>> {
    const { data } = await apiClient.get<PaginatedResponse<SupplierWithdrawal>>('/supplier/withdrawals', {
      params: { page, page_size: pageSize }
    })
    return data
  },

  async createWithdrawal(input: SupplierWithdrawalCreateInput): Promise<SupplierWithdrawal> {
    const { data } = await apiClient.post<SupplierWithdrawal>('/supplier/withdrawals', input)
    return data
  },

  async cancelWithdrawal(id: number): Promise<SupplierWithdrawal> {
    const { data } = await apiClient.post<SupplierWithdrawal>(`/supplier/withdrawals/${id}/cancel`)
    return data
  },

  async ledger(params?: {
    type?: LedgerEntryType | ''
    start_date?: string
    end_date?: string
    page?: number
    page_size?: number
  }): Promise<SupplierBalanceLedgerResponse> {
    const { data } = await apiClient.get<SupplierBalanceLedgerResponse>('/supplier/finance/ledger', { params })
    return data
  },

  // Admin Finance APIs
  async adminStatementAccounts(id: number): Promise<SupplierPeriodAccountItem[]> {
    const { data } = await apiClient.get<SupplierPeriodAccountItem[]>(`/admin/supplier-settlement-statements/${id}/accounts`)
    return data
  },

  async adminListWithdrawals(params?: {
    page?: number
    page_size?: number
    status?: WithdrawalStatus | ''
    supplier_id?: number
  }): Promise<AdminWithdrawalsPage> {
    const { data } = await apiClient.get<AdminWithdrawalsPage>('/admin/supplier-withdrawals', { params })
    return data
  },

  async adminMarkWithdrawalPaid(
    id: number,
    input: { transfer_proof: string; paid_at?: string; admin_note?: string }
  ): Promise<SupplierWithdrawal> {
    const { data } = await apiClient.post<SupplierWithdrawal>(`/admin/supplier-withdrawals/${id}/mark-paid`, input)
    return data
  },

  async adminRejectWithdrawal(id: number, reject_reason: string): Promise<SupplierWithdrawal> {
    const { data } = await apiClient.post<SupplierWithdrawal>(`/admin/supplier-withdrawals/${id}/reject`, {
      reject_reason
    })
    return data
  },

  async adminListBalanceTransfers(params?: {
    page?: number
    page_size?: number
    supplier_id?: number
    kind?: BalanceTransferKind | ''
  }): Promise<PaginatedResponse<SupplierBalanceTransfer>> {
    const { data } = await apiClient.get<PaginatedResponse<SupplierBalanceTransfer>>('/admin/supplier-balance-transfers', {
      params
    })
    return data
  },

  async adminCreateBalanceTransfer(input: AdminBalanceTransferInput): Promise<SupplierBalanceTransfer[]> {
    const { data } = await apiClient.post<SupplierBalanceTransfer[]>('/admin/supplier-balance-transfers', input)
    return data
  }
}

export default supplierFinanceAPI
