import { describe, expect, it } from 'vitest'
import { emptyReportPoint, fillReport, formatAmount, offsetDay, reportDates, timeBuckets } from '@/utils/supplierReport'

describe('supplier report dates', () => {
  it('counts both endpoints, including leap days, without converting to browser time', () => {
    expect(offsetDay('2028-03-01', -1)).toBe('2028-02-29')
    expect(reportDates('2028-02-01', '2028-03-02')).toHaveLength(31)
    expect(reportDates('2026-12-31', '2027-01-01')).toEqual(['2026-12-31', '2027-01-01'])
    expect(reportDates('2026-03-08', '2026-03-08')).toEqual(['2026-03-08'])
  })

  it('rejects invalid, reversed, missing, and overlong ranges', () => {
    for (const [start, end] of [
      ['2026-01-01', '2026-02-01'],
      ['2026-03-01', '2026-02-01'],
      ['2026-02-29', '2026-03-01'],
      ['', '2026-01-01'],
      ['invalid', 'invalid']
    ]) expect(reportDates(start, end)).toEqual([])
  })

  it('uses the observation day in the server offset even at midnight', () => {
    const stamp = '2026-01-01T00:01:10.234+08:00'
    const minute = timeBuckets(stamp, 'hour')
    expect(minute).toHaveLength(60)
    expect(minute[0]).toBe('23:02')
    expect(minute.at(-1)).toBe('00:01')
    const hourly = timeBuckets(stamp, 'day')
    expect(hourly).toHaveLength(24)
    expect(hourly[0]).toBe('2025-12-31 01:00')
    expect(hourly.at(-1)).toBe('2026-01-01 00:00')
    expect(timeBuckets(stamp, 'week')).toEqual(reportDates('2025-12-26', '2026-01-01'))
  })

  it('fills only missing days, preserves amount precision and keeps the input unmodified', () => {
    const days = reportDates('2026-04-29', '2026-05-01')
    const row = { ...emptyReportPoint(days[1]), requests: 1, settlement: 0.00291 }
    const report = fillReport(days, [row, emptyReportPoint('2026-03-01')])
    expect(report.map(p => p.date)).toEqual(days)
    expect(report.map(p => p.requests)).toEqual([0, 1, 0])
    expect(formatAmount(report[1].settlement)).toBe('$0.00291')
    expect(formatAmount(0.0000000123)).toBe('$0.0000000123')
    expect(row.settlement).toBe(0.00291)
  })
})
