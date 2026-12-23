import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

const componentPath = resolve(dirname(fileURLToPath(import.meta.url)), '../AppSidebar.vue')
const componentSource = readFileSync(componentPath, 'utf8')
const stylePath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../style.css')
const styleSource = readFileSync(stylePath, 'utf8')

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
    expect(componentSource).not.toContain('/supplier/apply')
    expect(componentSource).not.toContain('供应商入驻')
  })

  it('keeps the platform example separate from the six contribution pages and buyer tools', () => {
    const block = componentSource.split('const supplierNavItems =')[1].split('const customMenuItemsForAdmin')[0]
    expect([...block.matchAll(/path: '([^']+)'/g)].map(m => m[1])).toEqual([
      '/platform-usage', '/supplier/dashboard', '/supplier/accounts', '/supplier/tasks', '/supplier/usage',
      '/supplier/settlements', '/tickets'
    ])
    expect(componentSource).not.toContain('hasSupplierProfile')
    expect(componentSource.split('const adminNavItems =')[1]).toContain("path: '/keys'")
  })
})
