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
const weekdayScale = [0.82, 0.99, 1.06, 1.09, 1.07, 1.03, 0.86] // Sun..Sat
const tau = Math.PI * 2
const minutesPerDay = 1440
const secondsPerDay = 86400
const earlyDayFallbackSeconds = 3600
const dayCount = 14

type Harmonic = readonly [k: number, cos: number, sin: number]

// Beijing-time diurnal rate r(u) = 1 + sum(a*cos(2πku) + b*sin(2πku)),
// integrated analytically over [0, u] so F(0)=0, F(1)=1, and F'(u)=r(u)>0 everywhere.
// Quiet trough ~0.46x around 04:00; afternoon/evening peak ~1.38x around 15:00-18:00.
const baseHarmonics: Harmonic[] = [
  [1, -0.28, -0.32],
  [2, 0.05, -0.08],
  [3, 0.03, 0.05]
]

function hash01(seed: number): number {
  let x = (seed | 0) + 0x9e3779b9
  x = Math.imul(x ^ (x >>> 16), 0x21f0aaad)
  x = Math.imul(x ^ (x >>> 15), 0x735a2d97)
  return ((x ^ (x >>> 15)) >>> 0) / 4294967296
}

function signedNoise(seed: number): number {
  return hash01(seed) * 2 - 1
}

function evalCurve(u: number, harmonics: readonly Harmonic[]) {
  let rate = 1
  let cumulative = u
  for (const [k, a, b] of harmonics) {
    const w = tau * k
    const angle = w * u
    rate += a * Math.cos(angle) + b * Math.sin(angle)
    cumulative += (a * Math.sin(angle) + b * (1 - Math.cos(angle))) / w
  }
  return { rate, cumulative: Math.max(0, Math.min(1, cumulative)) }
}

function metricHarmonics(day: number, modelIndex: number, metricIndex: number): Harmonic[] {
  const m = day * 53 + modelIndex * 19
  const s = day * 97 + modelIndex * 31 + metricIndex * 13
  // Worst-case perturbation amplitude * sqrt(2) <= 0.342 < min(baseHarmonics) ~0.46,
  // guaranteeing strictly positive instantaneous rate r(u) > 0.11 at every second.
  return [
    ...baseHarmonics,
    [1, 0.030 * signedNoise(m + 1) + 0.012 * signedNoise(s + 1), 0.030 * signedNoise(m + 2) + 0.012 * signedNoise(s + 2)],
    [2, 0.020 * signedNoise(m + 3) + 0.008 * signedNoise(s + 3), 0.020 * signedNoise(m + 4) + 0.008 * signedNoise(s + 4)],
    [3, 0.014 * signedNoise(m + 5) + 0.006 * signedNoise(s + 5), 0.014 * signedNoise(m + 6) + 0.006 * signedNoise(s + 6)],
    [6, 0.012 * signedNoise(m + 7), 0.012 * signedNoise(m + 8)],
    // Integer high-frequency harmonics (120s, 36s, ~17s periods) produce live RPM/TPM
    // breathing and varied tick increments while preserving exact F(0)=0 and F(1)=1.
    [720, 0.032 * signedNoise(day * 17 + 1) + 0.016 * signedNoise(s + 11), 0.032 * signedNoise(day * 17 + 2) + 0.016 * signedNoise(s + 12)],
    [2400, 0.036 * signedNoise(day * 23 + 1) + 0.016 * signedNoise(s + 13), 0.036 * signedNoise(day * 23 + 2) + 0.016 * signedNoise(s + 14)],
    [5000, 0.026 * signedNoise(day * 29 + 1) + 0.014 * signedNoise(s + 15), 0.026 * signedNoise(day * 29 + 2) + 0.014 * signedNoise(s + 16)]
  ]
}

function dayTotals(date: string) {
  // Anchor the pattern to a Beijing calendar date so completed days stay put on reload.
  const utc = Date.parse(date + 'T00:00:00Z')
  const day = Math.floor(utc / 86400000)
  const weekday = new Date(utc).getUTCDay()
  const dayScale = weekdayScale[weekday]
    * (0.86 + 0.30 * hash01(day * 37 + 11))
    * (1 + 0.07 * Math.sin(day * 0.23))
  return {
    day,
    rows: examples.map((example, i) => {
      const modelFactor = dayScale * (1 + 0.24 * signedNoise(day * 67 + i * 29 + 3))
      const tokenNoise = signedNoise(day * 79 + i * 41 + 7)
      const costNoise = signedNoise(day * 89 + i * 43 + 9)
      return {
        model: example.model,
        vendor: example.vendor,
        requests: example.requests * modelFactor,
        tokens: example.tokens * modelFactor * (1 + 0.11 * tokenNoise),
        cost: example.cost * modelFactor * (1 + 0.07 * tokenNoise + 0.07 * costNoise)
      }
    })
  }
}

