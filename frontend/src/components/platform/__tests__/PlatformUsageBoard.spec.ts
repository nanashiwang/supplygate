import { nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import zh from '@/i18n/locales/zh'
import PlatformUsageBoard from '../PlatformUsageBoard.vue'

function render() {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { platformUsage: zh.platformUsage } } })
  return mount(PlatformUsageBoard, { global: { plugins: [i18n] } })
}

describe('平台用量走势看板', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T06:30:00Z')) // 14:30:00 CST
  })
  afterEach(() => vi.useRealTimers())

  it('看板顶部仅保留北京时间', () => {
    const view = render()
    expect(view.get('.live-clock').text()).toContain('14:30:00')
    expect(view.text()).not.toContain('平台用量走势')
    expect(view.text()).not.toContain('模拟数据')
    expect(view.text()).not.toContain('本页数据仅供演示')
    view.unmount()
  })

  it('白天默认展示今天并每 3 秒自动更新，点选柱形后联动', async () => {
    const view = render()
    expect(view.findAll('.measure')).toHaveLength(6)
    expect(view.findAll('.measure')[5].text()).toContain('实时在线')
    expect(view.findAll('.measure')[5].text()).not.toContain('模拟池')
    const bars = view.findAll('.day')
    expect(bars).toHaveLength(14)
    expect(bars[13].attributes('aria-pressed')).toBe('true')
    expect(view.get('.ranking-header').text()).toContain('较昨日同期')

    const beforeCost = view.findAll('.measure strong')[1].text()
    const beforeTokens = view.findAll('.measure strong')[2].text()
    const beforeTotal = view.get('.chart-note b').text()
    expect(beforeTotal).toBe(beforeCost)

    await vi.advanceTimersByTimeAsync(3000)
    await nextTick()
    expect(view.get('.live-clock').text()).toContain('14:30:03')
    expect(view.findAll('.measure strong')[1].text()).not.toBe(beforeCost)
    expect(view.findAll('.measure strong')[2].text()).not.toBe(beforeTokens)
    expect(view.get('.chart-note b').text()).not.toBe(beforeTotal)

    const summaryAfterTick = view.get('.summary').text()
    await bars[0].trigger('click')
    const value = view.get('.chart-note b').text()
    expect(view.get('.share-panel').text()).toContain('2026-12-10')
    expect(view.get('.ranking-header').text()).toContain('2026-12-10')
    expect(view.get('.share-ring strong').text()).toBe(value)
    expect(view.findAll('.rank-row')).toHaveLength(6)
    const options = view.findAll('.selectors button')
    await options[3].trigger('click')
    expect(view.findAll('.rank-row')).toHaveLength(3)
    expect(view.get('.legend').text()).toContain('Anthropic')
    expect(view.get('.chart-note b').text()).toBe(value)
    await options[1].trigger('click')
    expect(view.get('.chart-note b').text()).not.toContain('$')
    expect(view.get('.share-panel h2').text()).toContain('请求数')
    await options[2].trigger('click')
    expect(view.get('.ranking-header').text()).toContain('Token 数')
    expect(view.get('.summary').text()).toBe(summaryAfterTick)
    expect(bars[0].attributes('aria-pressed')).toBe('true')

    // 选中历史日期后，后续 3 秒心跳不会覆盖已选日期
    await vi.advanceTimersByTimeAsync(3000)
    await nextTick()
    expect(bars[0].attributes('aria-pressed')).toBe('true')
    view.unmount()
  })

  it('凌晨零点首小时自动回退展示昨天，避免空白占比', () => {
    vi.setSystemTime(new Date('2026-12-22T16:25:00Z')) // 00:25:00 CST
    const view = render()
    const bars = view.findAll('.day')
    expect(bars[12].attributes('aria-pressed')).toBe('true')
    expect(view.get('.share-panel').text()).toContain('2026-12-22')
    expect(view.get('.ranking-header').text()).toContain('较前日')
    view.unmount()
  })

  it('支持键盘切换和今天昨天快捷选择，今天比较相同时间段', async () => {
    const view = render()
    const bars = view.findAll('.day')
    await bars[13].trigger('keydown', { key: 'ArrowLeft' })
    expect(bars[12].attributes('tabindex')).toBe('0')
    await bars[12].trigger('keydown', { key: 'Home' })
    expect(bars[0].attributes('aria-pressed')).toBe('true')
    await bars[0].trigger('keydown', { key: 'End' })
    expect(bars[13].attributes('aria-pressed')).toBe('true')
    const buttons = view.findAll('.ranking button')
    await buttons[0].trigger('click')
    expect(view.get('.ranking-header').text()).toContain('较前日')
    await buttons[1].trigger('click')
    expect(view.get('.ranking-header').text()).toContain('较昨日同期')
    expect(view.get('.share-panel').text()).toContain('2026-12-23')
    expect(view.findAll('.day[aria-pressed="true"]')).toHaveLength(1)
    view.unmount()
  })
})
