import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18n, { loadLocaleMessages } from '@/i18n'
import { supplierAPI } from '@/api/supplier'
import SupplyConnectionDialog from '../components/SupplyConnectionDialog.vue'

vi.mock('@/api/supplier', () => ({
  supplierAPI: {
    endpoints: vi.fn(),
    geminiOAuthCapabilities: vi.fn(),
    generateOpenAIAuthUrl: vi.fn(),
    exchangeOpenAICode: vi.fn(),
    generateClaudeAuthUrl: vi.fn(),
    exchangeClaudeCode: vi.fn(),
    generateGeminiAuthUrl: vi.fn(),
    exchangeGeminiCode: vi.fn(),
    testAccountUpdate: vi.fn(),
    updateAccount: vi.fn(),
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

async function show(secure = true, initialPlatform: 'openai' | '' = 'openai') {
  vi.stubGlobal('isSecureContext', secure)
  const wrapper = mount(SupplyConnectionDialog, {
    props: { account: null, initialPlatform },
    global: { plugins: [i18n], stubs: { PlatformIcon: true } }
  })
  await flushPromises()
  return wrapper
}

async function fillAPIQuote() {
  const wrapper = await show()
  await wrapper.findAll('.choice')[1].trigger('click')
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

describe('供给授权（Sub2API 内置 OAuth + API 接入）', () => {
  beforeEach(async () => {
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
    vi.clearAllMocks()
    vi.mocked(supplierAPI.geminiOAuthCapabilities).mockResolvedValue({
      ai_studio_oauth_enabled: false,
      code_assist_oauth_enabled: false,
      required_redirect_uris: []
    })
    vi.mocked(supplierAPI.endpoints).mockResolvedValue([
      { platform: 'openai', base_url: official, official: true },
      { platform: 'openai', base_url: custom, official: false }
    ])
    vi.mocked(supplierAPI.listModels).mockResolvedValue(['gpt-5.2', 'gpt-4.1-mini'])
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('不会在不安全的页面接受密钥或发起 OAuth 授权', async () => {
    const wrapper = await show(false)
    expect(wrapper.text()).toContain('HTTPS')
    expect(wrapper.find('textarea').exists()).toBe(false)
    await wrapper.findAll('.choice')[1].trigger('click')
    expect(wrapper.get('input[type=password]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('HTTPS')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.find('#supply-model').exists()).toBe(false)
    expect(supplierAPI.testAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('默认打开内置 OAuth，OpenAI 与 Claude 免配置直接可用', async () => {
    const wrapper = await show(true, '')
    expect(wrapper.get('[data-provider="openai"]').text()).toContain('免配置可用')
    expect(wrapper.get('[data-provider="anthropic"]').text()).toContain('免配置可用')
    expect(wrapper.get('[data-provider="gemini"]').text()).toContain('需配置服务端密钥')
    expect(wrapper.text()).toContain('生成授权链接')
    wrapper.unmount()
  })

  it('OpenAI 内置 OAuth：生成链接 → 粘贴回调链接 → 换取令牌 → 测试并提交入池', async () => {
    vi.mocked(supplierAPI.generateOpenAIAuthUrl).mockResolvedValue({
      auth_url: 'https://auth.openai.com/oauth/authorize?client_id=app_EMoamEEZ73f0CkXaXp7hrann&state=state-123',
      session_id: 'sess-openai-1'
    })
    vi.mocked(supplierAPI.exchangeOpenAICode).mockResolvedValue({
      access_token: 'oa-access-token-value',
      refresh_token: 'oa-refresh-token-value',
      expires_at: 1900000000,
      email: 'alice@example.com',
      chatgpt_account_id: 'acct-1',
      plan_type: 'plus',
      privacy_mode: 'training_off'
    })
    vi.mocked(supplierAPI.testAccount).mockResolvedValue({
      test_token: 'tested-oauth-token',
      expires_at: '',
      tested_at: '',
      models: ['gpt-5.2']
    })
    vi.mocked(supplierAPI.createAccount).mockResolvedValue({ id: 9 } as any)

    const wrapper = await show()
    await wrapper.get('.oauth-panel button.btn-secondary').trigger('click')
    await flushPromises()
    expect(supplierAPI.generateOpenAIAuthUrl).toHaveBeenCalledTimes(1)
    expect(wrapper.get('a[target="_blank"]').attributes('href')).toContain('auth.openai.com')

    await wrapper.get('textarea').setValue('http://localhost:1455/auth/callback?code=code-abc&state=state-123')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(supplierAPI.exchangeOpenAICode).toHaveBeenCalledWith('sess-openai-1', 'code-abc', 'state-123')
    expect(wrapper.find('#supply-model').exists()).toBe(true)
    expect(wrapper.text()).toContain('alice@example.com')

    // 使用快捷模型芯片添加模型并填报价
    await wrapper.get('.suggest-chip').trigger('click')
    const prices = wrapper.findAll('.quote-grid input')
    await prices[0].setValue('1.5')
    await prices[1].setValue('6')
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(supplierAPI.testAccount).toHaveBeenCalledWith(expect.objectContaining({
      connection_kind: 'oauth',
      platform: 'openai',
      type: 'oauth',
      name: 'alice@example.com',
      authorized: true,
      credentials: expect.objectContaining({
        access_token: 'oa-access-token-value',
        refresh_token: 'oa-refresh-token-value',
        chatgpt_account_id: 'acct-1'
      }),
      extra: expect.objectContaining({
        email: 'alice@example.com',
        privacy_mode: 'training_off'
      }),
      supported_models: ['gpt-5.2']
    }))
    expect(supplierAPI.createAccount).toHaveBeenCalledWith(expect.objectContaining({
      connection_kind: 'oauth',
      type: 'oauth',
      test_token: 'tested-oauth-token'
    }))
    expect(wrapper.emitted('submitted')).toEqual([['openai']])
    wrapper.unmount()
  })

  it('Claude 内置 OAuth 支持 OAuth 与 Setup Token 两种模式并提交入池', async () => {
    vi.mocked(supplierAPI.generateClaudeAuthUrl).mockResolvedValue({
      auth_url: 'https://claude.ai/oauth/authorize?client_id=9d1c250a-e61b-44d9-88ed-5944d1962f5e',
      session_id: 'sess-claude-1'
    })
    vi.mocked(supplierAPI.exchangeClaudeCode).mockResolvedValue({
      access_token: 'claude-access-token-1234',
      refresh_token: 'claude-refresh-token-1234',
      expires_at: 1900000000,
      email_address: 'bob@example.com',
      org_uuid: 'org-1'
    })
    vi.mocked(supplierAPI.listModels).mockResolvedValue(['claude-sonnet-4-5'])
    vi.mocked(supplierAPI.testAccount).mockResolvedValue({
      test_token: 'tested-claude',
      expires_at: '',
      tested_at: '',
      models: ['claude-sonnet-4-5']
    })
    vi.mocked(supplierAPI.createAccount).mockResolvedValue({ id: 10 } as any)

    const wrapper = await show()
    await wrapper.get('[data-provider="anthropic"]').trigger('click')
    await wrapper.findAll('.mode-pill')[1].trigger('click')
    await wrapper.get('.oauth-panel button.btn-secondary').trigger('click')
    await flushPromises()
    expect(supplierAPI.generateClaudeAuthUrl).toHaveBeenCalledWith(true)

    await wrapper.get('textarea').setValue('authcode123#state456')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.exchangeClaudeCode).toHaveBeenCalledWith('sess-claude-1', 'authcode123#state456', true)

    await wrapper.get('.suggest-chip').trigger('click')
    const prices = wrapper.findAll('.quote-grid input')
    await prices[0].setValue('3')
    await prices[1].setValue('15')
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(supplierAPI.createAccount).toHaveBeenCalledWith(expect.objectContaining({
      connection_kind: 'oauth',
      platform: 'anthropic',
      type: 'setup-token',
      name: 'bob@example.com',
      test_token: 'tested-claude'
    }))
    expect(wrapper.emitted('submitted')).toEqual([['anthropic']])
    wrapper.unmount()
  })

  it('Gemini 服务端启用内置或自定义 OAuth 时可直接走内置流程', async () => {
    vi.mocked(supplierAPI.geminiOAuthCapabilities).mockResolvedValue({
      ai_studio_oauth_enabled: true,
      code_assist_oauth_enabled: true,
      required_redirect_uris: ['http://localhost:1455/auth/callback']
    })
    vi.mocked(supplierAPI.generateGeminiAuthUrl).mockResolvedValue({
      auth_url: 'https://accounts.google.com/o/oauth2/v2/auth?state=g-state',
      session_id: 'sess-gem-1',
      state: 'g-state'
    })
    vi.mocked(supplierAPI.exchangeGeminiCode).mockResolvedValue({
      access_token: 'gem-access-token-1234',
      refresh_token: 'gem-refresh-token-1234',
      project_id: 'my-gcp-proj',
      oauth_type: 'code_assist',
      expires_at: 1900000000
    })

    const wrapper = await show()
    await wrapper.get('[data-provider="gemini"]').trigger('click')
    expect(wrapper.get('[data-provider="gemini"]').text()).toContain('免配置可用')
    await wrapper.get('.oauth-panel button.btn-secondary').trigger('click')
    await flushPromises()
    expect(supplierAPI.generateGeminiAuthUrl).toHaveBeenCalledWith({ oauth_type: 'code_assist', project_id: undefined })

    await wrapper.get('textarea').setValue('raw-gemini-code')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.exchangeGeminiCode).toHaveBeenCalledWith({
      session_id: 'sess-gem-1',
      state: 'g-state',
      code: 'raw-gemini-code',
      oauth_type: 'code_assist'
    })
    expect(wrapper.find('#supply-model').exists()).toBe(true)
    wrapper.unmount()
  })

  it('API 可选择核准地址，切换到 OAuth 后清空密钥且不再显示密钥输入框', async () => {
    const wrapper = await show()
    await wrapper.findAll('.choice')[1].trigger('click')
    const secret = wrapper.get<HTMLInputElement>('input[type=password]')
    const destination = wrapper.findAll('select')[1]
    expect(destination.text()).toContain(custom)
    await secret.setValue(mockKey)
    await destination.setValue(custom)
    expect(secret.element.value).toBe('')
    await secret.setValue(mockKey)
    await wrapper.findAll('.choice')[0].trigger('click')
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    await wrapper.findAll('.choice')[1].trigger('click')
    expect(wrapper.get<HTMLInputElement>('input[type=password]').element.value).toBe('')
    wrapper.unmount()
  })

  it('API 接入确认授权后才测试并提交指定模型与报价', async () => {
    const wrapper = await fillAPIQuote()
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
    const wrapper = await fillAPIQuote()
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
