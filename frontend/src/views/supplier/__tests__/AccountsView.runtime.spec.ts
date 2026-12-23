import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia } from 'pinia'
import AccountsView from '../AccountsView.vue'
import { supplierAPI } from '@/api'
import i18n, { loadLocaleMessages } from '@/i18n'

vi.mock('vue-router', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-router')>(),
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ replace: vi.fn(), push: vi.fn() })
}))
vi.mock('@/api/supplyCatalog', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/supplyCatalog')>(),
  supplyCatalogAPI: { market: vi.fn().mockResolvedValue({ revision: 1, offers: [] }) }
}))

vi.mock('@/api', () => ({
  supplierAPI: {
    listAccounts: vi.fn(),
    defaultPricing: vi.fn().mockResolvedValue([]),
    listPricingRevisions: vi.fn(),
    createAccount: vi.fn(),
    updateAccount: vi.fn(),
    submitPricingChange: vi.fn()
  }
}))

vi.mock('@/components/account', () => ({
  CreateAccountModal: {
    name: 'CreateAccountModal',
    template: '<div />'
  }
}))

vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: {
    name: 'BaseDialog',
    template: '<div><slot /><slot name="footer" /></div>'
  }
}))

const baseAccount = {
  id: 1,
  name: 'Supplier Runtime Account',
  platform: 'anthropic',
  type: 'oauth',
  proxy_id: null,
  concurrency: 1,
  priority: 0,
  status: 'active',
  error_message: null,
  last_used_at: null,
  expires_at: null,
  auto_pause_on_expired: false,
  created_at: '2026-05-01T00:00:00Z',
  updated_at: '2026-05-01T00:00:00Z',
  approval_status: 'approved',
  schedulable: true,
  rate_limited_at: null,
  rate_limit_reset_at: null,
  overload_until: null,
  temp_unschedulable_until: null,
  temp_unschedulable_reason: null,
  session_window_start: null,
  session_window_end: null,
  session_window_status: null,
  supported_models: ['claude-sonnet-4-6']
}

describe('supplier AccountsView runtime status', () => {
  beforeEach(async () => {
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
    vi.mocked(supplierAPI.listPricingRevisions).mockResolvedValue([])
  })

  it('renders the runtime column and supplier-safe status details', async () => {
    vi.mocked(supplierAPI.listAccounts).mockResolvedValue({
      items: [
        {
          ...baseAccount,
          rate_limit_reset_at: '2099-01-01T00:00:00Z',
          last_used_at: '2026-05-14T09:00:00Z',
          extra: {
            model_rate_limits: {
              'claude-sonnet-4-6': { rate_limit_reset_at: '2099-01-01T00:00:00Z' }
            },
            secret_internal_policy: 'do-not-render'
          },
          credentials: {
            access_token: 'secret-token'
          },
          proxy: {
            id: 9,
            name: 'sensitive-proxy-name'
          }
        } as any
      ],
      total: 1,
      page: 1,
      page_size: 100,
      pages: 1
    })

    const wrapper = mount(AccountsView, {
      global: {
        plugins: [createPinia(), i18n],
        stubs: {
          PersonalOAuthLinks: true,
          RouterLink: { template: '<a><slot /></a>' },
          AppLayout: { template: '<div><slot /></div>' }
        }
      }
    })

    await flushPromises()

    expect(wrapper.text()).toContain('运行')
    expect(wrapper.text()).toContain('限流中')
    expect(wrapper.text()).toContain('最近使用')
    expect(wrapper.text()).toContain('CSon46')
    expect(wrapper.text()).toContain('已入池账号')
    expect(wrapper.text()).toContain('调度池 · 运行中')
    expect(wrapper.text()).toContain('候选池 · 待拿号')
    expect(wrapper.text()).toContain('全部账号')
    expect(wrapper.text()).not.toContain('账号审核')
    expect(wrapper.text()).not.toContain('修改申请')
    expect(wrapper.text()).not.toContain('secret-token')
    expect(wrapper.text()).not.toContain('sensitive-proxy-name')
    expect(wrapper.text()).not.toContain('do-not-render')
  })
})
