import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createPinia } from 'pinia'
import i18n, { loadLocaleMessages } from '@/i18n'
import subscriptionsAPI from '@/api/subscriptions'
import type { UserSubscription } from '@/types'
import SubscriptionsView from '../SubscriptionsView.vue'

const payment = vi.hoisted(() => ({ enabled: true }))
vi.mock('@/api/subscriptions', () => ({ default: { getMySubscriptions: vi.fn() } }))
vi.mock('@/utils/featureFlags', () => ({ FeatureFlags: { payment: {} }, isFeatureFlagEnabled: () => payment.enabled }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))

const plan = {
  id: 11,
  group_id: 3,
  status: 'active',
  daily_usage_usd: 15,
  weekly_usage_usd: 60,
  monthly_usage_usd: 300,
  daily_window_start: null,
  weekly_window_start: null,
  monthly_window_start: null,
  group: { name: 'Example', platform: 'openai', daily_limit_usd: 10, weekly_limit_usd: 120, monthly_limit_usd: 1000 }
} as UserSubscription

async function render(entries: UserSubscription[]) {
  vi.mocked(subscriptionsAPI.getMySubscriptions).mockResolvedValueOnce(entries)
  const wrapper = mount(SubscriptionsView, { global: { plugins: [createPinia(), i18n], stubs: { RouterLink: RouterLinkStub } } })
  await flushPromises()
  return wrapper
}

describe('subscription workspace', () => {
  beforeEach(async () => {
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
    payment.enabled = true
  })

  it('preserves the three billing windows, displayed usage, and renewal group', async () => {
    const wrapper = await render([plan])
    expect(wrapper.findAll('[role=progressbar]').map(el => el.attributes('aria-valuenow'))).toEqual(['100', '50', '30'])
    expect(wrapper.text()).toContain('$15.00')
    const links = wrapper.findAllComponents(RouterLinkStub)
    expect(links.map(link => link.props('to'))).toContainEqual({ path: '/purchase', query: { tab: 'subscription', group: '3' } })
    await wrapper.get('input[type=search]').setValue('Gemini')
    expect(wrapper.find('article.workspace-panel').exists()).toBe(false)
    await wrapper.get('input[type=search]').setValue('OpenAI')
    expect(wrapper.find('article.workspace-panel').exists()).toBe(true)
    wrapper.unmount()
  })

  it('hides payment actions when disabled and handles unlimited plans', async () => {
    payment.enabled = false
    const wrapper = await render([{...plan, group: { name: 'Unlimited' } } as UserSubscription])
    expect(wrapper.text()).toContain('无限制')
    expect(wrapper.findAllComponents(RouterLinkStub)).toHaveLength(0)
    expect(wrapper.find('[role=progressbar]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('offers plans on an empty account only if payments are available', async () => {
    const wrapper = await render([])
    expect(wrapper.getComponent(RouterLinkStub).props('to')).toBe('/purchase?tab=subscription')
    wrapper.unmount()
    payment.enabled = false
    const disabled = await render([])
    expect(disabled.findComponent(RouterLinkStub).exists()).toBe(false)
    disabled.unmount()
  })
})
