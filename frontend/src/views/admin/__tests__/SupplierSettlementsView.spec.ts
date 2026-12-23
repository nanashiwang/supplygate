import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import SupplierSettlementsView from '../SupplierSettlementsView.vue'
import StatementAction from '@/components/admin/supply/StatementAction.vue'

const { report, list, generate, pay, toast, query } = vi.hoisted(() => ({
  report: vi.fn(), list: vi.fn(), generate: vi.fn(), pay: vi.fn(), toast: vi.fn(),
  query: { user_id: '19', supplier_id: '81', period_month: '2026-01' }
}))
vi.mock('@/api/admin/suppliers', () => ({
  suppliersAPI: {
    report, listSettlementStatements: list, generateSettlementStatement: generate, markSettlementStatementPaid: pay
  }
}))
vi.mock('vue-router', () => ({ useRoute: () => ({ query }) }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: toast, hideToast: vi.fn() }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
const stubs = {
  RouterLink: { template: '<a><slot /></a>' }, Pagination: true, LoadingSpinner: true,
  BaseDialog: { template: '<section><slot /><slot name="footer" /></section>' }
}
const user = { user_id: 19, supplier_id: 81, login_name: 'alice.19', username: 'Alice', email: '' }
const invoice = {
  id: 8, supplier_id: 81, period_start: '2026-01-01T00:00:00+08:00',
  status: 'confirmed', request_count: 2, total_tokens: 88, payable_amount: 8.75,
  usage_amount: 8.5, adjustment_amount: 0.25
}

describe('monthly reconciliation', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    report.mockResolvedValue({ items: [user], end_date: '2026-02-01', timezone: 'Asia/Shanghai' })
    list.mockResolvedValue({ items: [], total: 0 })
  })

  it('only retries pending usage at current rates after explicit consent', async () => {
    generate.mockRejectedValueOnce({ reason: 'SUPPLIER_PRICING_PENDING' })
    const view = mount(SupplierSettlementsView, { global: { stubs } })
    await flushPromises()
    await view.get('.workspace-panel .btn-primary').trigger('click')
    await view.get('#statement-form').trigger('submit')
    await flushPromises()
    expect(view.text()).toContain('待核算')
    expect(generate).toHaveBeenCalledTimes(1)
    await view.get('#statement-form input[type=checkbox]').setValue(true)
    await view.get('#statement-form').trigger('submit')
    await flushPromises()
    expect(generate).toHaveBeenLastCalledWith({ supplier_id: 81, period_month: '2026-01', reprice_pending: true })
    view.unmount()
  })

  it('resolves the user and supplier independently and only generates from explicit confirmation', async () => {
    const view = mount(SupplierSettlementsView, { global: { stubs } })
    await flushPromises()
    expect(report).toHaveBeenCalledWith(expect.objectContaining({ user_id: 19 }))
    expect(list).toHaveBeenCalledTimes(1)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ supplier_id: 81, period_month: '2026-01' }))
    expect(view.text()).toContain(user.login_name + ' · #19')
    expect(generate).not.toHaveBeenCalled()
    await view.get('.workspace-panel .btn-primary').trigger('click')
    expect(generate).not.toHaveBeenCalled()
    await view.get('#statement-form').trigger('submit')
    await flushPromises()
    expect(generate).toHaveBeenCalledWith({ supplier_id: 81, period_month: '2026-01' })
    expect(list).toHaveBeenCalledTimes(2)
    view.unmount()
  })

  it('identifies a supplier by login account even if a contact email exists', async () => {
    const email = 'demo@example.test'
    report.mockResolvedValueOnce({ items: [{ ...user, email }], end_date: '2026-02-01', timezone: 'Asia/Shanghai' })
    const view = mount(SupplierSettlementsView, { global: { stubs } })
    await flushPromises()
    expect(view.text()).toContain(user.login_name)
    expect(view.text()).not.toContain(email)
    view.unmount()
  })

  it('does not present unfiltered bills or allow generation with mismatched IDs', async () => {
    report.mockResolvedValue({ items: [{ ...user, supplier_id: 98 }], end_date: '2026-02-01', timezone: 'Asia/Shanghai' })
    const view = mount(SupplierSettlementsView, { global: { stubs } })
    await flushPromises()
    expect(view.get('[role=alert]').text()).toContain('重新选择')
    expect(list).not.toHaveBeenCalled()
    expect(view.get('.workspace-panel .btn-primary').attributes('disabled')).toBeDefined()
    view.unmount()
  })

  it('prevents resubmission during a payment and never generates a new draft for a locked month', async () => {
    let complete!: () => void
    pay.mockImplementation(() => new Promise<void>(resolve => { complete = resolve }))
    list.mockResolvedValue({ items: [invoice], total: 1 })
    const view = mount(SupplierSettlementsView, { global: { stubs } })
    await flushPromises()
    expect(view.get('.workspace-panel .btn-primary').attributes('disabled')).toBeDefined()
    await view.get('.statement .btn-primary').trigger('click')
    expect(view.findComponent(StatementAction).text()).toContain('系统不会转账')
    const form = view.get('#statement-form')
    await form.trigger('submit')
    await form.trigger('submit')
    expect(pay).toHaveBeenCalledOnce()
    expect(pay).toHaveBeenCalledWith(8, expect.objectContaining({ paid_amount: 8.75 }))
    complete()
    await flushPromises()
    expect(view.find('#statement-form').exists()).toBe(false)
    view.unmount()
  })
})
