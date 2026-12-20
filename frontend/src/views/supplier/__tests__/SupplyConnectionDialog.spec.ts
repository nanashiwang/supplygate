import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18n, { loadLocaleMessages } from '@/i18n'
import { supplierAPI } from '@/api/supplier'
import SupplyConnectionDialog from '../components/SupplyConnectionDialog.vue'

vi.mock('@/api/supplier', () => ({
  supplierAPI: {
    endpoints: vi.fn(),
    listModels: vi.fn(),
    testAccount: vi.fn(),
    createAccount: vi.fn()
  }
}))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: { template: '<div><slot /><slot name="footer" /></div>' }
}))

const official = 'https://api.openai.com/v1'
const custom = 'https://example.test/v1'
const mockKey = 'local-fixture-key'

async function show(secure = true) {
  vi.stubGlobal('isSecureContext', secure)
  const wrapper = mount(SupplyConnectionDialog, {
    props: { account: null, initialPlatform: 'openai' },
    global: { plugins: [i18n], stubs: { PlatformIcon: true } }
  })
  await flushPromises()
  return wrapper
}

async function fillQuote() {
  const wrapper = await show()
  await wrapper.get('input[maxlength="80"]').setValue('示例资源')
  await wrapper.get('input[type=password]').setValue(mockKey)
  await wrapper.get('form').trigger('submit')
  await wrapper.get('#supply-model').setValue('gpt-4.1-mini')
  await wrapper.get('#supply-model').trigger('keydown.enter')
  const prices = wrapper.findAll('.quote-grid input')
  await prices[0].setValue('0.7')
  await prices[1].setValue('2.3')
  return wrapper
}

describe('供给授权', () => {
  beforeEach(async () => {
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
    vi.clearAllMocks()
    vi.mocked(supplierAPI.endpoints).mockResolvedValue([
      { platform: 'openai', base_url: official, official: true },
      { platform: 'openai', base_url: custom, official: false }
    ])
    vi.mocked(supplierAPI.listModels).mockResolvedValue([])
  })
  afterEach(() => { vi.unstubAllGlobals() })

  it('不会在不安全的页面接受密钥或发起测试', async () => {
    const wrapper = await show(false)
    expect(wrapper.get('input[type=password]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('HTTPS')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.find('#supply-model').exists()).toBe(false)
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('服务账号只能选官方地址，切换类型和地址会清空旧密钥', async () => {
    const wrapper = await show()
    const secret = wrapper.get<HTMLInputElement>('input[type=password]')
    const destination = wrapper.findAll('select')[1]
    expect(destination.text()).not.toContain(custom)
    await secret.setValue(mockKey)
    await wrapper.findAll('.choice')[1].trigger('click')
    expect(secret.element.value).toBe('')
    expect(destination.text()).toContain(custom)
    await secret.setValue(mockKey)
    await destination.setValue(custom)
    expect(secret.element.value).toBe('')
    wrapper.unmount()
  })

  it('确认授权后才测试并提交指定模型与报价', async () => {
    const wrapper = await fillQuote()
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
    await wrapper.get('input[type=checkbox]').setValue(true)
    vi.mocked(supplierAPI.testAccount).mockResolvedValue({
      test_token: 'tested', expires_at: '', tested_at: '', models: ['gpt-4.1-mini']
    })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.testAccount).toHaveBeenCalledTimes(1)
    expect(supplierAPI.createAccount).toHaveBeenCalledWith(expect.objectContaining({
      connection_kind: 'service_account', authorized: true, test_token: 'tested',
      credentials: { api_key: mockKey, base_url: official },
      supported_models: ['gpt-4.1-mini'],
      settlement_pricing: [expect.objectContaining({ input_price: 0.7 / 1e6, output_price: 2.3 / 1e6 })]
    }))
    expect(wrapper.emitted('submitted')).toEqual([['openai']])
    wrapper.unmount()
  })

  it('不接受已过期的授权，测试失败后不会落库或显示密钥', async () => {
    const wrapper = await fillQuote()
    await wrapper.get('input[type=checkbox]').setValue(true)
    const expiry = wrapper.get('input[type=datetime-local]')
    await expiry.setValue('2001-01-01T00:00')
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
    await expiry.setValue('')
    vi.mocked(supplierAPI.testAccount).mockRejectedValueOnce(new Error(mockKey))
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).not.toContain(mockKey)
    expect(supplierAPI.createAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
