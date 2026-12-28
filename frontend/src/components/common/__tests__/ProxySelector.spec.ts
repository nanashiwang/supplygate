import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ProxySelector from '../ProxySelector.vue'
import { PROXY_ID_AUTO, PROXY_ID_CLEAR } from '@/utils/supplyProxy'
import type { Proxy } from '@/types'

vi.mock('@/api/admin', () => ({
  adminAPI: {
    proxies: {
      testProxy: vi.fn()
    }
  }
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key
  })
}))

const sampleProxies: Proxy[] = [
  {
    id: 1,
    name: 'US-Node-01',
    protocol: 'socks5',
    host: '1.2.3.4',
    port: 1080,
    username: null,
    status: 'active',
    account_count: 2,
    used_account_count: 3,
    used_vendors: ['gemini', 'anthropic', 'openai'],
    created_at: '',
    updated_at: ''
  },
  {
    id: 2,
    name: '供号#42 · socks5://9.9.9.9:1080',
    protocol: 'socks5',
    host: '9.9.9.9',
    port: 1080,
    username: null,
    status: 'active',
    account_count: 1,
    created_at: '',
    updated_at: ''
  }
]

describe('ProxySelector', () => {
  it('supports allowAuto option, filters supplier private proxies, and emits auto/clear/specific ids', async () => {
    const wrapper = mount(ProxySelector, {
      props: {
        modelValue: PROXY_ID_AUTO,
        proxies: sampleProxies,
        allowAuto: true
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    expect(wrapper.find('.select-value').text()).toBe('admin.accounts.autoProxy')

    await wrapper.find('.select-trigger').trigger('click')
    const options = wrapper.findAll('.select-option')
    // Auto option + No Proxy + 1 platform proxy (supplier private proxy #2 filtered out)
    expect(options).toHaveLength(3)
    expect(wrapper.text()).toContain('US-Node-01')
    expect(wrapper.text()).toContain('admin.proxies.lifetimeUsed')
    expect(wrapper.text()).toContain('admin.proxies.usedVendors')
    expect(wrapper.text()).not.toContain('供号#42')

    // Selecting "No Proxy" under allowAuto emits PROXY_ID_CLEAR (0)
    await options[1].trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([PROXY_ID_CLEAR])

    // Reopen and pick concrete proxy
    await wrapper.find('.select-trigger').trigger('click')
    await wrapper.findAll('.select-option')[2].trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual([1])
  })

  it('preserves null emission for no-proxy when allowAuto is disabled', async () => {
    const wrapper = mount(ProxySelector, {
      props: {
        modelValue: 1,
        proxies: sampleProxies
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    await wrapper.find('.select-trigger').trigger('click')
    const options = wrapper.findAll('.select-option')
    expect(options).toHaveLength(2)
    await options[0].trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([null])
  })
})
