import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import type { SupplyOffer } from '@/api/supplyCatalog'
import SubscriptionOffers from '../components/SubscriptionOffers.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/client', () => ({ apiClient: {} }))

const model: SupplyOffer = {
  mode: 'subscription', channel: 'Claude', platform: 'anthropic', model: 'alpha',
  auth: 'key', base_url: 'https://example.org', enabled: true, discount: 0.6101,
  base: { input: 3, output: 15, cache_read: 0, cache_write: 0 }
}
const offers: SupplyOffer[] = [
  { ...model, platform: 'gemini', channel: 'Gemini', discount: 0.253 },
  model, { ...model, model: 'beta', base: { ...model.base, output: 20 } },
  { ...model, channel: 'Claude Code', discount: 0.6696 },
  { ...model, mode: 'api', discount: 0.9 }
]

describe('订阅账号报价', () => {
  it('按类型展示一个比例，可核对各型号的官方价格，选择相同型号时仍区分订阅类型', async () => {
    const wrapper = mount(SubscriptionOffers, {
      props: { offers, paused: false }, global: { stubs: { PlatformIcon: true } }
    })
    const rows = wrapper.findAll('article')
    expect(rows).toHaveLength(3)
    expect(rows[0].text()).toContain('25.30%')
    expect(rows[1].text()).toContain('61.01%')
    expect(rows[2].text()).toContain('66.96%')
    expect(rows[2].text()).toContain('$0.6696')
    expect(wrapper.text()).not.toContain('alpha')
    expect(wrapper.text()).not.toContain('90%')
    await rows[1].get('[aria-expanded]').trigger('click')
    expect(rows[1].text()).toContain('alpha')
    expect(rows[1].text()).toContain('$15.00')
    expect(rows[1].text()).toContain('beta')
    expect(rows[1].text()).toContain('$20.00')
    await rows[2].get('.btn').trigger('click')
    expect(wrapper.emitted('select')).toEqual([[offers[3]]])
    await wrapper.setProps({ paused: true })
    expect(rows[2].get('.btn').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })
})
