import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AdminUser } from '@/types'
import UserCreateModal from '../UserCreateModal.vue'
import UserEditModal from '../UserEditModal.vue'

const { create, update, showError } = vi.hoisted(() => ({
  create: vi.fn(),
  update: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({ adminAPI: { users: { create, update } } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))

const global = {
  stubs: {
    BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' },
    UserAttributeForm: true,
    Icon: true
  }
}

function edit(role: AdminUser['role'], concurrency?: number) {
  const user = { id: 17, email: '', login_name: 'provider', username: 'Nickname', role, concurrency, rpm_limit: 60 } as AdminUser
  return mount(UserEditModal, { props: { show: true, user }, global })
}

describe('用户资料与调用设置', () => {
  beforeEach(() => vi.clearAllMocks())

  it('新建普通用户时不显示余额或调用限制输入，仅提交账号与密码', async () => {
    const wrapper = mount(UserCreateModal, { props: { show: true }, global })
    expect(wrapper.findAll('input[type=number]')).toHaveLength(0)
    expect(wrapper.find('input[type=email]').exists()).toBe(false)
    await wrapper.get('#create-account').setValue(' provider ')
    await wrapper.get('input[autocomplete=new-password]').setValue('secret-123')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0]).toEqual({ username: 'provider', password: 'secret-123' })
    expect(create.mock.calls[0][0]).not.toHaveProperty('email')
    expect(create.mock.calls[0][0]).not.toHaveProperty('balance')
    expect(create.mock.calls[0][0]).not.toHaveProperty('concurrency')
    expect(create.mock.calls[0][0]).not.toHaveProperty('rpm_limit')
    wrapper.unmount()
  })

  it.each([
    ['user', undefined], ['user', 0], ['supplier', 5]
  ] as const)('编辑 %s 用户时忽略原有并发 %s', async (role, value) => {
    const wrapper = edit(role, value)
    expect(wrapper.find('input[type=number]').exists()).toBe(false)
    await wrapper.get('textarea').setValue('verified')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(showError).not.toHaveBeenCalled()
    expect(update).toHaveBeenCalledWith(17, expect.objectContaining({ notes: 'verified' }))
    expect(update.mock.calls[0][1]).not.toHaveProperty('email')
    expect(update.mock.calls[0][1]).not.toHaveProperty('login_name')
    expect(update.mock.calls[0][1]).not.toHaveProperty('concurrency')
    expect(update.mock.calls[0][1]).not.toHaveProperty('rpm_limit')
    wrapper.unmount()
  })

  it('管理员可修改登录账号，无需邮箱或改写昵称', async () => {
    const wrapper = edit('user')
    expect(wrapper.find('input[type=email]').exists()).toBe(false)
    const input = wrapper.get('#edit-account')
    expect((input.element as HTMLInputElement).value).toBe('provider')
    await input.setValue(' account.02 ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(17, { login_name: 'account.02', notes: '' })
    wrapper.unmount()
  })

  it('仅允许创建普通用户或密钥管理员，重新打开时恢复默认值', async () => {
    const wrapper = mount(UserCreateModal, { props: { show: true }, global })
    const choices = wrapper.findAll('input[type=radio]')
    expect(choices.map(option => option.attributes('value'))).toEqual(['user', 'key_admin'])
    expect(wrapper.get('input:checked').attributes('value')).toBe('user')
    await wrapper.get('input[value=key_admin]').setValue()
    await wrapper.get('#create-account').setValue('caller')
    await wrapper.get('input[autocomplete=new-password]').setValue('secret-123')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledWith({ username: 'caller', password: 'secret-123', role: 'key_admin' })
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    expect(wrapper.get('input:checked').attributes('value')).toBe('user')
    wrapper.unmount()
  })

  it('开通密钥权限后可设置并发，撤销时不修改其他设置', async () => {
    const regular = edit('user', 0)
    await regular.get('input[value=key_admin]').setValue()
    await regular.get('input[type=number]').setValue(8)
    await regular.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(17, { role: 'key_admin', notes: '', concurrency: 8, rpm_limit: 60 })
    regular.unmount()

    const caller = edit('key_admin', 8)
    expect(caller.findAll('input[type=number]')).toHaveLength(2)
    expect(caller.get('input:checked').attributes('value')).toBe('key_admin')
    await caller.get('input[value=user]').setValue()
    expect(caller.text()).toContain('admin.users.revokeKeyAccessHint')
    expect(caller.find('input[type=number]').exists()).toBe(false)
    await caller.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenLastCalledWith(17, { role: 'user', notes: '' })
    caller.unmount()
  })

  it('管理员仍可修改网关调用并发', async () => {
    const wrapper = edit('admin', 5)
    expect(wrapper.find('input[type=radio]').exists()).toBe(false)
    const fields = wrapper.findAll('input[type=number]')
    expect(fields).toHaveLength(2)
    await fields[0].setValue(0)
    await wrapper.get('form').trigger('submit')
    expect(showError).toHaveBeenCalledOnce()
    expect(update).not.toHaveBeenCalled()
    await fields[0].setValue(12)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(17, expect.objectContaining({ concurrency: 12, rpm_limit: 60 }))
    wrapper.unmount()
  })
})
