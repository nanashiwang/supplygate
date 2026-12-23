import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import { supplyCatalogAPI, type SupplyMarket, type SupplyOffer } from '@/api/supplyCatalog'
import MarketView from '../MarketView.vue'

const routerReplace = vi.hoisted(() => vi.fn())
const routerPush = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ replace: routerReplace, push: routerPush }),
  RouterLink: { template: '<a><slot /></a>' }
}))
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/stores', () => ({
  useAuthStore: () => ({ user: { id: 1, supplier_status: 'approved', has_supplier_access: true } })
}))
vi.mock('@/stores/workload', () => ({
  useWorkloadStore: () => ({ platform: '', refresh: vi.fn() })
}))
vi.mock('@/utils/supplyOAuth', () => ({
  hasSupplyOAuthReturn: () => false,
  takeProjectReturn: () => null
}))

const base = { input: 2, output: 10, cache_read: 0.2, cache_write: 0 }
const offers: SupplyOffer[] = [
  { mode: 'subscription', channel: 'Claude', platform: 'anthropic', model: 'claude-sonnet-5', auth: 'key', base_url: 'https://api.anthropic.com', discount: 0.6101, enabled: true, base },
  { mode: 'subscription', channel: 'Gemini', platform: 'gemini', model: 'gemini-4-neon', auth: 'key', base_url: 'https://generativelanguage.googleapis.com', discount: 0.253, enabled: true, base },
  { mode: 'subscription', channel: 'GPT', platform: 'openai', model: 'gpt-6.3-astra', auth: 'key', base_url: 'https://api.openai.com/v1', discount: 0.1, enabled: true, base },
  { mode: 'api', channel: 'OpenAI（大额）', platform: 'openai', model: 'gpt-6.3-astra', auth: 'key', base_url: 'https://api.openai.com/v1', discount: 0.57, enabled: true, base },
  { mode: 'api', channel: 'OpenAI（小额）', platform: 'openai', model: 'gpt-4o', auth: 'key', base_url: 'https://api.openai.com/v1', discount: 0.5, enabled: true, base },
  { mode: 'api', channel: 'Anthropic', platform: 'anthropic', model: 'claude-sonnet-5', auth: 'key', base_url: 'https://api.anthropic.com', discount: 0.83, enabled: true, base },
  { mode: 'api', channel: 'Google AI Studio', platform: 'gemini', model: 'gemini-3.8-flash', auth: 'key', base_url: 'https://generativelanguage.googleapis.com', discount: 0.9, enabled: true, base }
]
const marketData: SupplyMarket = { revision: 11, configured: true, offers }

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.restoreAllMocks()
  routerReplace.mockClear()
  routerPush.mockClear()
})

describe('接入与报价页', () => {
  it('模式卡片直接展示两种模式的渠道与数量摘要，官方 API 支持按平台快捷筛选', async () => {
    vi.spyOn(supplyCatalogAPI, 'market').mockResolvedValue(structuredClone(marketData))
    const i18n = createI18n({
      legacy: false,
      locale: 'zh',
      messages: { zh: { market: zh.market, workspace: zh.workspace, common: zh.common, supply: zh.supply } }
    })
    const wrapper = mount(MarketView, {
      global: {
        plugins: [i18n],
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          WorkspaceHeading: { template: '<div><slot /></div>' },
          PlatformIcon: true,
          EmptyState: true,
          LoadingSpinner: true,
          Pagination: true,
          SupplyConnectionDialog: true,
          QuotedSupplyDialog: true
        }
      }
    })
    await flushPromises()

    const cards = wrapper.findAll('.mode-card')
    expect(cards).toHaveLength(2)
    expect(cards[0].text()).toContain('3 个类型 · 3 个型号')
    expect(cards[0].text()).toContain('Claude')
    expect(cards[0].text()).toContain('Gemini')
    expect(cards[0].text()).toContain('GPT')
    expect(cards[1].text()).toContain('4 个渠道 · 4 条报价')
    expect(cards[1].text()).toContain('OpenAI（大额）')
    expect(cards[1].text()).toContain('OpenAI（小额）')

    await cards[1].trigger('click')
    expect(wrapper.findAll('article.price-line')).toHaveLength(4)

    const platformGroup = wrapper.get('[aria-label="按平台筛选"]')
    const platformButtons = platformGroup.findAll('button')
    expect(platformButtons.map(b => b.text())).toEqual(['全部平台', 'OpenAI', 'Anthropic', 'Google'])

    await platformButtons[1].trigger('click')
    const openAIRows = wrapper.findAll('article.price-line')
    expect(openAIRows).toHaveLength(2)
    expect(openAIRows.map(r => r.text()).join(' ')).toContain('OpenAI（大额）')
    expect(openAIRows.map(r => r.text()).join(' ')).toContain('OpenAI（小额）')
    expect(wrapper.findAll('select option').map(o => o.text())).toEqual(['全部渠道', 'OpenAI（大额）', 'OpenAI（小额）'])

    await platformButtons[0].trigger('click')
    expect(wrapper.findAll('article.price-line')).toHaveLength(4)
  })
})
