import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18n, { loadLocaleMessages } from '@/i18n'
import { supplierAPI } from '@/api/supplier'
import { beginSupplyOAuth, takeSupplyOAuthReturn } from '@/utils/supplyOAuth'
import SupplyConnectionDialog from '../components/SupplyConnectionDialog.vue'

vi.mock('@/api/supplier', () => ({
  supplierAPI: {
    endpoints: vi.fn(),
    oauthProviders: vi.fn(),
    startOAuth: vi.fn(),
    startPersonalOAuth: vi.fn(),
    completePersonalOAuth: vi.fn(),
    completeOAuth: vi.fn(),
    cancelOAuth: vi.fn(),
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
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([
      { platform: 'gemini', redirect_uri: 'https://pool.test/supplier/oauth/callback' }
    ])
    vi.mocked(supplierAPI.cancelOAuth).mockResolvedValue()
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

  it('API 可选择核准地址，切换到 OAuth 后清空密钥且不再显示密钥输入框', async () => {
    const wrapper = await show()
    const secret = wrapper.get<HTMLInputElement>('input[type=password]')
    const destination = wrapper.findAll('select')[1]
    expect(destination.text()).toContain(custom)
    await secret.setValue(mockKey)
    await destination.setValue(custom)
    expect(secret.element.value).toBe('')
    await secret.setValue(mockKey)
    await wrapper.findAll('.choice')[0].trigger('click')
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    expect(wrapper.text()).toContain('前往 Google 授权')
    await wrapper.findAll('.choice')[1].trigger('click')
    expect(wrapper.get<HTMLInputElement>('input[type=password]').element.value).toBe('')
    wrapper.unmount()
  })

  it('工作台默认优先使用可用的 OAuth，未配置时使用 API 接入', async () => {
    const enabled = await show(true, '')
    expect(enabled.find('input[type=password]').exists()).toBe(false)
    expect(enabled.text()).toContain('前往 Google 授权')
    enabled.unmount()
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([])
    const disabled = await show(true, '')
    expect(disabled.find('input[type=password]').exists()).toBe(true)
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
    expect(supplierAPI.startOAuth).not.toHaveBeenCalled()
    expect(supplierAPI.startPersonalOAuth).not.toHaveBeenCalled()
    await wrapper.findAll('button').find(x => x.text() === '切换到 API 接入')!.trigger('click')
    expect(wrapper.find('input[type=password]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('确认计费项目和授权用途后才跳转，不传递原 API 密钥', async () => {
    const wrapper = await show()
    await wrapper.get('input[type=password]').setValue(mockKey)
    await wrapper.findAll('.choice')[0].trigger('click')
    await wrapper.get('input[maxlength="80"]').setValue('测试项目')
    await wrapper.get('input[maxlength="30"]').setValue('example-123')
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.startOAuth).not.toHaveBeenCalled()
    vi.mocked(supplierAPI.startOAuth).mockResolvedValue({ authorization_url: 'test', state: 'sample' })
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.startOAuth).toHaveBeenCalledWith('example-123')
    expect(beginSupplyOAuth).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ project: 'example-123', name: '测试项目' }))
    expect(JSON.stringify(vi.mocked(beginSupplyOAuth).mock.calls)).not.toContain(mockKey)
    wrapper.unmount()
  })

  const draft = { project: 'example-123', name: '测试项目', concurrency: 2, rows: [], expiry: '' }
  const grant = { grant_id: 'opaque', project_id: draft.project, expires_at: new Date(Date.now() + 600000).toISOString() }

  it.each(['openai', 'anthropic'] as const)('在 %s 授权前明确确认，不收集 API Key 或 Google 项目', async platform => {
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([{
      platform, redirect_uri: 'https://pool.test/supplier/oauth/callback/' + platform,
      mode: platform === 'openai' ? 'identity' : 'organization'
    }])
    vi.mocked(supplierAPI.startPersonalOAuth).mockResolvedValue({ authorization_url: 'https://provider.test', state: 'sample' })
    const wrapper = await show(true, '')
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    expect(wrapper.find('input[maxlength="30"]').exists()).toBe(false)
    expect(wrapper.text()).toContain(platform === 'openai' ? '仅验证身份' : '组织计费')
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.startPersonalOAuth).not.toHaveBeenCalled()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.startPersonalOAuth).toHaveBeenCalledWith(platform)
    expect(beginSupplyOAuth).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ platform, project: '', rows: [] }))
    wrapper.unmount()
  })

  it('Claude 个人身份验证不会要求用户授权组织账单', async () => {
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([{
      platform: 'anthropic', mode: 'identity', redirect_uri: 'https://pool.test/supplier/oauth/callback/anthropic'
    }])
    const wrapper = await show(true, '')
    expect(wrapper.text()).toContain('使用 Claude 继续')
    expect(wrapper.text()).toContain('在 Claude 确认身份')
    expect(wrapper.text()).not.toContain('连接 Claude 组织')
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('个人授权返回后只创建私有连接，不进入供给报价与公共调度', async () => {
    const platform = 'openai'
    vi.mocked(supplierAPI.oauthProviders).mockResolvedValue([{
      platform, mode: 'plan', redirect_uri: 'https://pool.test/supplier/oauth/callback/openai'
    }])
    vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce({
      status: 'complete', draft: { ...draft, platform, project: '' }, code: 'once', state: 'check', issuer: 'https://auth.openai.com'
    })
    vi.mocked(supplierAPI.completePersonalOAuth).mockResolvedValue({
      id: 3, user_id: 5, platform, mode: 'identity', status: 'identity', created_at: '', requests: 0, input_tokens: 0, output_tokens: 0
    })
    const wrapper = await show()
    expect(supplierAPI.completePersonalOAuth).toHaveBeenCalledWith(platform, 'check', 'once', 'https://auth.openai.com')
    expect(wrapper.emitted('linked')).toHaveLength(1)
    expect(supplierAPI.listModels).not.toHaveBeenCalled()
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
    expect(supplierAPI.createAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('拒绝授权后恢复表单，不触发兑换或验证', async () => {
    vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce({ status: 'cancelled', draft })
    const wrapper = await show()
    expect(wrapper.text()).toContain('已取消授权')
    expect(wrapper.get<HTMLInputElement>('input[maxlength="80"]').element.value).toBe(draft.name)
    expect(supplierAPI.completeOAuth).not.toHaveBeenCalled()
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('授权回调后只提交短时授权引用，保留退回的资源编号', async () => {
    vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce({
      status: 'complete', draft: { ...draft, accountId: 28 }, code: 'provider-code', state: 'bound-state'
    })
    vi.mocked(supplierAPI.completeOAuth).mockResolvedValue(grant)
    vi.mocked(supplierAPI.testAccountUpdate).mockResolvedValue({ test_token: 'receipt', expires_at: '', tested_at: '', models: ['gemini-flash'] })
    const wrapper = await show()
    expect(supplierAPI.completeOAuth).toHaveBeenCalledWith('bound-state', 'provider-code')
    expect(supplierAPI.listModels).toHaveBeenCalledWith('gemini', 'oauth')
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    await wrapper.get('#supply-model').setValue('gemini-flash')
    await wrapper.get('#supply-model').trigger('keydown.enter')
    await wrapper.findAll('.quote-grid input')[0].setValue('0.7')
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.updateAccount).toHaveBeenCalledWith(28, expect.objectContaining({
      type: 'oauth', connection_kind: 'oauth', oauth_grant_id: 'opaque',
      platform: 'gemini', concurrency: 2, name: draft.name, test_token: 'receipt'
    }))
    expect(vi.mocked(supplierAPI.updateAccount).mock.calls[0][1]).not.toHaveProperty('credentials')
    expect(supplierAPI.createAccount).not.toHaveBeenCalled()
    expect(supplierAPI.cancelOAuth).not.toHaveBeenCalled()
    expect(wrapper.emitted('submitted')).toEqual([['gemini']])
    wrapper.unmount()
  })

  it('取消未提交授权会清除临时授权记录', async () => {
    vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce({ status: 'complete', draft, code: 'code', state: 'state' })
    vi.mocked(supplierAPI.completeOAuth).mockResolvedValue(grant)
    const wrapper = await show()
    wrapper.unmount()
    expect(supplierAPI.cancelOAuth).toHaveBeenCalledWith('opaque')
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
  })

  it('已失效的授权返回第一步，用户可重新发起', async () => {
    vi.mocked(takeSupplyOAuthReturn).mockReturnValueOnce({ status: 'complete', draft, code: 'code', state: 'state' })
    vi.mocked(supplierAPI.completeOAuth).mockResolvedValue({ ...grant, expires_at: '2000-01-01T00:00:00Z' })
    const wrapper = await show()
    expect(wrapper.text()).toContain('授权已失效')
    expect(wrapper.text()).toContain('前往 Google 授权')
    expect(wrapper.find('#supply-model').exists()).toBe(false)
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
      connection_kind: 'api', authorized: true, test_token: 'tested',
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
