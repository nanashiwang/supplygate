import { describe, expect, it } from 'vitest'
import { distribution, usageDemo, type Metric } from '../usageDemo'

const metrics: Metric[] = ['requests', 'cost', 'tokens']
const noon = new Date('2026-12-23T04:00:00.000Z') // 12:00:00 Beijing

describe('平台用量示例', () => {
  it('按北京时间跨年，历史自然日固定不变，零点首小时自动回退昨天', () => {
    const before = usageDemo(new Date('2026-12-31T15:59:59Z')) // 23:59:59 CST
    const midnight = usageDemo(new Date('2026-12-31T16:00:00Z')) // 00:00:00 CST
    const afterOneHour = usageDemo(new Date('2026-12-31T17:00:00Z')) // 01:00:00 CST
    expect(midnight.days).toHaveLength(14)
    expect(midnight.days[0].date).toBe('2026-12-19')
    expect(midnight.days[13].date).toBe('2027-01-01')
    expect(midnight.clock).toBe('00:00:00')
    expect(midnight.defaultIndex).toBe(12)
    expect(afterOneHour.defaultIndex).toBe(13)
    expect(before.days[12].rows).toEqual(midnight.days[11].rows)
    expect(midnight.summary.rpm).toBeGreaterThan(0)
    expect(midnight.summary.tpm).toBeGreaterThan(0)
    expect(midnight.summary.accounts).toBeGreaterThan(250)
    for (const metric of metrics) {
      const days = distribution(midnight, metric, 'model')
      expect(days[13].sum).toBe(0)
      expect(days[13].segments.every(part => part.share === 0 && part.change === null)).toBe(true)
      expect(midnight.summary[metric]).toBe(0)
    }
  })

  it('全天秒级单调递增且同刻确定，每 3 秒可见增长并实时波动 RPM/TPM 与在线账号', () => {
    const baseMs = Date.parse('2026-12-23T10:00:00.000Z') // 18:00:00 CST
    expect(usageDemo(new Date(baseMs))).toEqual(usageDemo(new Date(baseMs)))

    let prev = usageDemo(new Date(baseMs))
    const rpms = new Set<number>([Math.round(prev.summary.rpm * 10)])
    const tpms = new Set<number>([Math.round(prev.summary.tpm)])
    for (let step = 1; step <= 10; step++) {
      const next = usageDemo(new Date(baseMs + step * 3000))
      for (const metric of metrics) {
        expect(next.summary[metric]).toBeGreaterThan(prev.summary[metric])
        for (let i = 0; i < prev.days[13].rows.length; i++) {
          expect(next.days[13].rows[i][metric]).toBeGreaterThanOrEqual(prev.days[13].rows[i][metric])
        }
      }
      rpms.add(Math.round(next.summary.rpm * 10))
      tpms.add(Math.round(next.summary.tpm))
      prev = next
    }
    expect(rpms.size).toBeGreaterThan(4)
    expect(tpms.size).toBeGreaterThan(4)

    const night = usageDemo(new Date('2026-12-22T20:00:00.000Z')) // 04:00:00 CST
    const afternoon = usageDemo(new Date('2026-12-23T08:00:00.000Z')) // 16:00:00 CST
    expect(afternoon.summary.rpm).toBeGreaterThan(night.summary.rpm * 2)
    expect(afternoon.summary.accounts).not.toBe(night.summary.accounts)
  })

  it('今日累计与图表对齐，日内占比、较昨日同期和三指标涨跌幅均动态分化且无 19 天循环', () => {
    const morning = usageDemo(new Date('2026-12-23T01:00:00.000Z')) // 09:00 CST
    const evening = usageDemo(new Date('2026-12-23T13:00:00.000Z')) // 21:00 CST
    const yesterdaySameTime = usageDemo(new Date('2026-12-22T13:00:00.000Z'))
    expect(evening.days[13].previous).toEqual(yesterdaySameTime.days[13].rows)

    for (const metric of metrics) {
      const sumToday = evening.days[13].rows.reduce((n, r) => n + r[metric], 0)
      expect(evening.summary[metric]).toBe(sumToday)
    }

    const morningDist = distribution(morning, 'cost', 'model')[13]
    const eveningDist = distribution(evening, 'cost', 'model')[13]
    expect(eveningDist.segments[0].share).not.toBeCloseTo(morningDist.segments[0].share, 4)
    expect(eveningDist.segments[0].change).not.toBeCloseTo(morningDist.segments[0].change!, 3)

    const costChange = distribution(evening, 'cost', 'model')[13].segments[0].change!
    const reqChange = distribution(evening, 'requests', 'model')[13].segments[0].change!
    const tokChange = distribution(evening, 'tokens', 'model')[13].segments[0].change!
    expect(new Set([costChange.toFixed(3), reqChange.toFixed(3), tokChange.toFixed(3)]).size).toBe(3)

    const nineteenDaysLater = usageDemo(new Date('2027-01-11T04:00:00.000Z'))
    expect(nineteenDaysLater.days[12].rows).not.toEqual(usageDemo(noon).days[12].rows)
  })

  it.each(metrics)('切换维度后 %s 每日总量、占比、厂商汇总和日变化一致', metric => {
    const demo = usageDemo(noon)
    const model = distribution(demo, metric, 'model')
    const vendor = distribution(demo, metric, 'vendor')
    for (const [index, day] of model.entries()) {
      expect(day.sum).toBe(vendor[index].sum)
      expect(day.segments.length).toBeGreaterThan(vendor[index].segments.length)
      for (const group of [day, vendor[index]]) {
        expect(group.segments.reduce((n, p) => n + p.value, 0)).toBe(group.sum)
        expect(group.segments.reduce((n, p) => n + p.share, 0)).toBeCloseTo(1, 10)
      }
      for (const segment of vendor[index].segments) {
        const forVendor = (rows: typeof demo.days[number]['rows']) =>
          rows.filter(r => r.vendor === segment.name).reduce((n, row) => n + row[metric], 0)
        expect(segment.value).toBe(forVendor(demo.days[index].rows))
        expect(segment.change).toBeCloseTo(segment.value / forVendor(demo.days[index].previous) - 1)
      }
    }
  })
})
