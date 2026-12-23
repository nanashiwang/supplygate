import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh'
import { useAuthStore } from '@/stores'
import AccountMenu from '../AccountMenu.vue'
import AppHeader from '../AppHeader.vue'

async function mountWorkspaceShell(role: 'user' | 'admin') {
  const pinia = createPinia()
  useAuthStore(pinia).$patch({ user: { role, username: 'tester', login_name: 'tester' } })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: {} }]
  })
  await router.push(role === 'admin' ? '/admin/dashboard' : '/supplier/dashboard')
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
  return mount({
    components: { AppHeader, AccountMenu },
    template: '<AppHeader title="星池" /><AccountMenu :compact="false" />'
  }, {
    global: {
      plugins: [pinia, router, i18n],
      stubs: {
        AnnouncementBell: true,
        LocaleSwitcher: true,
        OperationsGuide: true,
        PlatformTabs: true,
        SubscriptionProgressMini: true,
        BaseDialog: {
          props: ['show', 'title'],
          template: '<div v-if="show" data-testid="guide-dialog"><slot /></div>'
        }
      }
    }
  })
}

describe('账号菜单与使用指南移除主体资料入口', () => {
  it('普通用户的账号菜单只保留个人资料，不再显示主体资料', async () => {
    const wrapper = await mountWorkspaceShell('user')
    try {
      await wrapper.get('.account-trigger').trigger('click')
      const popup = wrapper.get('.account-popup')
      const links = popup.findAll('a').map(link => link.attributes('href'))
      expect(links).toContain('/profile')
      expect(links).not.toContain('/supplier/profile')
      expect(popup.text()).toContain('个人资料')
      expect(popup.text()).not.toContain('主体资料')
    } finally {
      wrapper.unmount()
    }
  })

  it('普通用户的工作台使用指南不包含主体资料链接', async () => {
    const wrapper = await mountWorkspaceShell('user')
    try {
      await wrapper.get('button[aria-label="新手引导"]').trigger('click')
      const dialog = wrapper.get('[data-testid="guide-dialog"]')
      const links = dialog.findAll('a').map(link => link.attributes('href'))
      expect(links).toEqual(['/supplier/tasks', '/supplier/dashboard', '/supplier/usage', '/tickets'])
      expect(dialog.text()).not.toContain('主体资料')
    } finally {
      wrapper.unmount()
    }
  })

  it('管理员账号菜单不包含主体资料入口', async () => {
    const wrapper = await mountWorkspaceShell('admin')
    try {
      await wrapper.get('.account-trigger').trigger('click')
      const popup = wrapper.get('.account-popup')
      const links = popup.findAll('a').map(link => link.attributes('href'))
      expect(links).toContain('/profile')
      expect(links).toContain('/keys')
      expect(links).not.toContain('/supplier/profile')
      expect(popup.text()).not.toContain('主体资料')
    } finally {
      wrapper.unmount()
    }
  })
})
