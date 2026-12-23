import type { SupplyProvider } from '@/api/admin/suppliers'

const currency = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 4 })
const fineCurrency = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 10 })
export const usd = (n: number) => n !== 0 && Math.abs(n) < 0.0001 ? fineCurrency.format(n) : currency.format(n)
export const exactUSD = (n: number) => fineCurrency.format(n)

export function providerName(row: SupplyProvider) {
  return row.login_name || row.username || row.company || row.email
}

export function reportTime(iso: string | null, timezone: string) {
  if (!iso) return '—'
  return new Intl.DateTimeFormat('sv-SE', {
    timeZone: timezone === 'Local' ? undefined : timezone, year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23'
  }).format(new Date(iso))
}

export function statementRoute(provider: SupplyProvider, month: string) {
  return { path: '/admin/supplier-settlements', query: {
    supplier_id: provider.supplier_id, user_id: provider.user_id, period_month: month
  } }
}

export function csvCell(value: string | number): string {
  if (typeof value === 'number') return String(value)
  // Spreadsheet readers can evaluate formula prefixes even in quoted fields.
  const safe = /^\s*[=+@-]|^[\t\r\n]/.test(value) ? "'" + value : value
  return '"' + safe.replace(/"/g, '""') + '"'
}

export function downloadUsageCSV(headers: string[], rows: (string | number)[][], filename: string) {
  const csv = [headers, ...rows].map(row => row.map(csvCell).join(',')).join('\r\n')
  const url = URL.createObjectURL(new Blob(['\uFEFF', csv], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download = filename + '.csv'
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
