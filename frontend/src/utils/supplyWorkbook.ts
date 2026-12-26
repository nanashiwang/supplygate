import type { WorkSheet } from 'xlsx'
import type { SupplyQuote, SupplyProtocol } from '@/api/supplyCatalog'
import { AZURE_ANTHROPIC_ENDPOINT_TEMPLATE, AZURE_OPENAI_ENDPOINT_TEMPLATE } from '@/utils/supplyAzure'

const official: Record<string, [SupplyProtocol, string]> = {
  OpenAI: ['openai', 'https://api.openai.com/v1'],
  Anthropic: ['anthropic', 'https://api.anthropic.com'],
  'Google AI Studio': ['gemini', 'https://generativelanguage.googleapis.com'],
  'Azure OpenAI': ['openai', AZURE_OPENAI_ENDPOINT_TEMPLATE],
  'Azure Claude': ['anthropic', AZURE_ANTHROPIC_ENDPOINT_TEMPLATE]
}
const apiHeaders = ['厂商或渠道', '模型', '最高报价比例', '官方消耗基数', '结算价（人民币元）']

// Subscription rates are maintained once per series in the admin editor.
// Never recreate vendor tiers from the external platform comparison sheet.
export async function parseSupplyWorkbook(bytes: ArrayBuffer): Promise<SupplyQuote[]> {
  if (!bytes.byteLength || bytes.byteLength > 4 * 1024 * 1024) throw new Error('请选择 4 MB 以内的报价表')
  const xlsx = await import('xlsx')
  const name = '模型报价'
  const book = xlsx.read(bytes, { type: 'array', sheets: [name], cellHTML: false, cellFormula: true, sheetRows: 2006 })
  const sheet = book.Sheets[name]
  if (!sheet) throw new Error('未找到「模型报价」工作表。订阅账号请在定价设置中按类型维护。')
  const rows: SupplyQuote[] = []
  const range = xlsx.utils.decode_range(sheet['!fullref'] || sheet['!ref'] || 'A1')
  if (range.e.r >= 2005) throw new Error('每张表最多读取 2000 行报价')
  const values = (index: number) => apiHeaders.map((_, i) => readCell(sheet, xlsx.utils.encode_cell({ r: index, c: i + 1 })))
  if (!values(4).every((v, i) => v === apiHeaders[i])) throw new Error(name + '第 5 行表头不匹配，请检查是否为报价汇总格式')
  for (let i = 5; i <= range.e.r; i++) {
    const data = values(i)
    if (data.every(v => v === '')) continue
    const [channel, model, discount, unit, cny] = data
    if (typeof channel !== 'string' || !channel || typeof model !== 'string' || !model ||
      typeof cny !== 'number' || !Number.isFinite(cny) || cny < 0 ||
      typeof discount !== 'number' || !Number.isFinite(discount) || discount <= 0 || discount > 1 ||
      Math.abs(discount * 1e4 - Math.round(discount * 1e4)) > 1e-8 ||
      !['1 美元', '1 元人民币'].includes(String(unit))) {
      throw new Error(name + '第 ' + (i + 1) + ' 行格式有误，请检查渠道、型号、比例和单位')
    }
    const provider = channel.replace(/^OpenAI[（(](大额|小额)[）)]$/, 'OpenAI')
    const [platform, base_url] = Object.prototype.hasOwnProperty.call(official, provider) ? official[provider] : ['', ''] as const
    rows.push({ mode: 'api', channel, model, discount, enabled: false, platform, base_url, auth: 'key',
      reference_cny: cny, reference_unit: unit === '1 美元' ? 'USD' : 'CNY' })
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
  const parts = [q.mode, q.channel, q.model]
  return JSON.stringify(parts.map(v => v.trim().toLowerCase()))
}

// The import is additive: preserve existing approvals, edited model IDs, and
// manually reviewed rates. A repeat import can never re-enable an old quote.
export function additions(existing: SupplyQuote[], incoming: SupplyQuote[]) {
  const known = new Set(existing.map(importKey))
  return incoming.filter(q => !known.has(importKey(q))).map(q => ({ ...q, enabled: false }))
}
