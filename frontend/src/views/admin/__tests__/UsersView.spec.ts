import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import type { AdminUser } from '@/types'
import UsersView from '../UsersView.vue'

const {
  listUsers,
  updateUser,
  getAllGroups,
  getBatchUsersUsage,
  listEnabledDefinitions,
  getBatchUserAttributes
} = vi.hoisted(() => ({
  listUsers: vi.fn(),
  updateUser: vi.fn(),
  getAllGroups: vi.fn(),
  getBatchUsersUsage: vi.fn(),
  listEnabledDefinitions: vi.fn(),
  getBatchUserAttributes: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: {
      list: listUsers,
      update: updateUser,
      toggleStatus: vi.fn(),
      delete: vi.fn()
    },
    groups: {
      getAll: getAllGroups
    },
    dashboard: {
      getBatchUsersUsage
    },
    userAttributes: {
      listEnabledDefinitions,
      getBatchUserAttributes
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn()
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params?.account ? [key, params.account, params.id].join(' ') : key
    })
  }
})

const createAdminUser = (): AdminUser => ({
  id: 42,
  username: 'scoped-user',
  email: 'scoped@example.com',
  role: 'user',
  balance: 0,
  concurrency: 1,
  status: 'active',
  allowed_groups: [],
  balance_notify_enabled: false,
  balance_notify_threshold: null,
  balance_notify_extra_emails: [],
  created_at: '2026-04-17T00:00:00Z',
  updated_at: '2026-04-17T00:00:00Z',
  notes: '',
  last_active_at: '2026-04-16T02:00:00Z',
  last_used_at: '2026-04-17T02:00:00Z',
  current_concurrency: 0
})

const DataTableStub = {
  props: ['columns', 'data'],
  emits: ['sort'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map(col => col.key).join(',') }}</div>
      <button data-test="sort-last-used" @click="$emit('sort', 'last_used_at', 'desc')">sort</button>
      <div v-for="row in data" :key="row.id">
        <slot name="cell-actions" :row="row" />
        <slot name="cell-last_used_at" :value="row.last_used_at" :row="row" />
      </div>
    </div>
  `
}

const mountUsers = () => mount(UsersView, {
  global: {
    stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      RouterLink: true,
      TablePageLayout: {
        template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
      },
      DataTable: DataTableStub,
      Pagination: true,
      BaseDialog: {
        props: ['show'],
        template: '<div v-if="show" role="dialog"><slot /><slot name="footer" /></div>'
      },
      EmptyState: true,
      GroupBadge: true,
      Select: true,
      UserAttributesConfigModal: true,
      UserCreateModal: true,
      UserEditModal: true,
      UserApiKeysModal: true,
      UserAllowedGroupsModal: true,
      GroupReplaceModal: true,
      Icon: true,
      Teleport: true
    }
  }
})

describe('admin UsersView', () => {
  beforeEach(() => {
    localStorage.clear()

    listUsers.mockReset()
    updateUser.mockReset()
    getAllGroups.mockReset()
    getBatchUsersUsage.mockReset()
    listEnabledDefinitions.mockReset()
    getBatchUserAttributes.mockReset()

    listUsers.mockResolvedValue({
      items: [createAdminUser()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getAllGroups.mockResolvedValue([])
    getBatchUsersUsage.mockResolvedValue({ stats: {} })
    listEnabledDefinitions.mockResolvedValue([])
    getBatchUserAttributes.mockResolvedValue({ values: {} })
  })

  it.each([
    ['user', 'grantKeyAdmin', 'key_admin'],
    ['supplier', 'grantKeyAdmin', 'key_admin'],
    ['key_admin', 'revokeKeyAdmin', 'user']
  ] as const)('在操作栏确认后只修改 %s 用户的角色，隐藏角色列不影响入口', async (role, action, nextRole) => {
    localStorage.setItem('user-hidden-columns', '["role"]')
    const user = { ...createAdminUser(), login_name: 'target', role }
    listUsers.mockResolvedValueOnce({ items: [user], total: 1, pages: 1 })
    const wrapper = mountUsers()
    await flushPromises()
    expect(wrapper.get('[data-test="columns"]').text().split(',')).not.toContain('role')
    const button = wrapper.findAll('button').find(item => item.text() === 'admin.users.' + action)!
    await button.trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('target 42')
    expect(dialog.text()).toContain(role === 'key_admin' ? 'revokeKeyAccessHint' : 'keyAdminHint')
    await dialog.findAll('button')[0].trigger('click')
    expect(updateUser).not.toHaveBeenCalled()
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)

    await button.trigger('click')
    const confirm = wrapper.get('[role=dialog]').findAll('button')[1]
    await Promise.all([confirm.trigger('click'), confirm.trigger('click')])
    await flushPromises()
    expect(updateUser).toHaveBeenCalledOnce()
    expect(updateUser).toHaveBeenCalledWith(42, { role: nextRole })
    expect(listUsers).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('管理员账号不显示授权或撤销入口', async () => {
    listUsers.mockResolvedValueOnce({ items: [{ ...createAdminUser(), role: 'admin' }], total: 1, pages: 1 })
    const wrapper = mountUsers()
    await flushPromises()
    expect(wrapper.text()).toContain('common.edit')
    expect(wrapper.text()).not.toMatch(/(grant|revoke)KeyAdmin/)
    wrapper.unmount()
  })

  it('shows active, used, and created activity columns in order and requests last_used_at sort', async () => {
    localStorage.setItem('user-hidden-columns', '[]')
    const wrapper = mountUsers()

    await flushPromises()

    const columns = wrapper.get('[data-test="columns"]').text()
    const visibleColumns = columns.split(',')
    expect(visibleColumns.slice(-4, -1)).toEqual(['last_active_at', 'last_used_at', 'created_at'])
    expect(visibleColumns).not.toContain('last_login_at')
    expect(visibleColumns).not.toContain('concurrency')
    expect(visibleColumns).toContain('login_name')
    expect(visibleColumns).not.toContain('email')
    expect(visibleColumns).not.toContain('balance')

    await wrapper.get('[data-test="sort-last-used"]').trigger('click')
    await flushPromises()

    expect(listUsers).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({
        sort_by: 'last_used_at',
        sort_order: 'desc'
      }),
      expect.any(Object)
    )
  })
})
