import { describe, expect, it, vi } from 'vitest'

const authStore = vi.hoisted(() => ({
  checkAuth: vi.fn(),
  isAuthenticated: false,
  isAdmin: false,
  isSupplier: false,
  hasSupplierProfile: false,
  isSimpleMode: false,
  hasPendingAuthSession: false,
}))

const appStore = vi.hoisted(() => ({
  siteName: 'Sub2API',
  backendModeEnabled: false,
  cachedPublicSettings: null as null | Record<string, unknown>,
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => authStore,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => appStore,
}))

vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({
    customMenuItems: [],
  }),
}))

vi.mock('@/composables/useNavigationLoading', () => ({
  useNavigationLoadingState: () => ({
    startNavigation: vi.fn(),
    endNavigation: vi.fn(),
    isLoading: { value: false },
  }),
}))

vi.mock('@/composables/useRoutePrefetch', () => ({
  useRoutePrefetch: () => ({
    triggerPrefetch: vi.fn(),
    cancelPendingPrefetch: vi.fn(),
    resetPrefetchState: vi.fn(),
  }),
}))

describe('supplier routes', () => {
  it('does not register the removed supplier apply or supplier profile pages', async () => {
    const { default: router } = await import('@/router')
    const paths = router.getRoutes().map((record) => record.path)

    expect(paths).not.toContain('/supplier/apply')
    expect(paths).not.toContain('/supplier/profile')
  })

  it('allows public access only to the demo, with actual platform stats reserved for admins', async () => {
    const { default: router } = await import('@/router')
    expect(router.resolve('/platform-usage').meta.requiresAuth).toBe(false)
    expect(router.resolve('/admin/platform-stats').meta.requiresAdmin).toBe(true)
  })

  it('offers the whole workspace without a separate supplier application', async () => {
    const { default: router } = await import('@/router')
    for (const path of ['/supplier/dashboard', '/supplier/supply', '/supplier/accounts', '/supplier/tasks', '/supplier/price-list', '/supplier/usage',
      '/supplier/settlements', '/supplier/withdrawals', '/supplier/balance', '/tickets']) {
      const route = router.resolve(path)
      expect(route.meta.requiresAuth).toBe(true)
      expect(route.meta.requiresAdmin).not.toBe(true)
      expect(route.meta.requiresSupplierProfile).not.toBe(true)
      expect(route.meta.requiresSupplier).not.toBe(true)
    }
  })

  it('removes channel monitoring pages and preserves admin operations monitoring', async () => {
    const { default: router } = await import('@/router')
    const paths = router.getRoutes().map(record => record.path)
    expect(paths).not.toContain('/admin/channels/monitor')
    expect(paths).not.toContain('/monitor')
    expect(router.resolve('/admin/ops').meta.requiresAdmin).toBe(true)
  })

  it('reserves supply pricing and the original gateway tools for signed-in admins', async () => {
    const { default: router } = await import('@/router')
    for (const path of ['/admin/pricing', '/admin/suppliers?tab=pricing', '/admin/groups', '/admin/channels/pricing']) {
      expect(router.resolve(path).meta, path).toMatchObject({ requiresAuth: true, requiresAdmin: true })
    }
  })

  it('allows personal key access separately from administrator pages', async () => {
    const { default: router } = await import('@/router')
    const keys = router.resolve('/keys').meta
    expect(keys).toMatchObject({ requiresAuth: true, requiresGatewayKeys: true })
    expect(keys.requiresAdmin).not.toBe(true)
    for (const path of ['/admin/users', '/admin/settings', '/usage', '/subscriptions', '/supplier-marketplace', '/redeem', '/purchase', '/orders']) {
      expect(router.resolve(path).meta.requiresAdmin, path).toBe(true)
    }
  })
})
