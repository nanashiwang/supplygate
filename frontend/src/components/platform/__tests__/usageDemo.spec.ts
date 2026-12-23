import { describe, expect, it } from 'vitest'
import { distribution, usageDemo, type Metric } from '../usageDemo'

const metrics: Metric[] = ['requests', 'cost', 'tokens']
const noon = new Date('2026-12-23T04:00:00.000Z')

describe('平台用量示例', () => {
  it('按北京时间跨年，过去的完整自然日不随刷新变化', () => {
    const before = usageDemo(new Date('2026-12-31T15:59:00Z'))
    const after = usageDemo(new Date('2026-12-31T16:00:00Z'))
    expect(after.days).toHaveLength(14)
    expect(after.days[0].date).toBe('2026-12-19')
    expect(after.days[13].date).toBe('2027-01-01')
    expect(before.days[12].rows).toEqual(after.days[11].rows)
    for (const metric of metrics) {
      const days = distribution(after, metric, 'model')
      expect(days[13].sum).toBe(0)
      expect(days[13].segments.every(part => part.share === 0 && part.change === null)).toBe(true)
      expect(after.summary[metric]).toBe(days[12].sum)
    }
  })

  it('滚动 24 小时以昨天同一时刻为起点，每分钟均值基于同一份数据', () => {
    const { days, summary } = usageDemo(noon)
    const yesterday = usageDemo(new Date('2026-12-22T04:00:00Z'))
    expect(days[13].previous).toEqual(yesterday.days[13].rows)
    for (const metric of metrics) {
      const sum = (day: typeof days[number]) => day.rows.reduce((n, r) => n + r[metric], 0)
      expect(summary[metric]).toBe(sum(days[12]) + sum(days[13]) - sum(yesterday.days[13]))
    }
    expect(summary.rpm).toBe(summary.requests / 1440)
    expect(summary.tpm).toBe(summary.tokens / 1440)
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
