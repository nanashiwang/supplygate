import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { suppliersAPI } from '@/api/admin/suppliers'
import type { PersonalLink } from '@/api/supplier'
import OAuthReview from '../components/OAuthReview.vue'

const app = vi.hoisted(() => ({ showSuccess: vi.fn(), showWarning: vi.fn(), showError: vi.fn() }))
vi.mock('@/stores', () => ({ useAppStore: () => app }))
vi.mock('@/api/admin/suppliers', () => ({
  suppliersAPI: { oauthLinks: vi.fn(), reviewOAuthLink: vi.fn(), setIdentityClient: vi.fn(), removeIdentityClient: vi.fn() }
}))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: { template: '<div class="dialog"><slot /><slot name="footer" /></div>' }
}))

async function show(status: PersonalLink['status']) {
  vi.mocked(suppliersAPI.oauthLinks).mockResolvedValue({
    callback_base: 'https://example.org/supplier/oauth/callback',
    providers: [{ platform: 'openai', mode: 'identity', source: 'site', redirect_uri: 'https://example.org/supplier/oauth/callback/openai' }],
    items: [{
      id: 92, user_id: 7, platform: status === 'identity' ? 'openai' : 'anthropic',
      mode: status === 'identity' ? 'identity' : 'organization',
      status, created_at: '2026-06-01T00:00:00Z', requests: 3, input_tokens: 48, output_tokens: 20
    }],
    total: 1, page_size: 20
  })
  const wrapper = mount(OAuthReview, { global: { stubs: { PlatformIcon: true, Pagination: true } } })
  await flushPromises()
  return wrapper
}

describe('个人连接审核', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('isSecureContext', true)
  })
  afterEach(() => { vi.unstubAllGlobals() })

  it('配置网站应用后清空输入，只显示连接状态，并在移除前确认', async () => {
    const wrapper = await show('identity')
    const button = wrapper.get('article .btn')
    await button.trigger('click')
    await wrapper.get('form input').setValue('web-app')
    await wrapper.get('input[type="password"]').setValue('demo-client-secret')
    await wrapper.get('.dialog select').setValue('true')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(suppliersAPI.setIdentityClient).toHaveBeenCalledWith('openai', 'web-app', 'demo-client-secret', true)
    expect(wrapper.text()).not.toContain('demo-client-secret')
    expect(wrapper.find('form').exists()).toBe(false)
    await button.trigger('click')
    expect(wrapper.get<HTMLInputElement>('input[type="password"]').element.value).toBe('')
    await wrapper.get('.dialog button').trigger('click')
    expect(suppliersAPI.removeIdentityClient).not.toHaveBeenCalled()
    await wrapper.get('.dialog .btn-danger').trigger('click')
    await flushPromises()
    expect(suppliersAPI.removeIdentityClient).toHaveBeenCalledWith('openai')
    wrapper.unmount()
  })

  it('通过非安全地址访问时禁用网站应用管理', async () => {
    vi.stubGlobal('isSecureContext', false)
    const wrapper = await show('identity')
    expect(wrapper.get('article .btn').attributes('disabled')).toBeDefined()
    expect(wrapper.find('form').exists()).toBe(false)
    wrapper.unmount()
  })

  it('按平台展示回调地址与配置状态，身份连接没有审核按钮', async () => {
    const wrapper = await show('identity')
    expect(wrapper.findAll('article code').map(e => e.text())).toEqual([
      'https://example.org/supplier/oauth/callback/openai',
      'https://example.org/supplier/oauth/callback/anthropic',
      'https://example.org/supplier/oauth/callback'
    ])
    expect(wrapper.findAll('article .flag').map(e => e.text())).toEqual(['已配置', '未启用', '未启用'])
    expect(wrapper.get('tbody').text()).toContain('身份已验证')
    expect(wrapper.find('tbody button').exists()).toBe(false)
    wrapper.unmount()
  })

  it('显示本人用量并在筛选后重新查询', async () => {
    const wrapper = await show('approved')
    expect(wrapper.get('tbody').text()).toContain('用户 #7')
    expect(wrapper.get('tbody').text()).toContain('48 / 20')
    expect(wrapper.find('tbody button').exists()).toBe(false)
    await wrapper.get('select').setValue('pending')
    await flushPromises()
    expect(suppliersAPI.oauthLinks).toHaveBeenLastCalledWith('pending', 1)
    wrapper.unmount()
  })

  it('审核通过前要求二次确认，批准范围仅限本人', async () => {
    const wrapper = await show('pending')
    vi.mocked(suppliersAPI.reviewOAuthLink).mockResolvedValue({ remote_revoked: false })
    await wrapper.findAll('tbody button')[0].trigger('click')
    expect(suppliersAPI.reviewOAuthLink).not.toHaveBeenCalled()
    expect(wrapper.get('.dialog').text()).toContain('仅该用户本人可调用')
    await wrapper.get('.dialog .btn-primary').trigger('click')
    await flushPromises()
    expect(suppliersAPI.reviewOAuthLink).toHaveBeenCalledWith(92, 'approve')
    expect(suppliersAPI.oauthLinks).toHaveBeenCalledTimes(2)
    expect(app.showSuccess).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('驳回时告知运营人员服务商撤销尚未确认', async () => {
    const wrapper = await show('pending')
    vi.mocked(suppliersAPI.reviewOAuthLink).mockResolvedValue({ remote_revoked: false })
    await wrapper.findAll('tbody button')[1].trigger('click')
    await wrapper.get('.dialog .btn-danger').trigger('click')
    await flushPromises()
    expect(suppliersAPI.reviewOAuthLink).toHaveBeenCalledWith(92, 'reject')
    expect(app.showWarning).toHaveBeenCalledOnce()
    expect(app.showSuccess).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
