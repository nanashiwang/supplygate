import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18n, { loadLocaleMessages } from '@/i18n'
import { supplierAPI } from '@/api/supplier'
import { beginSupplyOAuth, takeSupplyOAuthReturn } from '@/utils/supplyOAuth'
import SupplyConnectionDialog from '../components/SupplyConnectionDialog.vue'

vi.mock('@/api/supplier', () => ({
  supplierAPI: {
    endpoints: vi.fn(),
    defaultPricing: vi.fn().mockResolvedValue([]),
    oauthProviders: vi.fn(),
    startPersonalOAuth: vi.fn(),
    completePersonalOAuth: vi.fn(),
    cancelPersonalOAuth: vi.fn().mockResolvedValue(undefined),
    testAccountUpdate: vi.fn(),
    updateAccount: vi.fn(),
    listModels: vi.fn(),
    testAccount: vi.fn(),
    createAccount: vi.fn()
  }
}))
vi.mock('@/utils/supplyOAuth', () => ({
  beginSupplyOAuth: vi.fn(),
  takeSupplyOAuthReturn: vi.fn(),
  supplyCallbackURL: (platform = 'gemini') => 'https://pool.test/supplier/oauth/callback' + (platform === 'gemini' ? '' : '/' + platform)
}))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: { template: '<div><slot /><slot name="footer" /></div>' }
}))

const official = 'https://api.openai.com/v1'
const custom = 'https://example.test/v1'
const mockKey = 'local-fixture-key'

async function show(secure = true, initialPlatform: 'openai' | '' = 'openai') {
  vi.stubGlobal('isSecureContext', secure)
  const wrapper = mount(SupplyConnectionDialog, {
    props: { account: null, initialPlatform },
    global: { plugins: [i18n], stubs: { PlatformIcon: true } }
  })
  await flushPromises()
  return wrapper
}

async function fillAPI() {
  const wrapper = await show()
  await wrapper.findAll('.choice')[1].trigger('click')
  expect(wrapper.find('input[type=number]').exists()).toBe(false)
  await wrapper.get('input[maxlength="80"]').setValue('示例资源')
  await wrapper.get('input[type=password]').setValue(mockKey)
  await wrapper.get('form').trigger('submit')
  await wrapper.get('#supply-model').setValue('gpt-4.1-mini')
  await wrapper.get('#supply-model').trigger('keydown.enter')
  expect(wrapper.find('.quote-grid').exists()).toBe(false)
  return wrapper
}

