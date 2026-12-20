import { describe, expect, it } from 'vitest'
import { csvCell, exactUSD, reportTime, usd } from '../supplyOperations'

describe('provider report formats', () => {
  it('keeps low-value requests visible and full precision available', () => {
    expect(usd(0)).toBe('$0.00')
    expect(usd(0.0000001234)).toBe('$0.0000001234')
    expect(usd(1234.56789)).toBe('$1,234.5679')
    expect(exactUSD(1234.567891)).toBe('$1,234.567891')
  })

  it('uses the billing timezone even for historical month boundaries', () => {
    expect(reportTime('2026-11-30T16:00:01.000Z', 'Asia/Shanghai')).toBe('2026-12-01 00:00:01')
    expect(reportTime(null, 'UTC')).toBe('—')
  })

  it('preserves amounts and quotes untrusted spreadsheet cells', () => {
    expect(csvCell(-0.031)).toBe('-0.031')
    expect(csvCell('a,b"c')).toBe('"a,b""c"')
    for (const value of ['=3', ' +1', '-1', '@user', '\ttext', '\n1,2']) {
      expect(csvCell(value).startsWith('"\'')).toBe(true)
    }
  })
})
