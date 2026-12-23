import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import LoginView from '../LoginView.vue'

const { login, push, showError } = vi.hoisted(() => ({
  login: vi.fn(),
  push: vi.fn(),
  showError: vi.fn()
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push, currentRoute: { value: { query: {} } } })
}))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))
vi.mock('@/stores', () => ({
  useAuthStore: () => ({ login, isAdmin: false }),
  useAppStore: () => ({ showError, showSuccess: vi.fn() })
}))
vi.mock('@/api/auth', () => ({
  getPublicSettings: async () => ({ registration_enabled: true, email_verify_enabled: true }),
  isTotp2FARequired: (data: { requires_2fa?: boolean }) => data.requires_2fa,
  isWeChatWebOAuthEnabled: () => false
}))
vi.mock('@/utils/oauthAffiliate', () => ({ clearAllAffiliateReferralCodes: vi.fn() }))

async function renderLogin() {
  const wrapper = mount(LoginView, {
    global: {
      stubs: {
        AuthLayout: { template: '<div><slot/><slot name="footer"/></div>' },
        Icon: true, RouterLink: true, TotpLoginModal: true, LoginAgreementPrompt: true,
        EmailOAuthButtons: true, LinuxDoOAuthSection: true, OidcOAuthSection: true,
        WechatOAuthSection: true, TurnstileWidget: true
      }
    }
  })
  await flushPromises()
  return wrapper
}

describe('账号密码登录', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionStorage.clear()
  })

  it('只提交登录账号和原始密码', async () => {
    login.mockResolvedValueOnce({})
    const form = await renderLogin()
    expect(form.find('input[type=email]').exists()).toBe(false)
    expect(form.get('#username').attributes('autocomplete')).toBe('username')
    expect(form.get('#password').attributes('autocomplete')).toBe('current-password')
    await form.get('#username').setValue('  用户_A.1  ')
    await form.get('#password').setValue(' password ')
    await form.get('form').trigger('submit')
    await flushPromises()
    expect(login).toHaveBeenCalledWith({ username: '用户_A.1', password: ' password ' })
    expect(login.mock.calls[0][0]).not.toHaveProperty('email')
    expect(push).toHaveBeenCalledWith('/supplier/dashboard')
    form.unmount()
  })

  it('不提交邮箱或空白账号', async () => {
    const form = await renderLogin()
    await form.get('#password').setValue('password')
    for (const name of ['previous@example.com', '  ', 'a b']) {
      await form.get('#username').setValue(name)
      await form.get('form').trigger('submit')
    }
    expect(login).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalled()
    form.unmount()
  })

  it('要求两步验证时不提前跳转', async () => {
    login.mockResolvedValueOnce({ requires_2fa: true, temp_token: 'challenge' })
    const form = await renderLogin()
    await form.get('#username').setValue('Owner')
    await form.get('#password').setValue('password')
    await form.get('form').trigger('submit')
    await flushPromises()
    expect(login).toHaveBeenCalledOnce()
    expect(push).not.toHaveBeenCalled()
    expect(form.find('totp-login-modal-stub').exists()).toBe(true)
    form.unmount()
  })
})
