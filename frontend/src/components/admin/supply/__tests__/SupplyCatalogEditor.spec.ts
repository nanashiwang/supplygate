import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { supplyCatalogAPI, type SupplyCatalog, type SupplyQuote } from '@/api/supplyCatalog'
import SupplyCatalogEditor from '../SupplyCatalogEditor.vue'

const guard = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ onBeforeRouteLeave: guard }))
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }
}))

const api: SupplyQuote = {
  mode: 'api', channel: 'A', model: 'model-1', platform: 'gemini', auth: 'key',
  base_url: 'https://example.org', discount: 0.9, enabled: true,
  base: { input: 1, output: 5, cache_read: 0, cache_write: 0 }
}
const subscription: SupplyQuote = { ...api, mode: 'subscription', condition: 'Pro', discount: 0.2381 }
const draft = { ...subscription, reference_cny: 1.6, reference_unit: 'USD' as const }
const gpt: SupplyQuote = {
  ...api, mode: 'subscription', channel: 'GPT', platform: 'openai', model: 'gpt-5-mini',
  base_url: 'https://api.openai.com/v1', discount: null, issue: '请核对美元折扣', enabled: false
}
const openAI = { platform: 'openai' as const, base_url: gpt.base_url, official: true }
const incomplete = { ...api, channel: 'B', model: '', enabled: false, issue: '待指定模型' }
const book: SupplyCatalog = {
  revision: 5, published_revision: 5, live: [subscription, api], draft: [incomplete, api, draft],
  endpoints: [{ platform: 'gemini', base_url: api.base_url, official: true }], project_ready: false, antigravity_ready: false
}

async function open(catalog = book) {
  vi.spyOn(supplyCatalogAPI, 'read').mockResolvedValue(structuredClone(catalog))
  const save = vi.spyOn(supplyCatalogAPI, 'save')
  const publish = vi.spyOn(supplyCatalogAPI, 'publish')
  const wrapper = mount(SupplyCatalogEditor, { global: { stubs: { Pagination: true, LoadingSpinner: true } } })
  await flushPromises()
  const button = (label: string) => {
    const found = wrapper.findAll('button').find(b => b.text() === label)
    if (!found) throw new Error('未找到操作 ' + label)
    return found
  }
  return { wrapper, button, save, publish }
}

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.restoreAllMocks()
  guard.mockClear()
})

