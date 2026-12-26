import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import SettlementsView from '../SettlementsView.vue'
import WithdrawalsView from '../WithdrawalsView.vue'
import BalanceView from '../BalanceView.vue'

const mocks = vi.hoisted(() => ({
  overview: vi.fn(),
  realtimeAccounts: vi.fn(),
  statementAccounts: vi.fn(),
  listSettlementStatements: vi.fn(),
  listWithdrawals: vi.fn(),
  createWithdrawal: vi.fn(),
  cancelWithdrawal: vi.fn(),
  setPayoutPassword: vi.fn(),
  ledger: vi.fn(),
  showSuccess: vi.fn()
}))

vi.mock('@/api/supplier', () => ({
  supplierAPI: {
    listSettlementStatements: mocks.listSettlementStatements
  }
}))

vi.mock('@/api/supplierFinance', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/supplierFinance')>()
  return {
    ...actual,
    supplierFinanceAPI: {
      overview: mocks.overview,
      realtimeAccounts: mocks.realtimeAccounts,
      statementAccounts: mocks.statementAccounts,
      listWithdrawals: mocks.listWithdrawals,
      createWithdrawal: mocks.createWithdrawal,
      cancelWithdrawal: mocks.cancelWithdrawal,
      setPayoutPassword: mocks.setPayoutPassword,
      ledger: mocks.ledger
    }
  }
})

vi.mock('@/stores', () => ({
  useAppStore: () => ({ siteName: '星池', showSuccess: mocks.showSuccess }),
  useAuthStore: () => ({ user: { login_name: 'demo_user', email: 'demo@example.test' } })
}))

vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))

const stubs = {
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
  Pagination: true,
  LoadingSpinner: true,
  BaseDialog: { props: ['show', 'title'], template: '<section v-if="show"><h3>{{ title }}</h3><slot /><slot name="footer" /></section>' }
}

function makeI18n() {
  return createI18n({ legacy: false, locale: 'zh', messages: { zh } })
}

const baseOverview = {
  timezone: 'Asia/Shanghai',
  updated_at: '2026-12-23T00:35:00+08:00',
  raw_balance: 150.567,
  withdrawable_balance: 150.56,
  confirmed_total: 485.74,
  realtime_total: 25.0,
  transfer_total: 0,
  withdrawn_total: 360.173,
  pending_withdrawal_usd: 0,
  has_pending_withdrawal: false,
  today_withdrawal_used: false,
  has_payout_password: true,
  min_withdrawal_usd: 10,
  realtime_days: [
    {
      date: '2026-12-23',
      official_cost: 50.0,
      accrued_amount: 25.0,
      request_count: 120,
      total_tokens: 90000,
      status: 'accrued'
    }
  ]
}

