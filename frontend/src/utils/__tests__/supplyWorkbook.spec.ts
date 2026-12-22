import { describe, expect, it } from 'vitest'
import { utils, write, type WorkSheet } from 'xlsx'
import { additions, parseSupplyWorkbook } from '../supplyWorkbook'

function workbook(edit?: (api: WorkSheet, subscription: WorkSheet) => void): ArrayBuffer {
  const book = utils.book_new()
  const api = utils.aoa_to_sheet([
    ['示例'], [], [], [],
    ['', '厂商或渠道', '模型', '最高报价比例', '官方消耗基数', '结算价（人民币元）'],
    [1, 'OpenAI（小额）', 'demo-1', 0.375, '1 美元', 9],
    [2, '示例服务商', 'demo-2', 0.25, '1 元人民币', 0.29]
  ])
  const subscription = utils.aoa_to_sheet([
    [], [], [], [],
    ['', '平台', '模型系列', '报价条件', '结算价（元 / 美元）'],
    [1, '示例订阅', '示例系列', '需审核', 12.34],
    [2, '示例订阅', '示例系列', '另一项条件', 16]
  ])
  edit?.(api, subscription)
  utils.book_append_sheet(book, api, '模型报价')
  utils.book_append_sheet(book, subscription, '平台结算价')
  utils.book_append_sheet(book, api, '历史报价')
  return write(book, { type: 'array', bookType: 'xlsx' })
}

describe('报价表导入', () => {
  it('仅将两张报价表的原值加入未启用草稿。不同基数的人民币列均只供核对', async () => {
    const rows = await parseSupplyWorkbook(workbook())
    expect(rows).toHaveLength(4)
    expect(rows.every(q => !q.enabled && !q.base && !q.manual)).toBe(true)
    expect(rows[0]).toMatchObject({ mode: 'api', channel: 'OpenAI（小额）', discount: 0.375,
      base_url: 'https://api.openai.com/v1', reference_unit: 'USD', reference_cny: 9 })
    expect(rows[1]).toMatchObject({ mode: 'api', discount: 0.25, base_url: '', platform: '', reference_unit: 'CNY', reference_cny: 0.29 })
    expect(rows[2]).toMatchObject({ mode: 'subscription', condition: '需审核', family: '示例系列', model: '',
      discount: null, reference_cny: 12.34, reference_unit: 'USD', base_url: '' })
    expect(rows[3].condition).toBe('另一项条件')
  })

  it('重复导入不覆盖已核价的比例、已补全的订阅模型或管理员修改的启用状态', async () => {
    const incoming = await parseSupplyWorkbook(workbook())
    const existing = [
      { ...incoming[0], condition: '另行确认', discount: 0.99, enabled: true },
      { ...incoming[2], model: 'real-model', discount: 0.125 }
    ]
    const rows = additions(existing, incoming)
    expect(rows).toEqual([incoming[1], incoming[3]])
    expect(existing[0]).toMatchObject({ enabled: true, discount: 0.99 })
    expect(additions(existing.concat(rows), incoming)).toEqual([])
  })

  it('拒绝重复渠道型号、错位表头或公式，不能以缓存结果代替折扣', async () => {
    await expect(parseSupplyWorkbook(workbook(api => {
      api.B7.v = api.B6.v
      api.C7.v = api.C6.v
    }))).rejects.toThrow('重复')
    await expect(parseSupplyWorkbook(workbook(api => { api.D5.v = '其他' }))).rejects.toThrow('表头')
    await expect(parseSupplyWorkbook(workbook(api => { api.D6.f = '1/2' }))).rejects.toThrow('原始值')
  })

  it.each([0, -1, 1.25, 0.11111, '50%'])('不猜测或舍入无效折扣 %s', async discount => {
    await expect(parseSupplyWorkbook(workbook(api => {
      api.D6 = { t: typeof discount === 'number' ? 'n' : 's', v: discount }
    }))).rejects.toThrow('第 6 行')
  })
})