describe('管理员定价设置', () => {
  it('新增订阅报价时只建议草稿中实际存在的类型，Claude 的所有型号沿用一个比例', async () => {
    const claude: SupplyQuote = { ...subscription, platform: 'anthropic', channel: 'Claude', discount: 0.6101 }
    const rows = [claude, { ...claude, model: 'model-2' }, gpt, api]
    const { wrapper, button } = await open({ ...book, draft: rows, live: [claude, api] })
    await button('订阅账号 1').trigger('click')
    await button('新增报价').trigger('click')
    const input = wrapper.get('input[list="subscription-types"]')
    expect(input.attributes('placeholder')).toBe('选择已有类型或输入新类型')
    expect(wrapper.findAll('#subscription-types option').map(o => o.attributes('value'))).toEqual(['Claude', 'GPT'])
    await input.setValue('Claude')
    expect(wrapper.get('#quote-form').text()).toContain('沿用 Claude 统一比例 61.01%')
  })

  it('从生效页给新订阅类型定价，比例留空，只勾选已匹配的型号，保存后仍须手动发布', async () => {
    const other = { ...gpt, model: 'gpt-4o' }
    const noBase = { ...gpt, base: undefined, model: 'gpt-missing' }
    const noEndpoint = { ...gpt, model: 'gpt-unknown', base_url: 'https://other.example' }
    const current = { ...api, channel: gpt.channel, model: gpt.model }
    const rows = [gpt, other, noBase, noEndpoint]
    const { wrapper, button, save, publish } = await open({
      ...book, endpoints: [openAI], live: [current], draft: [current, ...rows]
    })
    expect(wrapper.find('table[aria-label="订阅账号"]').exists()).toBe(false)
    await button('官方 API Key 1').trigger('click')
    expect(wrapper.text()).not.toContain('设置 GPT 订阅价格')
    await button('订阅账号 0').trigger('click')
    expect(wrapper.get('.unpriced-banner').text()).toContain('有 1 个订阅类型待定价')
    expect(wrapper.get('.unpriced-banner').text()).toContain('GPT（4 个型号）')
    await button('设置 GPT 订阅价格').trigger('click')
    const rate = wrapper.get<HTMLInputElement>('#quote-form input[type=number]')
    expect(rate.element.value).toBe('')
    expect(wrapper.get('#quote-form').text()).toContain('2 个型号')
    expect(wrapper.get<HTMLInputElement>('#quote-form input[type=checkbox]').element.checked).toBe(true)
    await wrapper.get('#quote-form').trigger('submit')
    expect(wrapper.find('#quote-form').exists()).toBe(true)
    await rate.setValue('37.25')
    await wrapper.get('#quote-form').trigger('submit')
    expect(button('发布报价').attributes('disabled')).toBeDefined()
    expect(wrapper.get('tbody').text()).toContain('37.25%')
    save.mockResolvedValue(book)
    await button('保存草稿').trigger('click')
    expect(save).toHaveBeenCalledWith(5, [current, ...rows.map((q, i) => ({
      ...q, discount: 0.3725, issue: undefined, enabled: i < 2
    }))])
    expect(publish).not.toHaveBeenCalled()
  })

  it('在草稿中可以只填比例，不勾选任何型号', async () => {
    const { wrapper, button, save } = await open({ ...book, endpoints: [openAI], live: [], draft: [gpt] })
    expect(wrapper.get('tbody').text()).toContain('待定价')
    await button('编辑').trigger('click')
    await wrapper.get('#quote-form input[type=number]').setValue('35')
    await wrapper.get('#quote-form input[type=checkbox]').setValue(false)
    await wrapper.get('#quote-form').trigger('submit')
    save.mockResolvedValue(book)
    await button('保存草稿').trigger('click')
    expect(save).toHaveBeenCalledWith(5, [expect.objectContaining({ discount: 0.35, enabled: false })])
  })

  it('优先显示生效报价，可切换两种接入方式，查看和取消编辑不写入', async () => {
    const { wrapper, button, save, publish } = await open()
    expect(button('当前生效 2').attributes('aria-pressed')).toBe('true')
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    expect(wrapper.text()).not.toContain('待指定模型')
    await button('官方 API Key 1').trigger('click')
    expect(wrapper.get('tbody').text()).toContain('90%')
    expect(wrapper.get('tbody').text()).not.toContain('Pro')
    await button('订阅账号 1').trigger('click')
    expect(wrapper.get('tbody').text()).toContain('23.81%')
    await button('编辑').trigger('click')
    await wrapper.get('#quote-form input[type=number]').setValue('42')
    await button('取消').trigger('click')
    expect(wrapper.get('tbody').text()).toContain('23.81%')
    expect(save).not.toHaveBeenCalled()
    expect(publish).not.toHaveBeenCalled()
  })

  it('按模式、渠道和型号编辑已存在的草稿，保留未发布修改和参考价，保存后还要确认发布', async () => {
    const pending = { ...draft, discount: 0.25 }
    const changed = { ...draft, discount: 0.33 }
    const rows = [incomplete, api, pending]
    const { wrapper, button, save, publish } = await open({ ...book, draft: rows })
    save.mockResolvedValue({ ...book, revision: 6, draft: [incomplete, api, changed] })
    publish.mockResolvedValue({ ...book, revision: 7, published_revision: 7, draft: [incomplete, api, changed], live: [changed, api] })
    await button('订阅账号 1').trigger('click')
    await button('编辑草稿').trigger('click')
    const percent = wrapper.get<HTMLInputElement>('#quote-form input[type=number]')
    expect(percent.element.value).toBe('25')
    expect(wrapper.get('#quote-form').text()).toContain('1.6 元人民币')
    await percent.setValue('33')
    await wrapper.get('#quote-form').trigger('submit')
    expect(button('报价草稿 3').attributes('aria-pressed')).toBe('true')
    expect(button('发布报价').attributes('disabled')).toBeDefined()
    expect(wrapper.get('.publish-guide').text()).toContain('步骤 1 / 2')
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    expect(guard.mock.calls[0][0]()).toBe(false)
    expect(confirm).toHaveBeenCalledOnce()
    await button('保存草稿').trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledWith(5, [incomplete, api, changed])
    expect(wrapper.get('.publish-guide').text()).toContain('步骤 2 / 2')
    expect(guard.mock.calls[0][0]()).toBe(true)
    await button('当前生效 2').trigger('click')
    expect(wrapper.get('tbody').text()).toContain('23.81%')
    await button('报价草稿 3').trigger('click')
    await button('发布报价').trigger('click')
    expect(wrapper.text()).toContain('23.81% → 33%')
    expect(publish).not.toHaveBeenCalled()
    await button('确认发布').trigger('click')
    await flushPromises()
    expect(publish).toHaveBeenCalledWith(6)
    expect(button('当前生效 2').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('tbody').text()).toContain('33.00%')
  })

  it('搜索单个型号后修改整个订阅类型，保留其他系列、API 价格、型号基价和启用状态', async () => {
    const second = { ...subscription, model: 'model-2', base: { ...api.base!, output: 8 } }
    const inactive = { ...subscription, model: 'model-3', enabled: false }
    const other = { ...subscription, channel: 'B', discount: 0.6696 }
    const rows = [api, other, second, inactive, subscription]
    const { wrapper, button, save } = await open({ ...book, draft: rows, live: [subscription, api, second, other] })
    await button('订阅账号 2').trigger('click')
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    expect(wrapper.find('[aria-label="筛选渠道"]').exists()).toBe(false)
    await wrapper.get('input[type=search]').setValue('model-2')
    await button('编辑').trigger('click')
    expect(wrapper.get('#quote-form').text()).toContain('3 个型号')
    expect(wrapper.find('#quote-form input[type=checkbox]').exists()).toBe(false)
    await wrapper.get('#quote-form input[type=number]').setValue('61.01')
    await wrapper.get('#quote-form').trigger('submit')
    expect(wrapper.get('tbody').text()).toContain('61.01%')
    save.mockResolvedValue(book)
    await button('保存草稿').trigger('click')
    expect(save).toHaveBeenCalledWith(5, [api, other, ...[second, inactive, subscription].map(q => ({ ...q, discount: 0.6101 }))])
  })

  it('无生效报价时直接打开草稿，显示未补全的报价', async () => {
    const { wrapper, button } = await open({ ...book, live: [], draft: [incomplete] })
    expect(button('报价草稿 1').attributes('aria-pressed')).toBe('true')
    expect(wrapper.text()).toContain('待指定模型')
    expect(button('发布报价').attributes('disabled')).toBeDefined()
  })

  it('草稿行已删除时可从生效价恢复，版本冲突不会丢弃未保存修改', async () => {
    const { wrapper, button, save } = await open({ ...book, draft: [api] })
    save.mockRejectedValue(new Error('报价已被其他管理员更新'))
    await button('编辑草稿').trigger('click')
    await wrapper.get('#quote-form').trigger('submit')
    await button('保存草稿').trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledWith(5, [subscription, api])
    expect(wrapper.get('[role=alert]').text()).toContain('已被其他管理员更新')
    expect(wrapper.text()).toContain('有未保存的修改')
    expect(button('发布报价').attributes('disabled')).toBeDefined()
  })

  it('同一生效价有多个未勾选的草稿时不替管理员选择', async () => {
    const disabled = { ...draft, enabled: false }
    const { wrapper, button } = await open({ ...book, draft: [api, disabled, { ...disabled, discount: 0.5 }] })
    await button('编辑草稿').trigger('click')
    expect(wrapper.find('#quote-form').exists()).toBe(false)
    expect(wrapper.get('[role=alert]').text()).toContain('有多条')
    expect(button('报价草稿 2').attributes('aria-pressed')).toBe('true')
  })

  it('待定价的 Azure API 渠道提供一键批量定价入口并勾选已匹配型号', async () => {
    const azureEndpoint = {
      platform: 'anthropic' as const,
      base_url: 'https://{resource}.services.ai.azure.com/anthropic',
      official: true,
      dynamic: true,
      provider: 'azure'
    }
    const azClaude1: SupplyQuote = {
      mode: 'api', channel: 'Azure Claude', model: 'claude-sonnet-5', platform: 'anthropic', auth: 'key',
      base_url: azureEndpoint.base_url, discount: null, enabled: false, issue: '请核对美元折扣',
      base: { input: 2, output: 10, cache_read: 0.2, cache_write: 2.5 }
    }
    const azClaude2: SupplyQuote = { ...azClaude1, model: 'claude-opus-5' }
    const { wrapper, button, save } = await open({
      ...book,
      endpoints: [azureEndpoint, { platform: 'gemini', base_url: api.base_url, official: true }],
      live: [api],
      draft: [api, azClaude1, azClaude2]
    })
    expect(wrapper.text()).toContain('有 1 个 API 渠道待定价')
    expect(wrapper.text()).toContain('Azure Claude（2 个型号）')
    await button('设置 Azure Claude 渠道价格').trigger('click')
    await wrapper.get('#quote-form input[type=number]').setValue('78')
    await wrapper.get('#quote-form').trigger('submit')
    save.mockResolvedValue(book)
    await button('保存草稿').trigger('click')
    expect(save).toHaveBeenCalledWith(5, [
      api,
      expect.objectContaining({ channel: 'Azure Claude', model: 'claude-sonnet-5', discount: 0.78, enabled: true }),
      expect.objectContaining({ channel: 'Azure Claude', model: 'claude-opus-5', discount: 0.78, enabled: true })
    ])
  })
})
