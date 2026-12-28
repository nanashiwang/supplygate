import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh'
import { useWorkloadStore } from '@/stores/workload'
import type { SupplyMarket } from '@/api/supplyCatalog'
import { buildCsvContent, escapeCsvCell } from '@/utils/csvExport'
import SupplySubmitView from '../SupplySubmitView.vue'
import MarketView from '../MarketView.vue'
import UsageView from '../UsageView.vue'

const mocks = vi.hoisted(() => ({
  market: vi.fn(),
  startProject: vi.fn(),
  startAntigravity: vi.fn(),
  startAntigravityOAuth: vi.fn(),
  completeAntigravityOAuth: vi.fn(),
  startGemini: vi.fn(),
  completeGemini: vi.fn(),
  completeProject: vi.fn(),
  cancelProject: vi.fn(),
  testAccount: vi.fn(),
  createAccount: vi.fn(),
  testProxy: vi.fn(),
  billBreakdown: vi.fn(),
  dashboardRecent: vi.fn(),
  listAccounts: vi.fn(),
  accountsSummary: vi.fn(),
  defaultPricing: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn(),
  beginProjectOAuth: vi.fn(),
  takeProjectReturn: vi.fn(() => undefined),
  hasSupplyOAuthReturn: vi.fn(() => false),
  downloadCsv: vi.fn()
}))

vi.mock('@/api/supplyCatalog', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/supplyCatalog')>()
  return {
    ...actual,
    supplyCatalogAPI: {
      market: mocks.market,
      startProject: mocks.startProject,
      startAntigravity: mocks.startAntigravity,
      startAntigravityOAuth: mocks.startAntigravityOAuth,
      completeAntigravityOAuth: mocks.completeAntigravityOAuth,
      startGemini: mocks.startGemini,
      completeGemini: mocks.completeGemini,
      completeProject: mocks.completeProject,
      cancelProject: mocks.cancelProject
    }
  }
})

vi.mock('@/api/supplier', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/supplier')>()
  return {
    ...actual,
    supplierAPI: {
      ...actual.supplierAPI,
      testAccount: mocks.testAccount,
      createAccount: mocks.createAccount,
      testProxy: mocks.testProxy,
      billBreakdown: mocks.billBreakdown,
      dashboardRecent: mocks.dashboardRecent,
      listAccounts: mocks.listAccounts,
      accountsSummary: mocks.accountsSummary,
      defaultPricing: mocks.defaultPricing
    }
  }
})

vi.mock('@/utils/supplyOAuth', () => ({
  beginProjectOAuth: mocks.beginProjectOAuth,
  takeProjectReturn: mocks.takeProjectReturn,
  hasSupplyOAuthReturn: mocks.hasSupplyOAuthReturn
}))

vi.mock('@/utils/csvExport', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/utils/csvExport')>()
  return {
    ...actual,
    downloadCsv: mocks.downloadCsv
  }
})

vi.mock('@/stores', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/stores')>()
  return {
    ...actual,
    useAppStore: () => ({
      showSuccess: mocks.showSuccess,
      showError: mocks.showError
    })
  }
})

const sampleMarket: SupplyMarket = {
  revision: 9,
  configured: true,
  offers: [
    {
      mode: 'api',
      channel: 'OpenAI-小额',
      platform: 'openai',
      model: 'gpt-5',
      auth: 'key',
      base_url: 'https://api.openai.com/v1',
      discount: 0.72,
      enabled: true,
      condition: '支持官方标准速率',
      base: { input: 2.5, output: 10, cache_read: 0.25, cache_write: 0 }
    },
    {
      mode: 'api',
      channel: 'OpenAI-小额',
      platform: 'openai',
      model: 'gpt-5-mini',
      auth: 'key',
      base_url: 'https://api.openai.com/v1',
      discount: 0.68,
      enabled: true,
      base: { input: 0.25, output: 2, cache_read: 0.025, cache_write: 0 }
    },
    {
      mode: 'api',
      channel: 'Anthropic-官方',
      platform: 'anthropic',
      model: 'claude-sonnet-4-6',
      auth: 'key',
      base_url: 'https://api.anthropic.com',
      discount: 0.8,
      enabled: true,
      base: { input: 3, output: 15, cache_read: 0.3, cache_write: 3.75 }
    },
    {
      mode: 'subscription',
      channel: 'Gemini-Project',
      platform: 'gemini',
      model: 'gemini-2.5-pro',
      auth: 'project',
      base_url: 'https://generativelanguage.googleapis.com',
      discount: 0.45,
      enabled: true,
      base: { input: 1.25, output: 10, cache_read: 0.31, cache_write: 0 }
    }
  ]
}

