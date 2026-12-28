import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh'
import { defaultSiteName } from '@/utils/siteName'
import { useAdminSettingsStore, useAuthStore } from '@/stores'
import AppSidebar from '../AppSidebar.vue'

const componentPath = resolve(dirname(fileURLToPath(import.meta.url)), '../AppSidebar.vue')
const componentSource = readFileSync(componentPath, 'utf8')
const stylePath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../style.css')
const styleSource = readFileSync(stylePath, 'utf8')

async function renderSidebar(role: 'admin' | 'user' | 'key_admin') {
  const pinia = createPinia()
  useAuthStore(pinia).$patch({ user: { role } })
  vi.spyOn(useAdminSettingsStore(pinia), 'fetch').mockResolvedValue(undefined)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: {} }]
  })
  await router.push('/platform-usage')
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
  return mount(AppSidebar, {
    global: {
      plugins: [pinia, router, i18n],
      stubs: { AccountMenu: true, BrandMark: true, VersionBadge: true }
    }
  })
}

describe('AppSidebar custom SVG styles', () => {
  it('does not override uploaded SVG fill or stroke colors', () => {
    expect(componentSource).toContain('.sidebar-svg-icon {')
    expect(componentSource).toContain('color: currentColor;')
    expect(componentSource).toContain('display: block;')
    expect(componentSource).not.toContain('stroke: currentColor;')
    expect(componentSource).not.toContain('fill: none;')
  })
})

describe('AppSidebar header styles', () => {
  it.each(['user', 'admin'] as const)('shows only the site name beside the logo (%s)', async (role) => {
    const sidebar = await renderSidebar(role)
    expect(sidebar.get('.sidebar-brand').text()).toBe(defaultSiteName)
    expect(sidebar.find('.sidebar-header .workspace-caption').exists()).toBe(false)
    sidebar.unmount()
  })

  it('does not clip the version badge dropdown', () => {
    const sidebarHeaderBlockMatch = styleSource.match(/\.sidebar-header\s*\{[\s\S]*?\n {2}\}/)
    const sidebarBrandBlockMatch = componentSource.match(/\.sidebar-brand\s*\{[\s\S]*?\n\}/)

    expect(sidebarHeaderBlockMatch).not.toBeNull()
    expect(sidebarBrandBlockMatch).not.toBeNull()
    expect(sidebarHeaderBlockMatch?.[0]).not.toContain('@apply overflow-hidden;')
    expect(sidebarBrandBlockMatch?.[0]).not.toContain('overflow: hidden;')
  })
})

describe('侧栏底部', () => {
  it.each(['user', 'admin'] as const)('%s 的侧栏底部只保留账号菜单', async (role) => {
    const sidebar = await renderSidebar(role)
    expect(sidebar.find('.sidebar-bottom > account-menu-stub:only-child').exists()).toBe(true)
    expect(sidebar.find('.sidebar-header version-badge-stub').exists()).toBe(role === 'admin')
    sidebar.unmount()
  })
})

describe('管理员导航', () => {
  it('在运营概览下方高亮平台用量走势，保留独立的真实平台统计', async () => {
    const sidebar = await renderSidebar('admin')
    const operations = sidebar.get('.sidebar-section')
    expect(operations.get('.sidebar-section-title').text()).toBe('运营')
    expect(operations.findAll('a').slice(0, 2).map(link => link.attributes('href')))
      .toEqual(['/admin/dashboard', '/platform-usage'])
    expect(sidebar.findAll('a[href="/platform-usage"]')).toHaveLength(1)
    expect(sidebar.get('.sidebar-link-active').text()).toBe('平台用量走势')
    expect(sidebar.get('a[href="/admin/platform-stats"]').text()).toBe('平台统计')
    expect(sidebar.find('a[href="/keys"]').exists()).toBe(true)
    sidebar.unmount()
  })

  it('保留运营监控和定价设置，侧栏不显示渠道监控或网关配置', async () => {
    const sidebar = await renderSidebar('admin')
    const links = sidebar.findAll('nav a').map(link => link.attributes('href'))
    expect(sidebar.get('a[href="/admin/pricing"]').text()).toBe('定价设置')
    expect(links.indexOf('/admin/suppliers')).toBe(links.indexOf('/admin/pricing') + 1)
    expect(links).toContain('/admin/ops')
    expect(links).not.toContain('/admin/groups')
    expect(links).not.toContain('/admin/channels')
    expect(links).not.toContain('/admin/channels/pricing')
    expect(links).not.toContain('/admin/channels/monitor')
    sidebar.unmount()
  })
})

describe('AppSidebar supplier registration navigation', () => {
  it('does not keep the removed supplier apply entry', () => {
    expect(componentSource).not.toContain('hasSupplierProfile')
    expect(componentSource).not.toContain('/supplier/apply')
    expect(componentSource).not.toContain('供应商入驻')
  })

  it('密钥管理员比普通用户只多一个调用密钥入口', async () => {
    const regular = await renderSidebar('user')
    const caller = await renderSidebar('key_admin')
    const links = caller.findAll('nav a').map(link => link.attributes('href'))
    expect(caller.get('a[href="/keys"]').text()).toBe('调用密钥')
    expect(links.filter(path => path !== '/keys')).toEqual(
      regular.findAll('nav a').map(link => link.attributes('href'))
    )
    expect(caller.find('version-badge-stub').exists()).toBe(false)
    regular.unmount()
    caller.unmount()
  })

  it('groups supply pages under Supply and finance pages under Finance', async () => {
    const sidebar = await renderSidebar('user')
    expect(sidebar.text()).toContain('供货')
    expect(sidebar.text()).toContain('平台价目表')
    expect(sidebar.text()).toContain('离线账单')
    expect(sidebar.text()).toContain('财务')
    expect(sidebar.findAll('nav a').map(link => link.attributes('href'))).toEqual([
      '/platform-usage', '/supplier/dashboard',
      '/supplier/supply', '/supplier/accounts', '/supplier/tasks', '/supplier/usage',
      '/supplier/settlements', '/supplier/withdrawals', '/supplier/balance', '/tickets'
    ])
    sidebar.unmount()
  })
})
