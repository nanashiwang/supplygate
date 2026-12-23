import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh'
import { useAdminSettingsStore, useAuthStore } from '@/stores'
import AppSidebar from '../AppSidebar.vue'

const componentPath = resolve(dirname(fileURLToPath(import.meta.url)), '../AppSidebar.vue')
const componentSource = readFileSync(componentPath, 'utf8')
const stylePath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../style.css')
const styleSource = readFileSync(stylePath, 'utf8')

async function renderSidebar(role: 'admin' | 'user') {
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
  it('does not clip the version badge dropdown', () => {
    const sidebarHeaderBlockMatch = styleSource.match(/\.sidebar-header\s*\{[\s\S]*?\n {2}\}/)
    const sidebarBrandBlockMatch = componentSource.match(/\.sidebar-brand\s*\{[\s\S]*?\n\}/)

    expect(sidebarHeaderBlockMatch).not.toBeNull()
    expect(sidebarBrandBlockMatch).not.toBeNull()
    expect(sidebarHeaderBlockMatch?.[0]).not.toContain('@apply overflow-hidden;')
    expect(sidebarBrandBlockMatch?.[0]).not.toContain('overflow: hidden;')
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

  it('在运营菜单直接提供定价设置，网关配置移出侧栏，保留渠道监控', () => {
    const admin = componentSource.split('const adminNavItems =')[1]
    expect(admin).toContain("path: '/admin/pricing', label: t('workspace.pricing')")
    expect(admin).toContain("'/admin/pricing', '/admin/suppliers'")
    expect(admin).not.toContain("'/admin/groups'")
    expect(admin).not.toContain("'/admin/channels'")
    expect(admin).not.toContain("'/admin/channels/pricing'")
    expect(admin).toContain("path: '/admin/channels/monitor'")
  })
})

describe('AppSidebar supplier registration navigation', () => {
  it('does not keep the removed supplier apply entry', () => {
    expect(componentSource).not.toContain('hasSupplierProfile')
    expect(componentSource).not.toContain('/supplier/apply')
    expect(componentSource).not.toContain('供应商入驻')
  })

  it('keeps the platform example separate from the six contribution pages and buyer tools', async () => {
    const sidebar = await renderSidebar('user')
    expect(sidebar.findAll('nav a').map(link => link.attributes('href'))).toEqual([
      '/platform-usage', '/supplier/dashboard', '/supplier/accounts', '/supplier/tasks', '/supplier/usage',
      '/supplier/settlements', '/tickets'
    ])
    sidebar.unmount()
  })
})
