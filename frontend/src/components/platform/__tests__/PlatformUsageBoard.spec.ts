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
    vi.setSystemTime(new Date('2026-12-23T06:30:00Z'))
  })
  afterEach(() => vi.useRealTimers())

  it('标明模拟数据，默认展示昨天，点选柱形后占比、排行和日期联动', async () => {
    const view = render()
    expect(view.get('.demo-label').text()).toBe('模拟数据')
    expect(view.get('.board-heading').text()).toContain('不代表平台实际用量或用户收益')
    expect(view.findAll('.measure')).toHaveLength(6)
    const bars = view.findAll('.day')
    expect(bars).toHaveLength(14)
    expect(bars[12].attributes('aria-pressed')).toBe('true')
    const summary = view.get('.summary').text()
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
    expect(view.get('.summary').text()).toBe(summary)
    expect(bars[0].attributes('aria-pressed')).toBe('true')
    view.unmount()
  })

  it('支持键盘切换和今天昨天快捷选择，今天比较相同时间段', async () => {
    const view = render()
    const bars = view.findAll('.day')
    await bars[12].trigger('keydown', { key: 'ArrowLeft' })
    expect(bars[11].attributes('tabindex')).toBe('0')
    await bars[11].trigger('keydown', { key: 'Home' })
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