function sampleDay(date: string, progress = 1) {
  const { day, rows: totals } = dayTotals(date)
  const u = Math.max(0, Math.min(1, progress))
  let rpm = 0
  let tpm = 0
  const rows: Usage[] = totals.map((row, i) => {
    if (u >= 1) {
      return {
        model: row.model,
        vendor: row.vendor,
        requests: Math.round(row.requests),
        tokens: Math.round(row.tokens),
        cost: Math.round(row.cost)
      }
    }
    const reqCurve = evalCurve(u, metricHarmonics(day, i, 0))
    const tokCurve = evalCurve(u, metricHarmonics(day, i, 1))
    const costCurve = evalCurve(u, metricHarmonics(day, i, 2))
    rpm += (row.requests * reqCurve.rate) / minutesPerDay
    tpm += (row.tokens * tokCurve.rate) / minutesPerDay
    if (u <= 0) {
      return { model: row.model, vendor: row.vendor, requests: 0, tokens: 0, cost: 0 }
    }
    return {
      model: row.model,
      vendor: row.vendor,
      requests: Math.round(row.requests * reqCurve.cumulative),
      tokens: Math.round(row.tokens * tokCurve.cumulative),
      cost: Math.round(row.cost * costCurve.cumulative)
    }
  })
  return { day, rows, rpm, tpm }
}

function liveAccounts(day: number, secondsOfDay: number): number {
  const u = secondsOfDay / secondsPerDay
  const continuousDay = day - 20000 + u
  const phaseSeconds = (day - 20000) * secondsPerDay + secondsOfDay
  const baseline = 328 + 14 * Math.sin(continuousDay * 0.41) + 8 * Math.cos(continuousDay * 0.17)
  const diurnal = 20 * (evalCurve(u, baseHarmonics).rate - 1)
  const drift = 5 * Math.sin(phaseSeconds / 47) + 3 * Math.cos(phaseSeconds / 17 + 0.7) + 1.5 * Math.sin(phaseSeconds / 7.3)
  return Math.round(baseline + diurnal + drift)
}

function total(rows: Usage[], metric: Metric) {
  return rows.reduce((sum, row) => sum + row[metric], 0)
}

export function usageDemo(now: Date) {
  const stamp = reportTime(now.toISOString(), 'Asia/Shanghai')
  const today = stamp.slice(0, 10)
  const clock = stamp.slice(11, 19)
  const secondsOfDay = Number(stamp.slice(11, 13)) * 3600
    + Number(stamp.slice(14, 16)) * 60
    + Number(stamp.slice(17, 19))
  const progress = secondsOfDay / secondsPerDay
  const days = Array.from({ length: dayCount }, (_, i) => {
    const date = offsetDay(today, i - (dayCount - 1))
    const sampled = sampleDay(date, date === today ? progress : 1)
    return { date, rows: sampled.rows, sampled }
  })
  const todayEntry = days[dayCount - 1]
  const yesterday = days[dayCount - 2]
  const yesterdayToNow = sampleDay(yesterday.date, progress).rows
  const summary = {
    requests: total(todayEntry.rows, 'requests'),
    cost: total(todayEntry.rows, 'cost'),
    tokens: total(todayEntry.rows, 'tokens'),
    rpm: todayEntry.sampled.rpm,
    tpm: todayEntry.sampled.tpm,
    accounts: liveAccounts(todayEntry.sampled.day, secondsOfDay)
  }
  return {
    today,
    clock,
    defaultIndex: secondsOfDay >= earlyDayFallbackSeconds ? dayCount - 1 : dayCount - 2,
    summary,
    days: days.map(({ date, rows }, i) => ({
      date,
      rows,
      previous: date === today ? yesterdayToNow : days[i - 1]?.rows ?? sampleDay(offsetDay(date, -1)).rows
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