describe('供给授权', () => {
  beforeEach(async () => {
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
    vi.clearAllMocks()
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([
      { platform: 'gemini', mode: 'identity', redirect_uri: 'https://pool.test/supplier/oauth/callback' }
    ])
    vi.mocked(supplierAPI.endpoints).mockResolvedValue([
      { platform: 'openai', base_url: official, official: true },
      { platform: 'openai', base_url: custom, official: false }
    ])
    vi.mocked(supplierAPI.listModels).mockResolvedValue([])
  })
  afterEach(() => { vi.unstubAllGlobals() })

  it('不会在不安全的页面接受密钥或发起测试', async () => {
    const wrapper = await show(false)
    expect(wrapper.find('input[type=checkbox]').exists()).toBe(false)
    expect(wrapper.text()).toContain('HTTPS')
    await wrapper.findAll('.choice')[1].trigger('click')
    expect(wrapper.get('input[type=password]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('HTTPS')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.find('#supply-model').exists()).toBe(false)
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('API 可选择核准地址，切换到 OAuth 后清空密钥且不再显示密钥输入框', async () => {
    const wrapper = await show()
    await wrapper.findAll('.choice')[1].trigger('click')
    const secret = wrapper.get<HTMLInputElement>('input[type=password]')
    expect(wrapper.get('[role=radiogroup]').text()).toContain('自带 IP')
    const destination = wrapper.findAll('select')[1]
    expect(destination.text()).toContain(custom)
    await secret.setValue(mockKey)
    await destination.setValue(custom)
    expect(secret.element.value).toBe('')
    await secret.setValue(mockKey)
    await wrapper.findAll('.choice')[0].trigger('click')
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    expect(wrapper.find('[role=radiogroup]').exists()).toBe(false)
    await wrapper.get('[data-provider="gemini"]').trigger('click')
    expect(wrapper.text()).toContain('使用 Google 继续')
    await wrapper.get('input[type=checkbox]').setValue(true)
    vi.mocked(supplierAPI.startPersonalOAuth).mockResolvedValue({ authorization_url: 'test', state: 'sample', session_id: 'tab' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(beginSupplyOAuth).toHaveBeenCalledWith(expect.anything(), 'gemini')
    expect(JSON.stringify(vi.mocked(beginSupplyOAuth).mock.calls)).not.toContain(mockKey)
    await wrapper.get('[data-provider="openai"]').trigger('click')
    await wrapper.findAll('.choice')[1].trigger('click')
    expect(wrapper.get<HTMLInputElement>('input[type=password]').element.value).toBe('')
    wrapper.unmount()
  })

  it('工作台默认优先使用可用的 OAuth，未配置时保留授权入口', async () => {
    const enabled = await show(true, '')
    expect(enabled.find('input[type=password]').exists()).toBe(false)
    expect(enabled.text()).toContain('使用 Google 继续')
    enabled.unmount()
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([])
    const disabled = await show(true, '')
    expect(disabled.find('input[type=password]').exists()).toBe(false)
    expect(disabled.text()).toContain('本站暂未启用 OAuth')
    disabled.unmount()
  })

  it('未配置客户端时标明未启用，不会跳转或提交密钥', async () => {
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([])
    const wrapper = await show()
    await wrapper.findAll('.choice')[0].trigger('click')
    for (const [id, label] of [['openai', 'OpenAI'], ['anthropic', 'Claude'], ['gemini', 'Gemini']]) {
      await wrapper.get('[data-provider="' + id + '"]').trigger('click')
      expect(wrapper.text()).toContain('尚未启用 ' + label + ' OAuth')
    }
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.startPersonalOAuth).not.toHaveBeenCalled()
    await wrapper.findAll('.choice')[1].trigger('click')
    expect(wrapper.find('input[type=password]').exists()).toBe(true)
    wrapper.unmount()
  })

  const webApps = [
    { platform: 'openai', issuer: 'https://auth.openai.com', label: '使用 ChatGPT 继续', suffix: '/openai' },
    { platform: 'anthropic', issuer: 'https://identity.anthropic.com/users', label: '使用 Claude 继续', suffix: '/anthropic' },
    { platform: 'gemini', issuer: undefined, label: '使用 Google 继续', suffix: '' }
  ] as const

  it('重新验证锁定已绑定的平台和连接，禁止切换接入方式', async () => {
    vi.stubGlobal('isSecureContext', true)
    vi.mocked(supplierAPI.startPersonalOAuth).mockResolvedValue({ authorization_url: 'test', state: 'sample', session_id: 'tab' })
    const wrapper = mount(SupplyConnectionDialog, {
      props: { account: null, initialPlatform: '', requestedProvider: 'gemini', reverifyId: 42 },
      global: { plugins: [i18n], stubs: { PlatformIcon: true } }
    })
    await flushPromises()
    expect(wrapper.find('.choice').exists()).toBe(false)
    expect(wrapper.get('[data-provider="openai"]').attributes('disabled')).toBeDefined()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.startPersonalOAuth).toHaveBeenCalledWith('gemini', 42)
    wrapper.unmount()
  })

  it.each(webApps)('绑定 $platform 只需本人确认，切换平台后必须重新同意', async ({ platform, suffix, label }) => {
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([{
      platform, mode: 'identity', redirect_uri: 'https://pool.test/supplier/oauth/callback' + suffix
    }])
    vi.mocked(supplierAPI.startPersonalOAuth).mockResolvedValue({ authorization_url: 'test', state: 'sample', session_id: 'tab' })
    const wrapper = await show(true, '')
    expect(wrapper.text()).toContain(label)
    expect(wrapper.text()).toContain('不进入共享池')
    expect(wrapper.findAll('input')).toHaveLength(1)
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.startPersonalOAuth).not.toHaveBeenCalled()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('[data-provider="' + (platform === 'openai' ? 'gemini' : 'openai') + '"]').trigger('click')
    await wrapper.get('[data-provider="' + platform + '"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('input[type=checkbox]').element.checked).toBe(false)
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.startPersonalOAuth).toHaveBeenCalledWith(platform)
    expect(beginSupplyOAuth).toHaveBeenCalledWith(expect.anything(), platform)
    expect(supplierAPI.listModels).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each(webApps)('$platform 返回后仅连接个人身份，不进入报价、项目提交与共享调度', async ({ platform, suffix, issuer }) => {
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([{
      platform, mode: 'identity', redirect_uri: 'https://pool.test/supplier/oauth/callback' + suffix
    }])
    const callback = { status: 'complete' as const, platform, session: 'tab', state: 'check', code: 'once', issuer }
    vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce(callback)
    vi.mocked(supplierAPI.completePersonalOAuth).mockResolvedValue({
      id: 2, user_id: 3, platform, mode: 'identity', status: 'identity', created_at: '', requests: 0, input_tokens: 0, output_tokens: 0
    })
    const wrapper = await show()
    expect(supplierAPI.completePersonalOAuth).toHaveBeenCalledWith(platform, 'tab', 'check', 'once', issuer)
    expect(callback.code).toBe('')
    expect(callback.session).toBe('')
    expect(wrapper.emitted('linked')).toHaveLength(1)
    expect(supplierAPI.createAccount).not.toHaveBeenCalled()
    expect(wrapper.emitted('submitted')).toBeUndefined()
    expect(supplierAPI.listModels).not.toHaveBeenCalled()
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
    expect(supplierAPI.updateAccount).not.toHaveBeenCalled()
    expect(supplierAPI.createAccount).not.toHaveBeenCalled()
    expect(wrapper.find('#supply-model').exists()).toBe(false)
    wrapper.unmount()
  })

  it('取消或无效的授权不会发起交换、提交资源或自动切换到密钥输入', async () => {
    for (const callback of [{ status: 'cancelled', platform: 'gemini', session: 'tab', state: 'state' }, { status: 'invalid' }] as const) {
      vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce(callback)
      const wrapper = await show()
      expect(wrapper.get('[role=alert]').text()).toContain(callback.status === 'invalid' ? '已失效' : '取消授权')
      expect(supplierAPI.cancelPersonalOAuth).toHaveBeenCalledWith('gemini', 'tab', 'state')
      expect(supplierAPI.cancelPersonalOAuth).toHaveBeenCalledTimes(1)
      expect(supplierAPI.completePersonalOAuth).not.toHaveBeenCalled()
      expect(supplierAPI.createAccount).not.toHaveBeenCalled()
      expect(wrapper.find('input[type=password]').exists()).toBe(false)
      wrapper.unmount()
    }
  })

  it('回调站点不符或交换失败时不会显示服务商返回的敏感内容', async () => {
    const callback = { status: 'complete' as const, platform: 'gemini' as const, session: 'tab', state: 'check', code: 'once' }
    vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce({ ...callback })
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValueOnce([{
      platform: 'gemini', mode: 'identity', redirect_uri: 'https://other.test/supplier/oauth/callback'
    }])
    const wrong = await show()
    expect(supplierAPI.completePersonalOAuth).not.toHaveBeenCalled()
    expect(wrong.emitted('linked')).toBeUndefined()
    wrong.unmount()
    vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce({ ...callback })
    vi.mocked(supplierAPI.completePersonalOAuth).mockRejectedValueOnce(new Error('private-message'))
    const failed = await show()
    expect(failed.get('[role=alert]').text()).not.toContain('private-message')
    expect(failed.emitted('linked')).toBeUndefined()
    failed.unmount()
  })

  it('确认授权后才测试并提交指定模型，不上传个人报价', async () => {
    const wrapper = await fillAPI()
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
      connection_kind: 'api', authorized: true, test_token: 'tested',
      credentials: { api_key: mockKey, base_url: official },
      supported_models: ['gpt-4.1-mini'],
    }))
    expect(vi.mocked(supplierAPI.createAccount).mock.calls[0][0]).not.toHaveProperty('settlement_pricing')
    expect(vi.mocked(supplierAPI.createAccount).mock.calls[0][0]).not.toHaveProperty('concurrency')
    expect(vi.mocked(supplierAPI.testAccount).mock.calls[0][0]).not.toHaveProperty('concurrency')
    expect(wrapper.emitted('submitted')).toEqual([['openai']])
    wrapper.unmount()
  })

  it('同一资源续期须指定新的截止时间，保留管理端状态', async () => {
    vi.stubGlobal('isSecureContext', true)
    const account = {
      id: 12, type: 'apikey', platform: 'openai', name: 'Example', concurrency: 1, approval_status: 'approved',
      supported_models: ['gpt-5'], expires_at: 1700000000, schedulable: false
    } as import('@/types').Account
    const wrapper = mount(SupplyConnectionDialog, {
      props: { account },
      global: { plugins: [i18n], stubs: { PlatformIcon: true } }
    })
    await flushPromises()
    await wrapper.get('input[type=password]').setValue(mockKey)
    await wrapper.get('form').trigger('submit')
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.testAccountUpdate).not.toHaveBeenCalled()
    await wrapper.get('input[type=datetime-local]').setValue('2099-06-01T00:00')
    vi.mocked(supplierAPI.testAccountUpdate).mockResolvedValue({ test_token: 'test-receipt', expires_at: '', tested_at: '', models: ['gpt-5'] })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.updateAccount).toHaveBeenCalledWith(12, expect.objectContaining({ expires_at: Date.parse('2099-06-01T00:00') / 1000 }))
    expect(vi.mocked(supplierAPI.updateAccount).mock.calls[0][1]).not.toHaveProperty('schedulable')
    expect(vi.mocked(supplierAPI.testAccountUpdate).mock.calls[0][1]).not.toHaveProperty('concurrency')
    expect(vi.mocked(supplierAPI.updateAccount).mock.calls[0][1]).not.toHaveProperty('concurrency')
    wrapper.unmount()
  })

  it('不接受已过期的授权，测试失败后不会落库或显示密钥', async () => {
    const wrapper = await fillAPI()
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
