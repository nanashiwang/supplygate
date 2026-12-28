import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { SupplyOffer } from '@/api/supplyCatalog'
import type { SupplierAccountInput } from '@/api/supplier'
import QuotedSupplyDialog from '../components/QuotedSupplyDialog.vue'

const api = vi.hoisted(() => ({
  testAccount: vi.fn(), createAccount: vi.fn(), testAccountUpdate: vi.fn(), updateAccount: vi.fn(), testProxy: vi.fn(),
  startAntigravityOAuth: vi.fn(), completeAntigravityOAuth: vi.fn(),
  startProject: vi.fn(), beginProjectOAuth: vi.fn(), cancelProject: vi.fn(), startAntigravity: vi.fn(), showSuccess: vi.fn()
}))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores', () => ({ useAppStore: () => api }))
vi.mock('@/api/supplier', () => ({ supplierAPI: api }))
vi.mock('@/api/supplyCatalog', () => ({ supplyCatalogAPI: api, formatPercent: (n: number) => (n * 100) + '%' }))
vi.mock('@/utils/supplyOAuth', () => ({ beginProjectOAuth: api.beginProjectOAuth }))

const q: SupplyOffer = {
  platform: 'openai', auth: 'key', base_url: 'https://example.test/v1', model: 'test-model', mode: 'subscription',
  channel: 'Demo', discount: 0.625, base: { input: 1, output: 2, cache_read: 0, cache_write: 0 }, enabled: true
}
const project: SupplyOffer = { ...q, auth: 'project', platform: 'gemini', channel: 'Cloud' }
const antigravity: SupplyOffer = { ...q, auth: 'refresh_token', platform: 'antigravity', channel: 'Antigravity', base_url: 'https://cloudcode-pa.googleapis.com', model: 'claude-sonnet-4-6' }
const grant = { grant_id: 'single-use', project_id: 'project-test', expires_at: '2099-01-01T00:00:00Z' }
function render(quote = q, connected = false) {
  return mount(QuotedSupplyDialog, {
    props: {
      quote, grant: connected ? grant : undefined,
      market: { revision: 7, configured: true, offers: [quote, { ...quote, model: 'second' }, { ...quote, channel: 'Other', model: 'hidden' }] }
    },
    global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' } } }
  })
}

