import { offsetDay } from '@/utils/supplierReport'
import { reportTime } from '@/utils/supplyOperations'

export type Metric = 'cost' | 'requests' | 'tokens'
export type Grouping = 'model' | 'vendor'
interface Usage extends Record<Metric, number> {
  model: string
  vendor: string
}

// Standalone examples only. Costs are integer cents, never quote or settlement inputs.
const examples: Usage[] = [
  { model: 'gpt-6.3-astra', vendor: 'OpenAI', requests: 82000, tokens: 294000000, cost: 435000 },
  { model: 'claude-sonnet-5', vendor: 'Anthropic', requests: 51000, tokens: 171000000, cost: 251000 },
  { model: 'gemini-4-neon', vendor: 'Google', requests: 49000, tokens: 186000000, cost: 158000 },
  { model: 'gpt-6.2-sol', vendor: 'OpenAI', requests: 38000, tokens: 122000000, cost: 113000 },
  { model: 'claude-opus-5-5', vendor: 'Anthropic', requests: 13000, tokens: 55000000, cost: 96000 },
  { model: 'gemini-3.8-flash', vendor: 'Google', requests: 41000, tokens: 96000000, cost: 43000 }
]
const palette = ['#3269ed', '#0eae82', '#f7973b', '#26b6d2', '#9265e8', '#ea6388']
const dailyVolume = [94, 86, 118, 73, 124, 141, 102, 87, 112, 135, 93, 154, 137, 164, 117, 129, 79, 95, 128]
const minutesPerDay = 1440
const dayCount = 14

function sampleDay(date: string, fraction = 1) {
  // Anchor the pattern to a Beijing calendar date so past days stay put on reload.
  const day = Math.floor(Date.parse(date) / 86400000)
  const scale = dailyVolume[day % dailyVolume.length] / 100
  return examples.map((example, i) => {
    const factor = fraction * scale * (1 + 0.31 * Math.sin(day * (i + 1) + i))
    return {
      model: example.model,
      vendor: example.vendor,
      cost: Math.round(example.cost * factor),
      requests: Math.round(example.requests * factor),
      tokens: Math.round(example.tokens * factor)
    }
  })
}

function total(rows: Usage[], metric: Metric) {
  return rows.reduce((sum, row) => sum + row[metric], 0)
}

export function usageDemo(now: Date) {
  const stamp = reportTime(now.toISOString(), 'Asia/Shanghai')
  const today = stamp.slice(0, 10)
  const minutes = Number(stamp.slice(11, 13)) * 60 + Number(stamp.slice(14, 16))
  const fraction = minutes / minutesPerDay
  const days = Array.from({ length: dayCount }, (_, i) => {
    const date = offsetDay(today, i - (dayCount - 1))
    return { date, rows: sampleDay(date, date === today ? fraction : 1) }
  })
  const yesterday = days[dayCount - 2]
  const yesterdayToNow = sampleDay(yesterday.date, fraction)
  // Compare the partial day with the same interval yesterday. The 24-hour
  // window consists of the rest of yesterday plus the elapsed part of today.
  const last24 = (metric: Metric) => total(yesterday.rows, metric)
    - total(yesterdayToNow, metric) + total(days[dayCount - 1].rows, metric)
  const requests = last24('requests')
  const tokens = last24('tokens')
  const summary = {
    requests, cost: last24('cost'), tokens,
    rpm: requests / minutesPerDay, tpm: tokens / minutesPerDay, accounts: 328
  }
  return {
    summary,
    days: days.map((day, i) => ({
      ...day,
      previous: day.date === today ? yesterdayToNow : days[i - 1]?.rows ?? sampleDay(offsetDay(day.date, -1))
    }))
  }
}

export function distribution(demo: ReturnType<typeof usageDemo>, metric: Metric, group: Grouping) {
  const names = [...new Set(examples.map(item => item[group]))]
  return demo.days.map(day => {
    const sum = total(day.rows, metric)
    const segments = names.map((name, i) => {
      const value = total(day.rows.filter(row => row[group] === name), metric)
      const before = total(day.previous.filter(row => row[group] === name), metric)
      return {
        name, value, color: palette[i], share: sum ? value / sum : 0,
        change: before ? (value - before) / before : null
      }
    })
    return { date: day.date, sum, segments }
  })
}

export type UsageDay = ReturnType<typeof distribution>[number]