async function createTestEnv(initialPath: string) {
  const pinia = createPinia()
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/supplier/supply', component: { template: '<div />' } },
      { path: '/supplier/tasks', component: { template: '<div />' } },
      { path: '/supplier/accounts', component: { template: '<div />' } },
      { path: '/supplier/usage', component: { template: '<div />' } },
      { path: '/supplier/dashboard', component: { template: '<div />' } },
      { path: '/supplier/settlements', component: { template: '<div />' } },
      { path: '/tickets', component: { template: '<div />' } },
      { path: '/:pathMatch(.*)*', component: { template: '<div />' } }
    ]
  })
  await router.push(initialPath)
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
  return { pinia, router, i18n }
}

describe('Supply module views', () => {
  beforeEach(() => {
    vi.stubGlobal('isSecureContext', true)
    vi.clearAllMocks()
    mocks.market.mockResolvedValue(sampleMarket)
    mocks.dashboardRecent.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 1 })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  async function subscriptionForm(channel: string) {
    const { pinia, router, i18n } = await createTestEnv('/supplier/supply?mode=subscription&channel=' + channel)
    const models = ['gemini-3.8-flash', 'gemini-4-argon', 'gemini-4-carbon', 'gemini-4-hydrogen', 'gemini-4-neon', 'gemini-helium']
    mocks.market.mockResolvedValueOnce({
      ...sampleMarket,
      offers: [...sampleMarket.offers, ...models.flatMap(model => [
        { ...sampleMarket.offers[3], channel: 'Antigravity', model, platform: 'antigravity', auth: 'refresh_token', discount: 0.29 },
        { ...sampleMarket.offers[3], channel: 'Gemini', model, auth: 'gemini_oauth', discount: 0.29 }
      ])]
    })
    const wrapper = mount(SupplySubmitView, {
      global: { plugins: [pinia, router, i18n], stubs: { AppLayout: { template: '<div><slot /></div>' } } }
    })
    await flushPromises()
    expect(wrapper.find('#supply-keys').exists()).toBe(false)
    expect(wrapper.text()).toContain('29%')
    expect(wrapper.findAll('input[type=checkbox]:not([required])')).toHaveLength(6)
    return wrapper
  }

  it('Google 授权后只检测指定模型，429 后保留授权并允许改测其他已选模型', async () => {
    const w = await subscriptionForm('Antigravity')
    const picker = w.get<HTMLSelectElement>('[data-antigravity-test-model]')
    expect(picker.element.value).toBe('gemini-4-carbon')
    expect(picker.findAll('option')).toHaveLength(6)
    await w.get('input[value="gemini-4-carbon"]').setValue(false)
    expect(picker.element.value).toBe('gemini-4-neon')
    expect(picker.text()).not.toContain('gemini-4-carbon')
    await picker.setValue('gemini-3.8-flash')
    mocks.startAntigravityOAuth.mockResolvedValueOnce({ authorization_url: 'https://accounts.google.com/auth', state: 'one' })
    mocks.completeAntigravityOAuth.mockResolvedValueOnce({ grant_id: 'ag-retry', email: 'demo@example.test' })
    await w.get('[data-antigravity-start]').trigger('click')
    await flushPromises()
    await w.get('[data-antigravity-code]').setValue('4/code')
    await w.get('[data-antigravity-complete]').trigger('click')
    await flushPromises()
    mocks.testAccount.mockRejectedValueOnce({ reason: 'SUPPLY_ANTIGRAVITY_RATE_LIMITED', message: 'private-response' })
    const consent = w.get<HTMLInputElement>('input[type=checkbox][required]')
    await consent.setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.testAccount).toHaveBeenCalledTimes(1)
    expect(mocks.createAccount).not.toHaveBeenCalled()
    expect(w.text()).toContain('gemini-3.8-flash 返回了 429')
    expect(w.text()).not.toContain('private-response')
    expect(w.text()).toContain('demo@example.test')
    await picker.setValue('gemini-4-neon')
    expect(consent.element.checked).toBe(false)
    await consent.setValue(true)
    mocks.testAccount.mockResolvedValueOnce({ test_token: 'retried' })
    mocks.createAccount.mockResolvedValueOnce({ id: 12 })
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.completeAntigravityOAuth).toHaveBeenCalledTimes(1)
    expect(mocks.testAccount.mock.calls[1][0]).toMatchObject({
      test_model: 'gemini-4-neon', oauth_grant_id: 'ag-retry', supported_models: mocks.testAccount.mock.calls[0][0].supported_models
    })
    expect(mocks.createAccount).toHaveBeenCalledTimes(1)
    expect(mocks.createAccount.mock.calls[0][0]).not.toHaveProperty('test_model')
    expect(mocks.createAccount.mock.calls[0][0]).toMatchObject({
      oauth_grant_id: 'ag-retry', test_token: 'retried', supported_models: mocks.testAccount.mock.calls[0][0].supported_models
    })
    w.unmount()
  })

  it('Antigravity 默认 Google 授权，拒绝过期或外部回调，检测和创建仅携带授权引用', async () => {
    const w = await subscriptionForm('Antigravity')
    expect(w.find('#supply-refresh-token').exists()).toBe(false)
    mocks.startAntigravityOAuth.mockResolvedValueOnce({ authorization_url: 'https://accounts.google.com/auth', state: 'new' })
    mocks.completeAntigravityOAuth.mockResolvedValueOnce({ grant_id: 'ag-one', email: 'demo@example.test' })
    await w.get('[data-antigravity-start]').trigger('click')
    await flushPromises()
    expect(mocks.startAntigravityOAuth).toHaveBeenCalledWith('Antigravity')
    for (const url of ['http://localhost:8085/callback?code=x&state=old', 'https://other.test/?code=x&state=new']) {
      await w.get('[data-antigravity-code]').setValue(url)
      await w.get('[data-antigravity-complete]').trigger('click')
      expect(mocks.completeAntigravityOAuth).not.toHaveBeenCalled()
    }
    await w.get('[data-antigravity-code]').setValue('http://localhost:8085/callback?state=new&code=4%2Ftest-code')
    await w.get('[data-antigravity-complete]').trigger('click')
    await flushPromises()
    expect(mocks.completeAntigravityOAuth).toHaveBeenCalledWith('new', '4/test-code', { proxy_mode: 'system' })
    expect(w.text()).toContain('demo@example.test')
    await w.get('form').trigger('submit')
    expect(mocks.testAccount).not.toHaveBeenCalled()
    mocks.testAccount.mockResolvedValueOnce({ test_token: 'tested' })
    mocks.createAccount.mockResolvedValueOnce({ id: 11 })
    await w.get('input[type=checkbox][required]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.startAntigravity).not.toHaveBeenCalled()
    expect(mocks.createAccount).toHaveBeenCalledTimes(1)
    expect(mocks.createAccount.mock.calls[0][0]).toMatchObject({
      oauth_grant_id: 'ag-one', platform: 'antigravity', proxy_mode: 'system', type: 'oauth', test_token: 'tested'
    })
    expect(mocks.createAccount.mock.calls[0][0]).not.toHaveProperty('credentials')
    expect(JSON.stringify(mocks.testAccount.mock.calls)).not.toContain('test-code')
    expect(w.text()).not.toContain('demo@example.test')
    w.unmount()
  })

  it('更换代理后忽略并撤销迟到的 Google 授权，不将它用于下一次提交', async () => {
    const w = await subscriptionForm('Antigravity')
    mocks.startAntigravityOAuth.mockResolvedValueOnce({ authorization_url: 'https://accounts.google.com/auth', state: 'one' })
    mocks.cancelProject.mockResolvedValueOnce(undefined)
    let finish!: (result: { grant_id: string }) => void
    mocks.completeAntigravityOAuth.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await w.get('[data-antigravity-start]').trigger('click')
    await flushPromises()
    await w.get('[data-antigravity-code]').setValue('code')
    await w.get('[data-antigravity-complete]').trigger('click')
    await w.get('input[value="custom"]').setValue(true)
    finish({ grant_id: 'discarded' })
    await flushPromises()
    expect(mocks.cancelProject).toHaveBeenCalledWith('discarded')
    await w.get('input[value="system"]').setValue(true)
    await w.get('input[type=checkbox][required]').setValue(true)
    await w.get('form').trigger('submit')
    expect(mocks.testAccount).not.toHaveBeenCalled()
    w.unmount()
  })

  it('Antigravity 更换自带代理后重新授权，系统模式重试不携带旧代理', async () => {
    const w = await subscriptionForm('Antigravity')
    await w.get('input[value="rt"]').setValue(true)
    await w.get('input[value="custom"]').setValue(true)
    await w.get('#supply-refresh-token').setValue('1//fixture-rt')
    await w.get('input[type=checkbox][required]').setValue(true)
    await w.get('form').trigger('submit')
    expect(mocks.startAntigravity).not.toHaveBeenCalled()
    await w.get('input[placeholder*="socks5://"]').setValue('socks5://alice:fixture-password@192.0.2.42:1080')
    mocks.startAntigravity.mockResolvedValueOnce({ grant_id: 'custom' }).mockResolvedValueOnce({ grant_id: 'system' })
    mocks.testAccount.mockRejectedValueOnce({ reason: 'SUPPLY_ANTIGRAVITY_MODEL_FORBIDDEN', message: 'fixture-password' }).mockResolvedValueOnce({ test_token: 'checked' })
    await w.get('form').trigger('submit')
    await flushPromises()
    const proxy = { proxy_mode: 'custom', custom_proxy: { protocol: 'socks5', host: '192.0.2.42', port: 1080, username: 'alice', password: 'fixture-password' } }
    expect(mocks.startAntigravity).toHaveBeenCalledWith('Antigravity', '1//fixture-rt', true, proxy)
    expect(mocks.testAccount.mock.calls[0][0]).toMatchObject({ ...proxy, oauth_grant_id: 'custom' })
    expect(w.text()).toContain('403')
    expect(w.text()).not.toContain('fixture-password')
    await w.get('input[value="system"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.startAntigravity).toHaveBeenLastCalledWith('Antigravity', '1//fixture-rt', true, { proxy_mode: 'system' })
    expect(mocks.createAccount.mock.calls[0][0]).toMatchObject({ proxy_mode: 'system', oauth_grant_id: 'system' })
    expect(mocks.createAccount.mock.calls[0][0]).not.toHaveProperty('custom_proxy')
    w.unmount()
  })

  it('Antigravity 逐行去重，整批锁定，重试只提交未成功的授权', async () => {
    const w = await subscriptionForm('Antigravity')
    await w.get('input[value="rt"]').setValue(true)
    const input = w.get('#supply-refresh-token')
    await input.setValue('1//example-one\n1//example-one\n1//example-two')
    await w.get('input[type=checkbox][required]').setValue(true)
    mocks.startAntigravity.mockResolvedValueOnce({ grant_id: 'g1' }).mockResolvedValueOnce({ grant_id: 'g2' })
    mocks.testAccount.mockResolvedValueOnce({ test_token: 'tested' }).mockRejectedValueOnce({ message: '1//example-two' })
    mocks.createAccount.mockResolvedValueOnce({ id: 11 })
    await w.get('form').trigger('submit')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.startAntigravity).toHaveBeenCalledTimes(2)
    expect(mocks.startAntigravity).toHaveBeenCalledWith('Antigravity', '1//example-one', true, { proxy_mode: 'system' })
    expect(mocks.testAccount.mock.calls[0][0].proxy_mode).toBe('system')
    expect(mocks.createAccount).toHaveBeenCalledTimes(1)
    expect(mocks.createAccount.mock.calls[0][0]).toMatchObject({ oauth_grant_id: 'g1', type: 'oauth', test_token: 'tested' })
    expect(JSON.stringify(mocks.testAccount.mock.calls)).not.toContain('1//')
    expect((input.element as HTMLTextAreaElement).value).toBe('1//example-two')
    expect(w.text()).not.toContain('1//example')
    mocks.testAccount.mockResolvedValueOnce({ test_token: 'again' })
    mocks.createAccount.mockResolvedValueOnce({ id: 12 })
    await w.get('input[type=checkbox][required]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.startAntigravity).toHaveBeenCalledTimes(2)
    expect(mocks.createAccount.mock.calls[1][0]).toMatchObject({ oauth_grant_id: 'g2', name: 'Antigravity #3' })
    expect((input.element as HTMLTextAreaElement).value).toBe('')
    w.unmount()
  })

  it.each(['google_one', 'code_assist'])('Gemini 订阅在 %s 授权后仅提交一次性凭证', async kind => {
    const w = await subscriptionForm('Gemini')
    mocks.startGemini.mockResolvedValue({ authorization_url: 'https://accounts.google.com/auth', state: 'new' })
    mocks.completeGemini.mockResolvedValue({ grant_id: 'google-grant', project_id: 'my-project' })
    mocks.testAccount.mockResolvedValueOnce({ test_token: 'tested' })
    mocks.createAccount.mockResolvedValueOnce({ id: 12 })
    await w.get('input[value="' + kind + '"]').setValue()
    await w.get('input[placeholder="example-project"]').setValue('my-project')
    await w.get('[data-gemini-start]').trigger('click')
    await flushPromises()
    expect(mocks.startGemini).toHaveBeenCalledWith('Gemini', kind, 'my-project')
    await w.get('[data-gemini-code]').setValue('https://example.test/?code=abc&state=old')
    await w.get('[data-gemini-complete]').trigger('click')
    expect(mocks.completeGemini).not.toHaveBeenCalled()
    await w.get('[data-gemini-code]').setValue('current-code')
    await w.get('[data-gemini-complete]').trigger('click')
    await flushPromises()
    expect(mocks.completeGemini).toHaveBeenCalledWith('new', 'current-code')
    await w.get('input[type=checkbox][required]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.createAccount).toHaveBeenCalledTimes(1)
    expect(mocks.createAccount.mock.calls[0][0]).toMatchObject({ oauth_grant_id: 'google-grant', type: 'oauth', platform: 'gemini', test_token: 'tested' })
    expect(mocks.createAccount.mock.calls[0][0]).not.toHaveProperty('credentials')
    await w.get('#supply-channel-select').setValue('Antigravity')
    expect(w.find('[data-antigravity-start]').exists()).toBe(true)
    expect(w.find('[data-gemini-start]').exists()).toBe(false)
    w.unmount()
  })

  it('SupplySubmitView pre-fills from query, deduplicates batch keys, submits with notes, and hides raw keys on error', async () => {
    const { pinia, router, i18n } = await createTestEnv('/supplier/supply?mode=api&channel=OpenAI-%E5%B0%8F%E9%A2%9D&model=gpt-5')
    mocks.testAccount
      .mockResolvedValueOnce({ test_token: 'tok-1', expires_at: '2099-01-01T00:00:00Z', models: ['gpt-5'], tested_at: '2026-12-23T00:00:00Z' })
      .mockRejectedValueOnce({ message: 'invalid key sk-fail-secret-9999' })
    mocks.createAccount.mockResolvedValueOnce({ id: 501 })

    const wrapper = mount(SupplySubmitView, {
      global: {
        plugins: [pinia, router, i18n],
        stubs: { AppLayout: { template: '<div><slot /></div>' } }
      }
    })
    await flushPromises()

    // Right-hand summary card renders pre-filled channel & rate
    expect(wrapper.text()).toContain('本次填写')
    expect(wrapper.text()).toContain('OpenAI-小额')
    expect(wrapper.text()).toContain('72%')
    expect(wrapper.text()).toContain('$0.72')
    const form = wrapper.get('form')
    const choice = form.get('[role="radiogroup"][aria-label="出口 IP"]')
    expect(choice.text()).toContain('使用系统 IP')
    expect(choice.text()).toContain('自带 IP')
    expect(choice.get<HTMLInputElement>('input[value="system"]').element.checked).toBe(true)
    expect(form.text().indexOf('出口 IP')).toBeLessThan(form.text().indexOf('可调用模型'))
    expect(wrapper.get('aside').text()).toContain('使用系统 IP')

    // Paste 3 lines with 1 duplicate -> 2 unique keys
    await wrapper.get('#supply-keys').setValue('sk-ok-secret-1111\nsk-ok-secret-1111\nsk-fail-secret-9999')
    await wrapper.get('#supply-notes').setValue('华东生产池')
    await wrapper.get('input[type="checkbox"][required]').setValue(true)

    expect(wrapper.text()).toContain('已识别 2 个密钥')
    expect(wrapper.text()).toContain('为这 2 个密钥分别分配出口 IP')
    expect(wrapper.text()).toContain('已自动去重 1 条重复密钥')
    expect(wrapper.text()).toContain('华东生产池')

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(mocks.testAccount).toHaveBeenCalledTimes(2)
    for (const [payload] of mocks.testAccount.mock.calls) {
      expect(payload.proxy_mode).toBe('system')
      expect(payload).not.toHaveProperty('custom_proxy')
    }
    expect(mocks.createAccount).toHaveBeenCalledTimes(1)
    expect(mocks.createAccount.mock.calls[0][0]).toMatchObject({
      supply_mode: 'api',
      proxy_mode: 'system',
      supply_channel: 'OpenAI-小额',
      name: 'OpenAI-小额 #1',
      notes: '华东生产池',
      supported_models: ['gpt-5'],
      test_token: 'tok-1'
    })
    // Results show 1 ok + 1 failed without leaking raw failed key
    expect(wrapper.text()).toContain('成功 1 个，失败 1 个')
    expect(wrapper.text()).toContain('已接入 #501')
    expect(wrapper.text()).not.toContain('sk-fail-secret-9999')
    // Failed key retained for retry
    expect((wrapper.get('#supply-keys').element as HTMLTextAreaElement).value).toBe('sk-fail-secret-9999')
    wrapper.unmount()
  })

  it('同一批官方 API Key 使用填写的自带代理，摘要不含认证信息', async () => {
    const { pinia, router, i18n } = await createTestEnv('/supplier/supply?mode=api&channel=OpenAI-%E5%B0%8F%E9%A2%9D&model=gpt-5')
    mocks.testProxy.mockResolvedValueOnce({ success: true, ip_address: '8.8.8.8', country: 'US', latency_ms: 38 })
    mocks.testAccount.mockResolvedValueOnce({ test_token: 'tok-proxy' }).mockResolvedValueOnce({ test_token: 'tok-2' })
    mocks.createAccount.mockResolvedValueOnce({ id: 502 }).mockResolvedValueOnce({ id: 503 })

    const wrapper = mount(SupplySubmitView, {
      global: {
        plugins: [pinia, router, i18n],
        stubs: { AppLayout: { template: '<div><slot /></div>' } }
      }
    })
    await flushPromises()

    expect(wrapper.text()).toContain('使用系统 IP')
    await wrapper.get('input[type="radio"][value="custom"]').setValue(true)
    await wrapper.get('#supply-keys').setValue('sk-proxy-key-8888\nsk-proxy-key-9999')
    await wrapper.get('input[type="checkbox"][required]').setValue(true)
    expect(wrapper.text()).toContain('2 个密钥将共用')
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    expect(mocks.testAccount).not.toHaveBeenCalled()
    const quickInput = wrapper.get('input[placeholder*="socks5://"]')
    expect(quickInput.attributes('type')).toBe('password')
    await quickInput.setValue('socks5://alice:pw123@8.8.8.8:1080')
    expect(wrapper.text()).toContain('已自动解析代理配置')
    const summary = wrapper.get('aside').text()
    expect(summary).toContain('自带 IP')
    expect(summary).toContain('socks5://8.8.8.8:1080')
    expect(summary).not.toMatch(/alice|pw123/)

    const testBtn = wrapper.findAll('button').find(b => b.text().includes('测试代理'))!
    await testBtn.trigger('click')
    await flushPromises()
    expect(mocks.testProxy).toHaveBeenCalledWith({
      protocol: 'socks5',
      host: '8.8.8.8',
      port: 1080,
      username: 'alice',
      password: 'pw123'
    })
    expect(wrapper.text()).toContain('8.8.8.8')
    expect(wrapper.text()).toContain('38ms')

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    for (const request of [mocks.testAccount, mocks.createAccount]) {
      expect(request).toHaveBeenCalledTimes(2)
      for (const [payload] of request.mock.calls) {
        expect(payload).toMatchObject({
          proxy_mode: 'custom',
          custom_proxy: { protocol: 'socks5', host: '8.8.8.8', port: 1080, username: 'alice', password: 'pw123' }
        })
      }
    }
    expect(mocks.createAccount.mock.calls.map(([p]) => p.test_token)).toEqual(['tok-proxy', 'tok-2'])
    wrapper.unmount()
  })

  it('修改代理后不展示旧检测结果，切回系统 IP 后不提交私人代理', async () => {
    const { pinia, router, i18n } = await createTestEnv('/supplier/supply')
    const wrapper = mount(SupplySubmitView, {
      global: {
        plugins: [pinia, router, i18n],
        stubs: { AppLayout: { template: '<div><slot /></div>' } }
      }
    })
    await flushPromises()
    let finish!: (result: { success: boolean; ip_address: string }) => void
    mocks.testProxy.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    mocks.testAccount.mockResolvedValueOnce({ test_token: 'system-token' })
    mocks.createAccount.mockResolvedValueOnce({ id: 504 })
    await wrapper.get('input[value="custom"]').setValue(true)
    const quick = wrapper.get('input[placeholder*="socks5://"]')
    await quick.setValue('https://alice:pw123@proxy.example.com:8080')
    await wrapper.findAll('button').find(b => b.text().includes('测试代理'))!.trigger('click')
    await quick.setValue('invalid-address')
    finish({ success: true, ip_address: '8.8.8.8' })
    await flushPromises()
    expect(wrapper.text()).not.toContain('8.8.8.8')
    expect(wrapper.get('aside').text()).toContain('请补全代理')
    await quick.setValue('https://alice:pw123@proxy.example.com:8080')
    await wrapper.get('input[value="system"]').setValue(true)
    expect(wrapper.get('aside').text()).toContain('使用系统 IP')
    expect(wrapper.text()).not.toContain('proxy.example.com')
    await wrapper.get('#supply-keys').setValue('sk-system-test')
    await wrapper.get('input[type="checkbox"][required]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    for (const request of [mocks.testAccount, mocks.createAccount]) {
      expect(request).toHaveBeenCalledOnce()
      expect(request.mock.calls[0][0].proxy_mode).toBe('system')
      expect(request.mock.calls[0][0]).not.toHaveProperty('custom_proxy')
    }
    await wrapper.findAll('.mode-option')[1].trigger('click')
    expect(wrapper.find('#supply-project-id').exists()).toBe(true)
    expect(wrapper.find('[role="radiogroup"]').exists()).toBe(false)
    expect(wrapper.get('aside').text()).not.toContain('出口 IP')
    wrapper.unmount()
  })

  it('MarketView renders channel pills with counts, filters offers, and exports CSV', async () => {
    const { pinia, router, i18n } = await createTestEnv('/supplier/tasks?mode=api')
    const wrapper = mount(MarketView, {
      global: {
        plugins: [pinia, router, i18n],
        stubs: { AppLayout: { template: '<div><slot /></div>' } }
      }
    })
    await flushPromises()

    expect(wrapper.text()).toContain('平台价目表')
    expect(wrapper.text()).toContain('OpenAI-小额')
    expect(wrapper.text()).toContain('Anthropic-官方')
    expect(wrapper.text()).toContain('共 3 条报价')

    // Click Anthropic channel pill
    const anthropicPill = wrapper.findAll('.channel-pill').find(b => b.text().includes('Anthropic-官方'))!
    await anthropicPill.trigger('click')
    expect(wrapper.text()).toContain('共 1 条报价')
    expect(wrapper.text()).toContain('claude-sonnet-4-6')
    expect(wrapper.text()).not.toContain('gpt-5-mini')

    // Export CSV triggers downloadCsv
    const exportBtn = wrapper.findAll('button').find(b => b.text().includes('导出 CSV'))!
    await exportBtn.trigger('click')
    expect(mocks.downloadCsv).toHaveBeenCalledTimes(1)
    expect(mocks.downloadCsv.mock.calls[0][2]).toHaveLength(1)
    wrapper.unmount()
  })

  it('UsageView renders 4 offline-bill stat cards, multi-dimension breakdown tabs, and clamps call log for 60d', async () => {
    const { pinia, router, i18n } = await createTestEnv('/supplier/usage')
    const workload = useWorkloadStore(pinia)
    workload.data = {
      observed_at: '2026-12-23T12:00:00+08:00',
      timezone: 'Asia/Shanghai',
      total: {
        platform: '', accounts: 2, available: 2, limited: 0, invalid: 0, pending: 0, returned: 0, rejected: 0,
        rpm: 0, tpm: 0, today_requests: 10, today_tokens: 1000, today_amount: 1.5, yesterday_amount: 1,
        average_ms: 100, requests: [], tokens: []
      },
      platforms: []
    }
    mocks.billBreakdown.mockResolvedValue({
      start_date: '2026-12-17',
      end_date: '2026-12-23',
      timezone: 'Asia/Shanghai',
      summary: {
        official_cost: 24.5,
        settled_amount: 17.64,
        requests: 320,
        active_accounts: 2,
        input_tokens: 150000,
        output_tokens: 50000,
        total_tokens: 200000
      },
      daily: [
        { date: '2026-12-23', requests: 320, input_tokens: 150000, output_tokens: 50000, total_tokens: 200000, cost: 24.5, settlement: 17.64, active_accounts: 2 }
      ],
      by_account: [
        { account_id: 42, account_name: 'OpenAI-主号', platform: 'openai', supply_mode: 'api', channel: 'OpenAI-小额', requests: 200, input_tokens: 100000, output_tokens: 30000, total_tokens: 130000, official_cost: 15, settled_amount: 10.8, withdrawn: false }
      ],
      by_channel: [
        { platform: 'openai', supply_mode: 'api', channel: 'OpenAI-小额', active_accounts: 2, requests: 320, total_tokens: 200000, official_cost: 24.5, settled_amount: 17.64 }
      ],
      by_model: [
        { model: 'gpt-5', platform: 'openai', requests: 320, input_tokens: 150000, output_tokens: 50000, total_tokens: 200000, official_cost: 24.5, settled_amount: 17.64 }
      ]
    })

    const wrapper = mount(UsageView, {
      global: {
        plugins: [pinia, router, i18n],
        stubs: { AppLayout: { template: '<div><slot /></div>' }, TrendChart: true }
      }
    })
    await flushPromises()

    expect(wrapper.text()).toContain('离线账单')
    expect(wrapper.text()).toContain('$24.50')
    expect(wrapper.text()).toContain('$17.64')
    expect(wrapper.text()).toContain('320')

    // Switch to 按账号 tab
    await wrapper.findAll('.tab').find(b => b.text().includes('按账号'))!.trigger('click')
    expect(wrapper.text()).toContain('OpenAI-主号')

    // Switch to 按厂商 / 渠道 tab
    await wrapper.findAll('.tab').find(b => b.text().includes('按厂商 / 渠道'))!.trigger('click')
    expect(wrapper.text()).toContain('OpenAI-小额')

    // Switch to 按模型 tab
    await wrapper.findAll('.tab').find(b => b.text().includes('按模型'))!.trigger('click')
    expect(wrapper.text()).toContain('gpt-5')

    // Choose 60-day preset and switch to 逐笔明细 -> shows 31-day clamp notice
    await wrapper.findAll('.segment-group button').find(b => b.text().includes('60'))!.trigger('click')
    await flushPromises()
    await wrapper.findAll('.tab').find(b => b.text().includes('逐笔明细'))!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('最多展示 31 天')
    wrapper.unmount()
  })

  it('csvExport neutralizes formula cells and escapes quotes cleanly', () => {
    expect(escapeCsvCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(escapeCsvCell('hello, "world"')).toBe('"hello, ""world"""')
    const content = buildCsvContent(['ColA', 'ColB'], [['normal', '+123']])
    expect(content.startsWith('\uFEFFColA,ColB\r\nnormal,\'+123')).toBe(true)
  })

  it('SupplySubmitView supports Azure OpenAI endpoint normalization and multi-resource endpoint|key batch submission', async () => {
    mocks.market.mockResolvedValue({
      revision: 11,
      configured: true,
      offers: [
        ...sampleMarket.offers,
        {
          mode: 'api',
          channel: 'Azure OpenAI',
          platform: 'openai',
          model: 'gpt-4o',
          auth: 'key',
          base_url: 'https://{resource}.openai.azure.com/openai/v1',
          discount: 0.45,
          enabled: true,
          base: { input: 2.5, output: 10, cache_read: 1.25, cache_write: 0 }
        }
      ]
    })
    mocks.testAccount
      .mockResolvedValueOnce({ test_token: 'tok-az-1' })
      .mockResolvedValueOnce({ test_token: 'tok-az-2' })
    mocks.createAccount
      .mockResolvedValueOnce({ id: 601 })
      .mockResolvedValueOnce({ id: 602 })

    const { pinia, router, i18n } = await createTestEnv('/supplier/supply?mode=api&channel=Azure%20OpenAI&model=gpt-4o')
    const wrapper = mount(SupplySubmitView, {
      global: {
        plugins: [pinia, router, i18n],
        stubs: { AppLayout: { template: '<div><slot /></div>' } }
      }
    })
    await flushPromises()

    expect(wrapper.find('#supply-azure-endpoint').exists()).toBe(true)
    expect(wrapper.text()).toContain('Azure 自定义资源地址')
    await wrapper.get('#supply-azure-endpoint').setValue('https://Contoso-Default.openai.azure.com/')
    expect(wrapper.text()).toContain('将标准化为：https://contoso-default.openai.azure.com/openai/v1')

    await wrapper.get('#supply-keys').setValue([
      'azure-key-default-1111',
      'https://foundry-east.services.ai.azure.com/openai/v1/responses | azure-key-foundry-2222'
    ].join('\n'))
    await wrapper.get('input[type="checkbox"][required]').setValue(true)
    expect(wrapper.get('aside').text()).toContain('已识别 2 个 Azure 资源地址')

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(mocks.testAccount).toHaveBeenCalledTimes(2)
    expect(mocks.createAccount).toHaveBeenCalledTimes(2)
    expect(mocks.createAccount.mock.calls[0][0]).toMatchObject({
      supply_channel: 'Azure OpenAI',
      platform: 'openai',
      credentials: {
        base_url: 'https://contoso-default.openai.azure.com/openai/v1',
        api_key: 'azure-key-default-1111'
      },
      test_token: 'tok-az-1'
    })
    expect(mocks.createAccount.mock.calls[1][0]).toMatchObject({
      supply_channel: 'Azure OpenAI',
      platform: 'openai',
      credentials: {
        base_url: 'https://foundry-east.services.ai.azure.com/openai/v1',
        api_key: 'azure-key-foundry-2222'
      },
      test_token: 'tok-az-2'
    })
    wrapper.unmount()
  })
})
