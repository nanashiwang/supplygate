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

  it.each(['identity', 'pending', 'rejected'] as const)('%s 连接允许断开，不能请求模型', async status => {
    const wrapper = await show(status)
    expect(wrapper.text()).not.toContain('调用模型')
    expect(wrapper.text()).toContain('断开连接')
    expect(supplierAPI.personalModels).not.toHaveBeenCalled()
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

  it('按用户操作获取模型，每次发送都需重新确认，渲染为纯文本', async () => {
    vi.mocked(supplierAPI.personalModels).mockResolvedValue(['model-a'])
    vi.mocked(supplierAPI.invokePersonal).mockResolvedValue({ text: '<b>测试回复</b>', input_tokens: 6, output_tokens: 3 })
    const wrapper = await show('approved')
    expect(wrapper.text()).toContain('输入 11 / 输出 4')
    expect(supplierAPI.personalModels).not.toHaveBeenCalled()
    await wrapper.get('.link-row .btn-secondary').trigger('click')
    await flushPromises()
    expect(supplierAPI.personalModels).toHaveBeenCalledWith(42)
    await wrapper.get('textarea').setValue('你好')
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.invokePersonal).not.toHaveBeenCalled()
    await wrapper.get('input[type="checkbox"]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(supplierAPI.invokePersonal).toHaveBeenCalledWith(42, 'model-a', '你好')
    expect(wrapper.text()).toContain('<b>测试回复</b>')
    expect(wrapper.find('.dialog p b').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    expect(supplierAPI.invokePersonal).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })
})
