import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import i18n, { loadLocaleMessages } from '@/i18n'
import { supplierAPI, type PersonalLink } from '@/api/supplier'
import PersonalOAuthLinks from '../components/PersonalOAuthLinks.vue'

const app = vi.hoisted(() => ({ showSuccess: vi.fn(), showWarning: vi.fn(), showError: vi.fn() }))
vi.mock('@/stores', () => ({ useAppStore: () => app }))
vi.mock('@/api/supplier', () => ({
  supplierAPI: {
    personalLinks: vi.fn(), personalModels: vi.fn(), disconnectLink: vi.fn(), invokePersonal: vi.fn()
  }
}))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: { template: '<div class="dialog"><slot /><slot name="footer" /></div>' }
}))

async function show(status: PersonalLink['status'], paused = false) {
  vi.mocked(supplierAPI.personalLinks).mockResolvedValue([{
    id: 42, user_id: 8, platform: 'openai', mode: status === 'identity' ? 'identity' : 'plan',
    status, created_at: '', requests: 2, input_tokens: 11, output_tokens: 4
  }])
  const wrapper = mount(PersonalOAuthLinks, { props: { paused }, global: { plugins: [i18n], stubs: { PlatformIcon: true } } })
  await flushPromises()
  return wrapper
}

describe('个人 OAuth 连接', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
  })

  it.each(['identity', 'pending', 'rejected', 'approved'] as const)('%s 连接仅允许断开，不提供普通用户直接调用模型', async status => {
    const wrapper = await show(status)
    expect(wrapper.text()).not.toContain('调用模型')
    expect(wrapper.text()).toContain('断开连接')
    expect(supplierAPI.personalModels).not.toHaveBeenCalled()
    expect(supplierAPI.invokePersonal).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('本人可重新验证身份，开始前不删除现有连接', async () => {
    const wrapper = await show('identity')
    await wrapper.get('.link-row .btn-secondary').trigger('click')
    expect(wrapper.emitted('reverify')).toEqual([['openai', 42]])
    expect(supplierAPI.disconnectLink).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('暂停录入后仍可本地断开，并区分服务商撤销未确认', async () => {
    const wrapper = await show('approved', true)
    expect(wrapper.text()).not.toContain('调用模型')
    vi.mocked(supplierAPI.disconnectLink).mockResolvedValue({ remote_revoked: false })
    vi.mocked(supplierAPI.personalLinks).mockResolvedValue([])
    await wrapper.get('.link-row button').trigger('click')
    expect(supplierAPI.disconnectLink).not.toHaveBeenCalled()
    await wrapper.get('.dialog .btn-danger').trigger('click')
    await flushPromises()
    expect(supplierAPI.disconnectLink).toHaveBeenCalledWith(42)
    expect(app.showWarning).toHaveBeenCalledWith(expect.stringContaining('未能确认'), expect.any(Number))
    expect(wrapper.find('.link-row').exists()).toBe(false)
    wrapper.unmount()
  })
})
