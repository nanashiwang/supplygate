import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import { i18n, loadLocaleMessages } from '@/i18n'
import { useAuthStore } from '@/stores'
import AccountMenu from '../AccountMenu.vue'
import AppHeader from '../AppHeader.vue'

describe('工作台语言切换', () => {
  it.each(['user', 'admin'] as const)('%s 仅在顶栏显示语言菜单，切换后保留选择', async role => {
    const pinia = createPinia()
    useAuthStore(pinia).$patch({ user: { role, username: 'tester' } })
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/:pathMatch(.*)*', component: {} }]
    })
    await router.push(role === 'admin' ? '/admin/dashboard' : '/supplier/dashboard')
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
    const page = mount({
      components: { AppHeader, AccountMenu },
      template: '<AppHeader title="星池" /><AccountMenu :compact="false" />'
    }, {
      attachTo: document.body,
      global: {
        plugins: [pinia, router, i18n],
        stubs: { AnnouncementBell: true, SubscriptionProgressMini: true, BaseDialog: true }
      }
    })
    try {
      const header = page.get('header')
      const trigger = header.get('button[aria-label="切换语言"]')
      expect(page.findAllComponents(LocaleSwitcher)).toHaveLength(1)
      await trigger.trigger('click')
      expect(trigger.attributes('aria-expanded')).toBe('true')
      expect(header.get('[aria-pressed="true"]').text()).toContain('中文')
      await header.get('[aria-pressed="false"]').trigger('click')
      await vi.waitFor(() => expect(trigger.attributes('aria-expanded')).toBe('false'))
      expect(trigger.attributes('aria-label')).toBe('Switch language')
      expect(localStorage.getItem('sub2api_locale')).toBe('en')
      expect(document.activeElement).toBe(trigger.element)

      await trigger.trigger('click')
      await header.get('[aria-pressed="true"]').trigger('keydown.esc')
      expect(trigger.attributes('aria-expanded')).toBe('false')

      await page.get('.account-trigger').trigger('click')
      const account = page.get('.account-popup')
      expect(account.text()).not.toMatch(/中文|English|Switch language/)
      expect(account.text()).toContain(i18n.global.t('nav.logout'))
    } finally {
      page.unmount()
      localStorage.removeItem('sub2api_locale')
    }
  })
})
