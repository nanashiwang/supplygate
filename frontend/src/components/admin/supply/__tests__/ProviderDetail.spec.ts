import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import { suppliersAPI, type SupplyDetail, type SupplyProvider, type SupplyReport } from '@/api/admin/suppliers'
import * as operations from '@/utils/supplyOperations'
import ProviderDetail from '../ProviderDetail.vue'

vi.mock('@/stores', () => ({ useAuthStore: () => ({ isSimpleMode: true }) }))
vi.mock('@/api/client', () => ({ apiClient: {} }))

const period = { start_date: '2026-01-01', end_date: '2026-01-31', timezone: 'Asia/Shanghai', statement_month: '2026-01', page: 1, page_size: 10 }
const amounts = { requests: 12, tokens: 120, official: 30, supply: 3, charged: 4, standard: 20, pending_requests: 1 }
const detail: SupplyDetail = {
  ...period, total: 12, summary: amounts,
  accounts: Array.from({ length: 12 }, (_, i) => ({
    ...amounts, account_id: i + 1, name: '同名账号', official: 2.5, pool: 'openai:api', withdrawn: i === 11
  })),
  pools: [{ ...amounts, name: 'openai:api' }],
  models: [{ ...amounts, name: 'gpt-5-mini' }],
  calls: [{ ...amounts, id: 1, created_at: '2026-01-01T01:00:00Z', request_id: 'request-1',
    account_id: 1, account_name: '同名账号', key_id: 2, model: 'gpt-5-mini', pool: 'openai:api' }]
}

async function open() {
  const fetch = vi.spyOn(suppliersAPI, 'detail').mockResolvedValue(detail)
  const wrapper = mount(ProviderDetail, {
    props: { period: period as SupplyReport, row: { supplier_id: 66, user_id: 7, username: '供给方' } as SupplyProvider },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })],
      stubs: {
        RouterLink: true,
        BaseDialog: { template: '<div><slot /></div>' },
        Pagination: { template: '<button @click="$emit(\'update:page\', 2)">翻页</button>' }
      }
    }
  })
  await flushPromises()
  const click = async (prefix: string) => {
    const button = wrapper.findAll('button').find(b => b.text().startsWith(prefix))
    if (!button) throw Error('找不到 ' + prefix)
    await button.trigger('click')
    await flushPromises()
  }
  return { wrapper, fetch, click }
}

enableAutoUnmount(afterEach)
afterEach(() => vi.restoreAllMocks())

describe('供给用户额度看板', () => {
  it('可翻到第 11 个账号，搜索同名账号编号，导出整份匹配列表', async () => {
    const download = vi.spyOn(operations, 'downloadUsageCSV').mockImplementation(() => {})
    const { wrapper, click } = await open()
    expect(wrapper.get('.money').text()).toContain('官方消耗$30.00')
    expect(wrapper.text()).toContain('1 笔待核价')
    expect(wrapper.findAll('tbody tr')).toHaveLength(10)
    await click('导出列表')
    expect(download.mock.calls[0][1]).toHaveLength(12)
    await click('翻页')
    expect(wrapper.text()).toContain('#11 同名账号')
    expect(wrapper.text()).toContain('已撤回')
    await wrapper.get('input').setValue('#12')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    await click('导出列表')
    expect(download.mock.calls[1][1]).toEqual([['#12 同名账号', 'openai:api', 12, 120, 2.5, 3, 4, 20, 1]])
  })

  it('号池、账号和模型可以交叉筛选，翻页保留筛选，重置后回到用户全部账号', async () => {
    const { wrapper, fetch, click } = await open()
    await click('按号池')
    await click('OpenAI 官方 API Key')
    await click('#1 同名账号')
    await click('gpt-5-mini')
    const params = { account_id: 1, pool: 'openai:api', model: 'gpt-5-mini', start_date: period.start_date, end_date: period.end_date, page: 1, page_size: 10 }
    expect(fetch).toHaveBeenLastCalledWith(66, params, expect.any(AbortSignal))
    expect(wrapper.text()).toContain('request-1')
    await click('翻页')
    expect(fetch).toHaveBeenLastCalledWith(66, { ...params, page: 2 }, expect.any(AbortSignal))
    await click('清除筛选')
    expect(fetch).toHaveBeenLastCalledWith(66, { start_date: period.start_date, end_date: period.end_date, page: 1, page_size: 10 }, expect.any(AbortSignal))
    expect(wrapper.text()).toContain('#1 同名账号')
  })

  it('筛选请求报错时隐藏旧金额，重试后显示无用量的账号', async () => {
    const { wrapper, fetch, click } = await open()
    fetch.mockRejectedValueOnce(new Error('offline'))
    await click('#1 同名账号')
    expect(wrapper.get('[role="alert"]').text()).toContain('加载失败')
    expect(wrapper.text()).not.toContain('$30.00')
    fetch.mockResolvedValueOnce({ ...detail, total: 0, calls: [], models: [], pools: [],
      accounts: [{ ...detail.accounts[0], requests: 0, official: 0 }] })
    await click('刷新')
    expect(wrapper.text()).toContain('所选时段还没有调用记录')
    await click('按账号')
    expect(wrapper.get('tbody').text()).toContain('$0.00')
    expect(wrapper.get('tbody button').attributes('disabled')).toBeDefined()
  })
})