describe('按渠道接入供给', () => {
  beforeEach(() => {
    vi.stubGlobal('isSecureContext', true)
    vi.resetAllMocks()
    api.cancelProject.mockResolvedValue(undefined)
    api.testAccount.mockResolvedValue({ test_token: 'receipt' })
  })
  afterEach(() => { vi.unstubAllGlobals() })

  it.each(['api', 'subscription'] as const)('仅在同意 %s 报价并且真实检测成功后提交', async mode => {
    const wrapper = render({ ...q, mode })
    expect(wrapper.text()).not.toContain('hidden')
    expect(wrapper.find('input[type=number]').exists()).toBe(false)
    if (mode === 'subscription') {
      expect(wrapper.text().match(/62\.50%/g)).toHaveLength(1)
      expect(wrapper.text()).toContain('market.review')
      expect(wrapper.text()).toContain('market.openAISubscriptionHint')
    } else {
      expect(wrapper.text().match(/62\.5%/g)).toHaveLength(2)
      expect(wrapper.text()).not.toContain('market.openAISubscriptionHint')
    }
    const checks = wrapper.findAll('input[type="checkbox"]')
    await wrapper.get('input[type="password"]').setValue('dedicated-fixture')
    await wrapper.get('form').trigger('submit')
    expect(api.testAccount).not.toHaveBeenCalled()
    await checks[2].setValue(true)
    await checks[1].setValue(true)
    expect((checks[2].element as HTMLInputElement).checked).toBe(false)
    await checks[2].setValue(true)
    let release!: (data: { test_token: string }) => void
    api.testAccount.mockImplementationOnce((input: SupplierAccountInput) => {
      expect(input.test_token).toBeUndefined()
      expect(input).not.toHaveProperty('concurrency')
      return new Promise(resolve => { release = resolve })
    })
    await wrapper.get('form').trigger('submit')
    expect(api.createAccount).not.toHaveBeenCalled()
    await wrapper.get('form').trigger('submit')
    expect(api.testAccount).toHaveBeenCalledTimes(1)
    release({ test_token: 'checked' })
    await flushPromises()
    expect(api.createAccount).toHaveBeenCalledOnce()
    expect(api.createAccount.mock.calls[0][0]).not.toHaveProperty('concurrency')
    expect(api.createAccount.mock.calls[0][0]).toMatchObject({
      supply_mode: mode, supply_channel: 'Demo', catalog_revision: 7, supported_models: ['test-model', 'second'],
      authorized: true, credentials: { api_key: 'dedicated-fixture', base_url: q.base_url }, test_token: 'checked'
    })
    expect((wrapper.get('input[type=password]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.emitted('submitted')).toEqual([['openai']])
    wrapper.unmount()
  })

  it('检测失败或报价过期时不会创建，错误提示不回显密钥', async () => {
    const wrapper = render()
    await wrapper.get('input[type="password"]').setValue('dedicated-fixture')
    await wrapper.findAll('input[type="checkbox"]').at(-1)!.setValue(true)
    for (const res of [{}, { reason: 'SUPPLY_CATALOG_CHANGED', message: 'dedicated-fixture' }]) {
      if (res.reason) api.testAccount.mockRejectedValueOnce(res)
      else api.testAccount.mockResolvedValueOnce(res)
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[role="alert"]').text()).toBe(res.reason ? 'market.expired' : 'market.failed')
      expect(wrapper.text()).not.toContain('dedicated-fixture')
    }
    expect(api.createAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('项目授权需要明确同意，回跳后仅提交一次性凭据', async () => {
    const start = render(project)
    expect(start.find('input[type=password]').exists()).toBe(false)
    await start.get('input[pattern]').setValue('project-test')
    await start.get('form').trigger('submit')
    expect(api.startProject).not.toHaveBeenCalled()
    await start.get('input[type=checkbox]').setValue(true)
    api.startProject.mockResolvedValueOnce({ state: 'project-state' })
    await start.get('form').trigger('submit')
    await flushPromises()
    expect(api.startProject).toHaveBeenCalledWith('Cloud', 'project-test')
    expect(api.beginProjectOAuth).toHaveBeenCalledWith({ state: 'project-state' }, 'Cloud', project.model, 7, undefined)
    start.unmount()
    const returned = render(project, true)
    expect(returned.find('input[type=password]').exists()).toBe(false)
    await returned.findAll('input[type=checkbox]').at(-1)!.setValue(true)
    await returned.get('form').trigger('submit')
    await flushPromises()
    const payload = api.createAccount.mock.calls[0][0]
    expect(payload).toMatchObject({ connection_kind: 'oauth', type: 'oauth', oauth_grant_id: grant.grant_id })
    expect(payload).not.toHaveProperty('credentials')
    expect(payload).not.toHaveProperty('concurrency')
    returned.unmount()
    expect(api.cancelProject).not.toHaveBeenCalled()
  })

  it('报价弹窗只检测勾选的模型，限流后可沿用 Google 授权重试', async () => {
    const wrapper = render(antigravity)
    api.startAntigravityOAuth.mockResolvedValueOnce({ authorization_url: 'https://accounts.google.com/auth', state: 'one' })
    api.completeAntigravityOAuth.mockResolvedValueOnce({ grant_id: 'ag-google' })
    await wrapper.get('[data-antigravity-start]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-antigravity-code]').setValue('4/code')
    await wrapper.get('[data-antigravity-complete]').trigger('click')
    await flushPromises()
    const picker = wrapper.get<HTMLSelectElement>('[data-antigravity-test-model]')
    expect(picker.element.disabled).toBe(true)
    await wrapper.get('input[value="second"]').setValue(true)
    expect(picker.findAll('option')).toHaveLength(2)
    const consent = wrapper.get<HTMLInputElement>('input[type=checkbox][required]')
    await consent.setValue(true)
    api.testAccount.mockRejectedValueOnce({ reason: 'SUPPLY_ANTIGRAVITY_RATE_LIMITED', message: 'private-response' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toBe('market.antigravityRateLimited')
    expect(api.createAccount).not.toHaveBeenCalled()
    await picker.setValue('second')
    expect(consent.element.checked).toBe(false)
    await consent.setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.completeAntigravityOAuth).toHaveBeenCalledTimes(1)
    expect(api.testAccount).toHaveBeenLastCalledWith(expect.objectContaining({ test_model: 'second', oauth_grant_id: 'ag-google' }))
    expect(api.createAccount).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('报价弹窗直接用 Google 授权码提交 Antigravity，不再调用 RT 验证', async () => {
    const wrapper = render(antigravity)
    api.startAntigravityOAuth.mockResolvedValueOnce({ authorization_url: 'https://accounts.google.com/auth', state: 'one' })
    api.completeAntigravityOAuth.mockResolvedValueOnce({ grant_id: 'ag-google' })
    await wrapper.get('[data-antigravity-start]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-antigravity-code]').setValue('4%2Fcode')
    await wrapper.get('[data-antigravity-complete]').trigger('click')
    await flushPromises()
    expect(api.completeAntigravityOAuth).toHaveBeenCalledWith('one', '4/code', { proxy_mode: 'system' })
    await wrapper.findAll('input[type=checkbox]').at(-1)!.setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.startAntigravity).not.toHaveBeenCalled()
    expect(api.createAccount).toHaveBeenCalledWith(expect.objectContaining({
      oauth_grant_id: 'ag-google', connection_kind: 'oauth', proxy_mode: 'system', test_token: 'receipt'
    }))
    expect(api.createAccount.mock.calls[0][0]).not.toHaveProperty('credentials')
    wrapper.unmount()
  })

  it('切换为手动导入时撤销 Google 授权，切回后清空 RT 并隐藏错误详情', async () => {
    const wrapper = render(antigravity)
    api.startAntigravityOAuth.mockResolvedValue({ authorization_url: 'https://accounts.google.com/auth', state: 'one' })
    api.completeAntigravityOAuth.mockResolvedValueOnce({ grant_id: 'unused' })
      .mockRejectedValueOnce({ message: 'secret-response' })
    for (let i = 0; i < 2; i++) {
      await wrapper.get('[data-antigravity-start]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-antigravity-code]').setValue('private-code')
      await wrapper.get('[data-antigravity-complete]').trigger('click')
      await flushPromises()
      if (i === 0) {
        await wrapper.get('input[value="rt"]').setValue(true)
        expect(api.cancelProject).toHaveBeenCalledWith('unused')
        await wrapper.get('textarea').setValue('private-rt')
        await wrapper.get('input[value="google"]').setValue(true)
      }
    }
    expect(wrapper.text()).not.toContain('secret-response')
    expect(wrapper.get('[role=alert]').text()).toBe('market.antigravityAuthFailed')
    await wrapper.get('input[value="rt"]').setValue(true)
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe('')
    expect(api.testAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('Antigravity 粘贴 RT 后换取一次性授权并提交', async () => {
    const wrapper = render(antigravity)
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    expect((wrapper.get('input[value="system"]').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.find('input[value="custom"]').exists()).toBe(true)
    await wrapper.get('input[value="rt"]').setValue(true)
    await wrapper.get('textarea').setValue('1//fixture-refresh-token')
    await wrapper.get('form').trigger('submit')
    expect(api.startAntigravity).not.toHaveBeenCalled()
    await wrapper.findAll('input[type=checkbox]').at(-1)!.setValue(true)
    api.startAntigravity.mockResolvedValueOnce({ grant_id: 'ag-grant', expires_at: '2099-01-01T00:00:00Z' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.startAntigravity).toHaveBeenCalledWith('Antigravity', '1//fixture-refresh-token', true, { proxy_mode: 'system' })
    const payload = api.testAccount.mock.calls[0][0]
    expect(payload).toMatchObject({ connection_kind: 'oauth', type: 'oauth', platform: 'antigravity', oauth_grant_id: 'ag-grant' })
    expect(payload).not.toHaveProperty('credentials')
    expect(payload.proxy_mode).toBe('system')
    expect(api.createAccount).toHaveBeenCalledWith(expect.objectContaining({ oauth_grant_id: 'ag-grant' }))
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe('')
    wrapper.unmount()
  })

  it('Antigravity 续期可保留已有自带 IP，只发送当前账号编号', async () => {
    const wrapper = mount(QuotedSupplyDialog, {
      props: {
        quote: antigravity,
        account: {
          id: 33, name: 'Existing', platform: 'antigravity', type: 'oauth', approval_status: 'approved',
          supported_models: [antigravity.model],
          extra: { supply_proxy_mode: 'custom', supply_proxy: { protocol: 'socks5', host: '192.0.2.9', port: 1080, has_auth: true } }
        } as any,
        market: { revision: 7, configured: true, offers: [antigravity] }
      },
      global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' } } }
    })
    expect((wrapper.get('input[value="keep"]').element as HTMLInputElement).checked).toBe(true)
    await wrapper.get('input[value="rt"]').setValue(true)
    await wrapper.get('textarea').setValue('1//fixture')
    await wrapper.findAll('input[type=checkbox]').at(-1)!.setValue(true)
    api.startAntigravity.mockResolvedValueOnce({ grant_id: 'renewed' })
    api.testAccountUpdate.mockResolvedValueOnce({ test_token: 'success' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.startAntigravity).toHaveBeenCalledWith('Antigravity', '1//fixture', true, { proxy_mode: 'keep', account_id: 33 })
    expect(api.testAccountUpdate).toHaveBeenCalledWith(33, expect.objectContaining({ test_model: antigravity.model }))
    expect(api.updateAccount).toHaveBeenCalledWith(33, expect.objectContaining({ oauth_grant_id: 'renewed', proxy_mode: 'keep' }))
    expect(api.updateAccount.mock.calls[0][1]).not.toHaveProperty('test_model')
    wrapper.unmount()
  })

  it('Antigravity 授权失败时不提交账号', async () => {
    const wrapper = render(antigravity)
    await wrapper.get('input[value="rt"]').setValue(true)
    await wrapper.get('textarea').setValue('1//fixture-refresh-token')
    await wrapper.findAll('input[type=checkbox]').at(-1)!.setValue(true)
    api.startAntigravity.mockRejectedValueOnce({ reason: 'SUPPLY_ANTIGRAVITY_FAILED' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.testAccount).not.toHaveBeenCalled()
    expect(api.createAccount).not.toHaveBeenCalled()
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('未提交的项目凭据在关闭时撤销，不安全的页面不允许开始授权', async () => {
    render(project, true).unmount()
    expect(api.cancelProject).toHaveBeenCalledWith(grant.grant_id)
    vi.stubGlobal('isSecureContext', false)
    const wrapper = render(project)
    await wrapper.get('input[pattern]').setValue('project-test')
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('form').trigger('submit')
    expect(api.startProject).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('支持自定义代理 IP 快捷解析与续期保留原代理', async () => {
    const wrapper = render({ ...q, mode: 'api' })
    await wrapper.get('input[type="password"]').setValue('dedicated-fixture')
    await wrapper.get('input[type="radio"][value="custom"]').setValue(true)
    const quick = wrapper.get('input[placeholder="supplyProxy.quickPlaceholder"]')
    await quick.setValue('socks5://u1:p1@8.8.8.8:1080')
    await quick.trigger('input')
    await wrapper.findAll('input[type="checkbox"]').at(-1)!.setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.testAccount).toHaveBeenCalledWith(expect.objectContaining({
      proxy_mode: 'custom',
      custom_proxy: { protocol: 'socks5', host: '8.8.8.8', port: 1080, username: 'u1', password: 'p1' }
    }))
    expect(api.createAccount).toHaveBeenCalledWith(expect.objectContaining({
      proxy_mode: 'custom',
      custom_proxy: { protocol: 'socks5', host: '8.8.8.8', port: 1080, username: 'u1', password: 'p1' }
    }))
    wrapper.unmount()

    api.testAccountUpdate.mockResolvedValueOnce({ test_token: 'renew-token' })
    const renew = mount(QuotedSupplyDialog, {
      props: {
        quote: { ...q, mode: 'api' },
        account: {
          id: 99, name: 'Existing', platform: 'openai', type: 'apikey', approval_status: 'approved',
          supported_models: ['test-model'],
          extra: { supply_proxy_mode: 'custom', supply_proxy: { protocol: 'http', host: '1.2.3.4', port: 8080, has_auth: false } }
        } as any,
        market: { revision: 7, configured: true, offers: [{ ...q, mode: 'api' }] }
      },
      global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' } } }
    })
    expect((renew.get('input[type="radio"][value="keep"]').element as HTMLInputElement).checked).toBe(true)
    await renew.get('input[type="password"]').setValue('renewed-fixture')
    await renew.findAll('input[type="checkbox"]').at(-1)!.setValue(true)
    await renew.get('form').trigger('submit')
    await flushPromises()
    expect(api.testAccountUpdate).toHaveBeenCalledWith(99, expect.objectContaining({ proxy_mode: 'keep' }))
    expect(api.updateAccount).toHaveBeenCalledWith(99, expect.objectContaining({ proxy_mode: 'keep' }))
    renew.unmount()
  })

  it('Azure 渠道接入时校验并标准化资源地址，续期锁定原资源地址', async () => {
    const azureOffer: SupplyOffer = {
      ...q,
      mode: 'api',
      channel: 'Azure OpenAI',
      platform: 'openai',
      base_url: 'https://{resource}.openai.azure.com/openai/v1',
      discount: 0.45
    }
    const wrapper = render(azureOffer)
    const epInput = wrapper.get('input[type="url"]')
    await wrapper.get('input[type="password"]').setValue('azure-dedicated-key')
    await wrapper.findAll('input[type="checkbox"]').at(-1)!.setValue(true)
    await wrapper.get('form').trigger('submit')
    expect(api.testAccount).not.toHaveBeenCalled()

    await epInput.setValue('https://my-azure.openai.azure.com/')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.createAccount).toHaveBeenCalledWith(expect.objectContaining({
      supply_channel: 'Azure OpenAI',
      credentials: {
        base_url: 'https://my-azure.openai.azure.com/openai/v1',
        api_key: 'azure-dedicated-key'
      }
    }))
    wrapper.unmount()

    api.testAccountUpdate.mockResolvedValueOnce({ test_token: 'az-renew-token' })
    const renew = mount(QuotedSupplyDialog, {
      props: {
        quote: azureOffer,
        account: {
          id: 108, name: 'Azure Prod', platform: 'openai', type: 'apikey', approval_status: 'approved',
          supply_base_url: 'https://my-azure.openai.azure.com/openai/v1',
          supported_models: ['test-model']
        } as any,
        market: { revision: 7, configured: true, offers: [azureOffer] }
      },
      global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' } } }
    })
    const lockedInput = renew.get<HTMLInputElement>('input[type="url"]')
    expect(lockedInput.element.value).toBe('https://my-azure.openai.azure.com/openai/v1')
    expect(lockedInput.attributes('disabled')).toBeDefined()
    await renew.get('input[type="password"]').setValue('azure-rotated-key')
    await renew.findAll('input[type="checkbox"]').at(-1)!.setValue(true)
    await renew.get('form').trigger('submit')
    await flushPromises()
    expect(api.updateAccount).toHaveBeenCalledWith(108, expect.objectContaining({
      credentials: {
        base_url: 'https://my-azure.openai.azure.com/openai/v1',
        api_key: 'azure-rotated-key'
      }
    }))
    renew.unmount()
  })
})
