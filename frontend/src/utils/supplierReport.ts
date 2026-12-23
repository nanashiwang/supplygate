import type { SupplierReportPoint } from '@/api/supplier'

export { exactUSD as formatAmount } from './supplyOperations'
export const formatCount = (value: number) => value.toLocaleString('en-US')
const compactNumber = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 })
export const compact = (value: number) => value >= 10_000 ? compactNumber.format(value) : formatCount(Math.round(value))
export const formatRate = (value: number) => value.toLocaleString('en-US', {minimumFractionDigits: 1, maximumFractionDigits: 1})

// Calendar keys belong to the server's settlement timezone. Do arithmetic on
// the supplied calendar date, independent of the browser's offset and DST.
export function offsetDay(day: string, delta: number) {
  const date = new Date(day + 'T00:00:00Z')
  date.setUTCDate(date.getUTCDate() + delta)
  return date.toISOString().slice(0, 10)
}

export function reportDates(start: string, end: string, maxDays = 31) {
  const valid = (day: string) => /^\d{4}-\d{2}-\d{2}$/.test(day) && Number.isFinite(Date.parse(day)) && offsetDay(day, 0) === day
  if (!valid(start) || !valid(end) || start > end || end > offsetDay(start, maxDays - 1)) return []
  const dates: string[] = []
  for (let day = start; day <= end; day = offsetDay(day, 1)) dates.push(day)
  return dates
}

export function fillReport(keys: string[], points: SupplierReportPoint[]): SupplierReportPoint[] {
  const byDate = new Map(points.map(point => [point.date, point]))
  return keys.map(date => byDate.get(date) ?? emptyReportPoint(date))
}

export function emptyReportPoint(date: string): SupplierReportPoint {
  return {
    date, requests: 0, input_tokens: 0, output_tokens: 0, total_tokens: 0,
    cost: 0, settlement: 0, active_accounts: 0
  }
}

export function timeBuckets(observed: string, period: 'hour' | 'day' | 'week') {
  const today = observed.slice(0, 10)
  if (period === 'week') return reportDates(offsetDay(today, -6), today)
  const base = Date.parse(observed.slice(0, 16) + ':00Z')
  const hourly = period === 'day'
  const count = hourly ? 24 : 60
  return Array.from({ length: count }, (_, index) => {
    const time = new Date(base - (count - 1 - index) * (hourly ? 3600000 : 60000)).toISOString()
    return hourly ? time.slice(0, 13).replace('T', ' ') + ':00' : time.slice(11, 16)
  })
}
