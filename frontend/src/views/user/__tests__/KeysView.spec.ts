import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh'

const { listMock, createMock, updateMock, deleteMock, getUsageMock, getPublicSettingsMock, showSuccessMock, showErrorMock } = vi.hoisted(() => ({
  listMock: vi.fn(),
  createMock: vi.fn(),
  updateMock: vi.fn(),
  deleteMock: vi.fn(),
  getUsageMock: vi.fn(),
  getPublicSettingsMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn()
}))

vi.mock('@/api', () => ({
  keysAPI: {
    list: listMock,
    create: createMock,
    update: updateMock,
    delete: deleteMock,
    toggleStatus: vi.fn()
  },
  authAPI: {
    getPublicSettings: getPublicSettingsMock
  },
  usageAPI: {
    getDashboardApiKeysUsage: getUsageMock
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess: showSuccessMock,
    showError: showErrorMock
  })
}))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep: () => false,
    nextStep: vi.fn()
  })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard: vi.fn().mockResolvedValue(true)
  })
}))

vi.mock('@/composables/usePersistedPageSize', () => ({
  getPersistedPageSize: () => 20
}))

import KeysView from '../KeysView.vue'

async function mountKeysView(initialPath = '/keys') {
  const pinia = createPinia()
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }]
  })
  await router.push(initialPath)
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
  const wrapper = mount(KeysView, {
    global: {
      plugins: [pinia, router, i18n],
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: {
          template: '<div><slot name="filters" /><slot name="actions" /><slot name="table" /><slot name="pagination" /></div>'
        },
        DataTable: {
          props: ['columns', 'data'],
          template: '<div><div data-testid="table-cols">{{ columns.map(c => c.label).join(",") }}</div><div v-for="row in data" :key="row.id"><slot name="cell-pool" :row="row" /></div></div>'
        },
        Pagination: true,
        ConfirmDialog: true,
        EmptyState: true,
        SearchInput: true,
        Select: {
          props: ['modelValue', 'options'],
          template: '<select :value="modelValue" @change="$emit(\'update:model-value\', $event.target.value)"><option v-for="opt in options" :key="opt.value" :value="opt.value">{{ opt.label }}</option></select>'
        },
        Icon: true,
        UseKeyModal: true,
        EndpointPopover: true,
        BaseDialog: {
          props: ['show', 'title'],
          template: '<div v-if="show" data-testid="key-dialog"><h3>{{ title }}</h3><slot /><slot name="footer" /></div>'
        }
      }
    }
  })
  await flushPromises()
  return { wrapper, router }
}

describe('KeysView 关联号池', () => {
  beforeEach(() => {
    listMock.mockReset()
    createMock.mockReset()
    updateMock.mockReset()
    deleteMock.mockReset()
    getUsageMock.mockReset()
    getPublicSettingsMock.mockReset()
    showSuccessMock.mockReset()
    showErrorMock.mockReset()

    listMock.mockResolvedValue({
      items: [
        {
          id: 1,
          user_id: 1,
          key: 'sk-test-1234567890abcdef',
          name: '订阅测试 Key',
          group_id: null,
          pool_scopes: ['anthropic:subscription', 'openai:api'],
          status: 'active',
          ip_whitelist: [],
          ip_blacklist: [],
          last_used_at: null,
          quota: 0,
          quota_used: 0,
          expires_at: null,
          created_at: '2026-12-25T10:00:00Z',
          updated_at: '2026-12-25T10:00:00Z',
          rate_limit_5h: 0,
          rate_limit_1d: 0,
          rate_limit_7d: 0,
          usage_5h: 0,
          usage_1d: 0,
          usage_7d: 0,
          window_5h_start: null,
          window_1d_start: null,
          window_7d_start: null,
          reset_5h_at: null,
          reset_1d_at: null,
          reset_7d_at: null
        }
      ],
      total: 1,
      pages: 1
    })
    getUsageMock.mockResolvedValue({ stats: {} })
    getPublicSettingsMock.mockResolvedValue({})
    createMock.mockResolvedValue({ id: 2 })
    updateMock.mockResolvedValue({ id: 1 })
  })

  it('列表展示关联号池列和已绑定号池标签，不再显示选择分组', async () => {
    const { wrapper } = await mountKeysView()
    try {
      expect(wrapper.get('[data-testid="table-cols"]').text()).toContain('关联号池')
      expect(wrapper.get('[data-testid="table-cols"]').text()).not.toContain('分组')
      expect(wrapper.text()).toContain('Claude 订阅')
      expect(wrapper.text()).toContain('OpenAI API')
      expect(wrapper.text()).not.toContain('选择分组')
    } finally {
      wrapper.unmount()
    }
  })

  it('创建密钥时支持多选具体账号种类并提交 pool_scopes', async () => {
    const { wrapper } = await mountKeysView()
    try {
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      const dialog = wrapper.get('[data-testid="key-dialog"]')
      expect(dialog.text()).toContain('关联号池')
      expect(dialog.text()).toContain('订阅账号池')
      expect(dialog.text()).toContain('官方 API Key 池')
      expect(dialog.text()).not.toContain('选择分组')

      await dialog.get('[data-tour="key-form-name"]').setValue('双池 Key')
      await dialog.get('[data-testid="pool-option-openai:api"]').trigger('click')
      await dialog.get('[data-testid="pool-option-anthropic:subscription"]').trigger('click')
      await dialog.get('#key-form').trigger('submit')
      await flushPromises()

      expect(createMock).toHaveBeenCalledWith(
        '双池 Key',
        null,
        undefined,
        [],
        [],
        0,
        undefined,
        { rate_limit_5h: 0, rate_limit_1d: 0, rate_limit_7d: 0 },
        ['anthropic:subscription', 'openai:api']
      )
    } finally {
      wrapper.unmount()
    }
  })

  it('通过 ?pool=anthropic:subscription 进入时自动预选对应号池', async () => {
    const { wrapper } = await mountKeysView('/keys?pool=anthropic:subscription')
    try {
      const dialog = wrapper.get('[data-testid="key-dialog"]')
      expect(dialog.get('[data-testid="pool-option-anthropic:subscription"]').attributes('aria-pressed')).toBe('true')
      expect(dialog.get('[data-testid="pool-option-openai:subscription"]').attributes('aria-pressed')).toBe('false')
    } finally {
      wrapper.unmount()
    }
  })
})
