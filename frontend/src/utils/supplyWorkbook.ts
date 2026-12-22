import type { WorkSheet } from 'xlsx'
import type { SupplyQuote, SupplyProtocol } from '@/api/supplyCatalog'

const official: Record<string, [SupplyProtocol, string]> = {
  OpenAI: ['openai', 'https://api.openai.com/v1'],
  Anthropic: ['anthropic', 'https://api.anthropic.com'],
  'Google AI Studio': ['gemini', 'https://generativelanguage.googleapis.com']
}
const apiHeaders = ['厂商或渠道', '模型', '最高报价比例', '官方消耗基数', '结算价（人民币元）']
const subscriptionHeaders = ['平台', '模型系列', '报价条件', '结算价（元 / 美元）']

// Read only the two price sheets, never a comparison, historical or summary
// sheet. No live prices, exchange rates, URLs or formulas come from the file.
export async function parseSupplyWorkbook(bytes: ArrayBuffer): Promise<SupplyQuote[]> {
  if (!bytes.byteLength || bytes.byteLength > 4 * 1024 * 1024) throw new Error('请选择 4 MB 以内的报价表')
  const xlsx = await import('xlsx')
  const book = xlsx.read(bytes, { type: 'array', sheets: ['模型报价', '平台结算价'], cellHTML: false, cellFormula: true, sheetRows: 2006 })
  const rows: SupplyQuote[] = []
  for (const name of ['模型报价', '平台结算价']) {
    const sheet = book.Sheets[name]
    if (!sheet) continue
    const api = name === '模型报价'
    const headers = api ? apiHeaders : subscriptionHeaders
    const range = xlsx.utils.decode_range(sheet['!fullref'] || sheet['!ref'] || 'A1')
    if (range.e.r >= 2005) throw new Error('每张表最多读取 2000 行报价')
    const values = (index: number) => headers.map((_, i) => readCell(sheet, xlsx.utils.encode_cell({ r: index, c: i + 1 })))
    if (!values(4).every((v, i) => v === headers[i])) throw new Error(name + '第 5 行表头不匹配，请检查是否为报价汇总格式')
    for (let i = 5; i <= range.e.r; i++) {
      const data = values(i)
      if (data.every(v => v === '')) continue
      const [channel, model, ratioOrTerms, unit] = data
      const cny = data[api ? 4 : 3]
      const invalid = new Error(name + '第 ' + (i + 1) + ' 行格式有误，请检查渠道、型号、比例和单位')
      if (typeof channel !== 'string' || !channel || typeof model !== 'string' || !model ||
        typeof cny !== 'number' || !Number.isFinite(cny) || cny < 0) throw invalid
      if (api) {
        if (typeof ratioOrTerms !== 'number' || !Number.isFinite(ratioOrTerms) || ratioOrTerms <= 0 || ratioOrTerms > 1 ||
          Math.abs(ratioOrTerms * 1e4 - Math.round(ratioOrTerms * 1e4)) > 1e-8 ||
          !['1 美元', '1 元人民币'].includes(String(unit))) throw invalid
        const provider = channel.replace(/^OpenAI[（(](大额|小额)[）)]$/, 'OpenAI')
        const [platform, base_url] = Object.prototype.hasOwnProperty.call(official, provider) ? official[provider] : ['', ''] as const
        rows.push({ mode: 'api', channel, model, discount: ratioOrTerms, enabled: false, platform, base_url, auth: 'key',
          reference_cny: cny, reference_unit: unit === '1 美元' ? 'USD' : 'CNY' })
      } else {
        if (typeof ratioOrTerms !== 'string') throw invalid
        rows.push({ mode: 'subscription', channel, model: '', family: model, condition: ratioOrTerms, discount: null, enabled: false,
          platform: '', base_url: '', auth: 'key', reference_cny: cny, reference_unit: 'USD' })
      }
    }
  }
  if (!rows.length || rows.length > 2000) throw new Error('未找到有效报价，或报价总数超过 2000 行')
  if (new Set(rows.map(importKey)).size !== rows.length) throw new Error('表内有重复报价，请先核对')
  return rows
}

function readCell(sheet: WorkSheet, address: string): string | number {
  const cell = sheet[address]
  if (cell?.f || cell?.F || cell?.t === 'e') throw new Error('报价单元格 ' + address + ' 必须是原始值')
  const v = cell?.v ?? ''
  return typeof v === 'string' ? v.trim() : v
}

function importKey(q: SupplyQuote) {
  const parts = q.mode === 'api' ? [q.mode, q.channel, q.model] : [q.mode, q.channel, q.family || q.model, q.condition || '']
  return JSON.stringify(parts.map(v => v.trim().toLowerCase()))
}

// The import is additive: preserve existing approvals, edited model IDs, and
// manually reviewed rates. A repeat import can never re-enable an old quote.
export function additions(existing: SupplyQuote[], incoming: SupplyQuote[]) {
  const known = new Set(existing.map(importKey))
  return incoming.filter(q => !known.has(importKey(q))).map(q => ({ ...q, enabled: false }))
}