describe('Finance module views', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    mocks.overview.mockResolvedValue({ ...baseOverview })
    mocks.listSettlementStatements.mockResolvedValue({
      items: [
        {
          id: 6323,
          supplier_id: 1,
          period_start: '2026-12-17T00:00:00+08:00',
          period_end: '2026-12-18T00:00:00+08:00',
          status: 'confirmed',
          official_amount: 867.74,
          usage_amount: 485.74,
          adjustment_amount: 0,
          payable_amount: 485.74,
          request_count: 8856,
          input_tokens: 1000,
          output_tokens: 2000,
          total_tokens: 3000,
          created_by: 1,
          created_at: '2026-12-18T06:09:00+08:00',
          updated_at: '2026-12-18T06:09:00+08:00'
        }
      ],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
    mocks.statementAccounts.mockResolvedValue([
      {
        account_id: 11,
        account_name: 'openai-main',
        platform: 'openai',
        supply_mode: 'api',
        channel: 'OpenAI（大额）',
        request_count: 8856,
        total_tokens: 3000,
        official_cost: 867.74,
        settled_amount: 485.74,
        effective_rate: 0.5598,
        withdrawn: false
      }
    ])
    mocks.listWithdrawals.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 1 })
    mocks.ledger.mockResolvedValue({
      summary: {
        start_date: '2026-12-09',
        end_date: '2026-12-23',
        opening_balance: 0,
        settlement_total: 2208.45,
        transfer_total: 227.07,
        withdrawal_total: -2435.52,
        closing_balance: 0
      },
      items: [
        {
          id: 'wd-req-3045',
          occurred_at: '2026-12-19T11:14:00+08:00',
          type: 'withdrawal',
          subtype: 'withdraw_request',
          delta: -64.82,
          balance_after: 0,
          title: '申请提现 #3045',
          subtitle: 'paid',
          ref_id: 3045,
          ref_status: 'paid'
        }
      ],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
  })

  it('renders statements page with real-time settlement, withdrawable balance, and account breakdown modal', async () => {
    const view = mount(SettlementsView, {
      global: { plugins: [createPinia(), makeI18n()], stubs }
    })
    await flushPromises()

    expect(view.text()).toContain('实时结算')
    expect(view.text()).toContain('2026-12-23')
    expect(view.text()).toContain('$150.56')
    expect(view.text()).toContain('#6323')
    expect(view.text()).toContain('$867.74')
    expect(view.text()).toContain('$485.74')
    expect(view.find('a[href="/supplier/balance"]').exists()).toBe(true)
    expect(view.find('a[href="/supplier/withdrawals"]').exists()).toBe(true)

    const detailButtons = view.findAll('button').filter(b => b.text() === '账号明细')
    expect(detailButtons.length).toBe(2)
    await detailButtons[1].trigger('click')
    await flushPromises()
    expect(mocks.statementAccounts).toHaveBeenCalledWith(6323)
    expect(view.text()).toContain('openai-main')
    view.unmount()
  })

  it('rejects excess withdrawal without clamping and requires double-entry plus payout password', async () => {
    mocks.createWithdrawal.mockResolvedValue({ id: 77, status: 'pending' })
    const view = mount(WithdrawalsView, {
      global: { plugins: [createPinia(), makeI18n()], stubs }
    })
    await flushPromises()

    expect(view.text()).toContain('USDT · TRC20')
    expect(view.text()).toContain('币安 UID')
    expect(view.text()).toContain('欧易 UID')

    const amountInput = view.find('input[inputmode="decimal"]')
    await amountInput.setValue('200.00')
    expect(view.text()).toContain('可提现余额不足')
    // Must not clamp user input
    expect((amountInput.element as HTMLInputElement).value).toBe('200.00')

    // Switch to Binance UID and enter valid amount
    const binanceBtn = view.findAll('[role="radio"]').find(el => el.text().includes('币安 UID'))
    expect(binanceBtn).toBeDefined()
    await binanceBtn!.trigger('click')
    await amountInput.setValue('50.00')
    const accountInputs = view.findAll('input[type="text"]')
    await accountInputs[1].setValue('1248778657')
    await accountInputs[2].setValue('yuyuyu01')

    await view.find('form').trigger('submit')
    await flushPromises()
    expect(view.text()).toContain('确认提现信息')

    // Mismatched confirmation UID blocked
    const confirmForm = view.get('#confirm-withdrawal-form')
    await confirmForm.get('input[type="text"]').setValue('9999999999')
    await confirmForm.get('input[type="password"]').setValue('pay123456')
    await confirmForm.trigger('submit')
    expect(view.text()).toContain('不一致')
    expect(mocks.createWithdrawal).not.toHaveBeenCalled()

    // Exact match submits
    await confirmForm.get('input[type="text"]').setValue('1248778657')
    await confirmForm.trigger('submit')
    await flushPromises()
    expect(mocks.createWithdrawal).toHaveBeenCalledWith({
      amount: 50,
      payee_method: 'binance_uid',
      payee_account: '1248778657',
      confirm_payee_account: '1248778657',
      payee_nickname: 'yuyuyu01',
      payout_password: 'pay123456'
    })
    view.unmount()
  })

  it('shows explicit minimum $10 notice when balance is below threshold and never blocks on daily limit', async () => {
    mocks.overview.mockResolvedValue({
      ...baseOverview,
      raw_balance: 0.170479,
      withdrawable_balance: 0.17,
      today_withdrawal_used: true
    })
    const lowView = mount(WithdrawalsView, {
      global: { plugins: [createPinia(), makeI18n()], stubs }
    })
    await flushPromises()

    expect(lowView.text()).toContain('随时可申请提现，每天不限次数')
    expect(lowView.text()).toContain('单笔最低提现金额 $10.00')
    expect(lowView.text()).toContain('当前可提现余额 $0.17，未达到单笔最低提现金额 $10.00')
    expect(lowView.text()).toContain('未达到单笔最低提现金额 $10.00（已向下取整到分）')
    expect(lowView.find('input[inputmode="decimal"]').attributes('disabled')).toBeDefined()
    lowView.unmount()

    // Even if today_withdrawal_used is true, sufficient balance with no pending withdrawal remains enabled.
    mocks.overview.mockResolvedValue({
      ...baseOverview,
      withdrawable_balance: 25,
      has_pending_withdrawal: false,
      today_withdrawal_used: true
    })
    const readyView = mount(WithdrawalsView, {
      global: { plugins: [createPinia(), makeI18n()], stubs }
    })
    await flushPromises()

    expect(readyView.text()).not.toContain('未达到单笔最低提现金额')
    expect(readyView.find('input[inputmode="decimal"]').attributes('disabled')).toBeUndefined()
    readyView.unmount()
  })

  it('renders balance details page with period reconciliation summary and ledger entries', async () => {
    const view = mount(BalanceView, {
      global: { plugins: [createPinia(), makeI18n()], stubs }
    })
    await flushPromises()

    expect(view.text()).toContain('余额明细')
    expect(view.text()).toContain('$150.56')
    expect(view.text()).toContain('期初余额')
    expect(view.text()).toContain('+$2,208.45')
    expect(view.text()).toContain('+$227.07')
    expect(view.text()).toContain('-$2,435.52')
    expect(view.text()).toContain('申请提现 #3045')
    expect(view.text()).toContain('现在的状态：已到账')
    expect(view.find('a[href="/supplier/withdrawals"]').exists()).toBe(true)
    view.unmount()
  })
})
