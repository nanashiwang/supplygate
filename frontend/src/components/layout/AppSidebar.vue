<template>
  <aside
    id="workspace-sidebar" class="sidebar"
    :class="{ compact: sidebarCollapsed, '-translate-x-full lg:translate-x-0': !mobileOpen }"
    :inert="isMobile && !mobileOpen"
    @keydown.esc="closeMobile"
  >
    <div class="sidebar-header">
      <RouterLink to="/home" :aria-label="appStore.siteName" @click="closeMobile"><BrandMark /></RouterLink>
      <div v-if="!sidebarCollapsed" class="sidebar-brand">
        <div class="truncate text-sm font-semibold">{{ appStore.siteName }}</div>
        <div class="workspace-caption truncate">{{ t(isAdmin ? 'workspace.admin' : hasSupplierProfile ? 'workspace.supplier' : 'workspace.personal') }}</div>
      </div>
      <VersionBadge v-if="isAdmin && !sidebarCollapsed && !isMobile" :version="appStore.siteVersion" />
      <button v-if="isMobile" class="workspace-icon" :aria-label="t('common.close')" @click="closeMobile"><X /></button>
    </div>

    <nav class="sidebar-nav scrollbar-hide" :aria-label="t('workspace.navigation')">
      <div v-for="section in sections" :key="section.name" class="sidebar-section">
        <div v-if="section.name && !sidebarCollapsed" class="sidebar-section-title">{{ section.name }}</div>
        <template v-for="item in section.items" :key="item.path">
          <template v-if="item.children?.length">
            <button
              class="sidebar-link" :aria-expanded="!sidebarCollapsed && isGroupExpanded(item)"
              :class="{ 'sidebar-link-active': isGroupActive(item) && sidebarCollapsed }"
              :aria-label="item.label" :title="sidebarCollapsed ? item.label : undefined"
              @click="handleGroupClick(item)"
            >
              <component :is="item.icon" />
              <template v-if="!sidebarCollapsed">
                <span class="truncate">{{ item.label }}</span>
                <ChevronDown class="ml-auto transition-transform" :class="{ 'rotate-180': isGroupExpanded(item) }" />
              </template>
            </button>
            <div v-if="!sidebarCollapsed && isGroupExpanded(item)" class="ml-4 space-y-1 border-l pl-2">
              <RouterLink
                v-for="child in item.children" :key="child.path" :to="child.path"
                class="sidebar-link" :class="{ 'sidebar-link-active': route.path === child.path }"
                @click="handleMenuItemClick(child.path)"
              >
                <component :is="child.icon" />
                <span class="truncate">{{ child.label }}</span>
              </RouterLink>
            </div>
          </template>
          <RouterLink
            v-else
            :id="tourIds[item.path]"
            :to="item.path" class="sidebar-link" :class="{ 'sidebar-link-active': isActive(item.path) }"
            :aria-label="item.label" :title="sidebarCollapsed ? item.label : undefined"
            :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
            @click="handleMenuItemClick(item.path)"
          >
            <span v-if="item.iconSvg" class="sidebar-svg-icon" v-html="sanitizeSvg(item.iconSvg)" />
            <component v-else :is="item.icon" />
            <span v-if="!sidebarCollapsed" class="truncate">{{ item.label }}</span>
          </RouterLink>
        </template>
      </div>
      <div v-if="hasSupplierProfile && !isAdmin && !sidebarCollapsed" class="sidebar-section">
        <div class="sidebar-section-title">{{ t('workspace.platforms') }}</div>
        <button
          v-for="source in platforms" :key="source.id"
          class="sidebar-link" :class="{ 'sidebar-link-active': load.platform === source.id }"
          @click="openPlatform(source.id)"
        >
          <span class="workspace-dot" :class="load.byPlatform.get(source.id)?.available ? 'bg-emerald-500' : 'bg-gray-400'" />
          {{ source.name }}
          <span class="ml-auto text-xs font-medium tabular-nums">
            {{ load.data ? (load.byPlatform.get(source.id)?.rpm ?? 0).toLocaleString() + ' RPM' : '—' }}
          </span>
        </button>
      </div>
    </nav>

    <div class="sidebar-bottom">
      <RouterLink v-if="!sidebarCollapsed && !authStore.isSimpleMode && !appStore.backendModeEnabled" class="account-summary" to="/subscriptions" @click="closeMobile">
        <span class="grid h-8 w-8 shrink-0 place-items-center rounded-[10px] bg-gray-900 text-white dark:bg-gray-100 dark:text-black"><CreditCard :size="16" /></span>
        <span class="min-w-0 flex-1">
          <span class="block truncate text-xs font-semibold">{{ t('nav.mySubscriptions') }}</span>
          <span class="workspace-caption block truncate">{{ t('common.balance') }} · ${{ (authStore.user?.balance ?? 0).toFixed(2) }}</span>
        </span>
        <ArrowUpRight :size="14" />
      </RouterLink>
      <AccountMenu :compact="sidebarCollapsed" />
      <div v-if="!sidebarCollapsed" class="sidebar-footer">
        <Layers :size="16" />
        <div class="min-w-0">
          <div class="text-[10px] leading-3 text-gray-500 dark:text-dark-400">POWERED BY</div>
          <div class="truncate text-[11px] font-medium leading-3">SupplyGate · Sub2API</div>
        </div>
        <span v-if="appStore.siteVersion" class="ml-auto text-[10px] tabular-nums">v{{ appStore.siteVersion }}</span>
      </div>
    </div>
  </aside>
  <Transition name="fade">
    <div v-if="mobileOpen" class="fixed inset-0 z-30 bg-black/35 lg:hidden" @click="closeMobile" />
  </Transition>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Activity, ArrowUpRight, Bell, ChartColumn, ChevronDown, CreditCard, Database, Folder, Gift,
  KeyRound, Layers, ListChecks, MessageSquareText, Network, Radio, ReceiptText, Server,
  Settings, ShieldCheck, ShoppingBag, Tag, Ticket, UserRound, UsersRound, Wallet, X
} from '@lucide/vue'
import { useAdminSettingsStore, useAppStore, useAuthStore, useOnboardingStore } from '@/stores'
import { platforms, useWorkloadStore } from '@/stores/workload'
import type { AccountPlatform } from '@/types'
import VersionBadge from '@/components/common/VersionBadge.vue'
import BrandMark from '@/components/workspace/BrandMark.vue'
import AccountMenu from './AccountMenu.vue'
import { sanitizeSvg } from '@/utils/sanitize'
import { FeatureFlags, makeSidebarFlag } from '@/utils/featureFlags'

interface NavItem {
  path: string
  label: string
  icon: unknown
  iconSvg?: string
  hideInSimpleMode?: boolean
  children?: NavItem[]
  featureFlag?: () => boolean | undefined
}

// applyFeatureFlags 递归过滤掉 featureFlag() === false 的节点（含子节点）。
// 使用 `!== false` 宽容语义：undefined（设置未加载）或 true 都视为显示。
function applyFeatureFlags(items: NavItem[]): NavItem[] {
  const out: NavItem[] = []
  for (const item of items) {
    if (item.featureFlag && item.featureFlag() === false) continue
    if (item.children) {
      out.push({ ...item, children: applyFeatureFlags(item.children) })
    } else {
      out.push(item)
    }
  }
  return out
}

const { t } = useI18n()

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const onboardingStore = useOnboardingStore()
const adminSettingsStore = useAdminSettingsStore()

const load = useWorkloadStore()
const isMobile = useMediaQuery('(max-width: 1023px)')
const sidebarCollapsed = computed(() => !isMobile.value && appStore.sidebarCollapsed)
const mobileOpen = computed(() => appStore.mobileOpen)
const isAdmin = computed(() => authStore.isAdmin)
const isSupplier = computed(() => authStore.isSupplier)
const hasSupplierProfile = computed(() => authStore.hasSupplierProfile)

const expandedGroups = ref<Set<string>>(new Set())

// Public-settings flags go through the registry in utils/featureFlags.ts,
// which handles the opt-in vs opt-out fallback when settings haven't loaded
// yet. Admin-only flags (not in public settings) stay inline below.
const flagChannelMonitor = makeSidebarFlag(FeatureFlags.channelMonitor)
const flagPayment = makeSidebarFlag(FeatureFlags.payment)
const flagAffiliate = makeSidebarFlag(FeatureFlags.affiliate)
const flagRiskControl = makeSidebarFlag(FeatureFlags.riskControl)
const flagOpsMonitoring = () => adminSettingsStore.opsMonitoringEnabled
const flagAdminPayment = () => adminSettingsStore.paymentEnabled

// buildSelfNavItems 构造用户自己的导航项（用户端主菜单和管理员的"我的账户"子菜单共享这组声明）。
// withDashboard=true 时包含仪表盘（用户端），false 时不含（管理员的个人区已经有独立仪表盘入口）。
//
// 条目顺序：密钥 → 用量 → 可用渠道 → 渠道状态 → 订阅/支付 → 兑换/资料。
// 可用渠道紧挨渠道状态之上，让用户"先看自己能用什么、再看对应状态"。
function buildSelfNavItems(withDashboard: boolean): NavItem[] {
  const items: NavItem[] = []
  if (withDashboard) {
    items.push({ path: '/dashboard', label: t('nav.dashboard'), icon: Activity })
  }
  items.push(
    { path: '/keys', label: t('nav.apiKeys'), icon: KeyRound },
    { path: '/usage', label: t('nav.usage'), icon: ChartColumn, hideInSimpleMode: true },
    { path: '/supplier-marketplace', label: t('nav.supplierMarketplace'), icon: Network, hideInSimpleMode: true },
    { path: '/monitor', label: t('nav.channelStatus'), icon: Radio, featureFlag: flagChannelMonitor },
    { path: '/subscriptions', label: t('nav.mySubscriptions'), icon: CreditCard, hideInSimpleMode: true },
    { path: '/purchase', label: t('nav.buySubscription'), icon: Wallet, hideInSimpleMode: true, featureFlag: flagPayment },
    { path: '/orders', label: t('nav.myOrders'), icon: ReceiptText, hideInSimpleMode: true, featureFlag: flagPayment },
    { path: '/redeem', label: t('nav.redeem'), icon: Gift, hideInSimpleMode: true },
    { path: '/affiliate', label: t('nav.affiliate'), icon: UsersRound, hideInSimpleMode: true, featureFlag: flagAffiliate },
    ...(withDashboard ? [{ path: '/tickets', label: t('workspace.tickets'), icon: MessageSquareText }] : []),
    { path: '/profile', label: t('nav.profile'), icon: UserRound },
    ...customMenuItemsForUser.value.map((item): NavItem => ({
      path: `/custom/${item.id}`,
      label: item.label,
      icon: null,
      iconSvg: item.icon_svg,
    })),
  )
  return items
}

// finalizeNav 合并三重过滤：featureFlag 过滤 + simple 模式过滤。
function finalizeNav(items: NavItem[]): NavItem[] {
  const visible = applyFeatureFlags(items)
  return authStore.isSimpleMode ? visible.filter(item => !item.hideInSimpleMode) : visible
}

// User navigation items (for regular users)
const userNavItems = computed((): NavItem[] => finalizeNav(buildSelfNavItems(true)))


const supplierNavItems = computed((): NavItem[] => {
  const profileItem = { path: '/supplier/profile', label: t('supplier.dashboard.profile'), icon: UserRound }
  const ticketItem = { path: '/tickets', label: t('workspace.tickets'), icon: MessageSquareText }
  if (!isSupplier.value) {
    return [
      { path: '/supplier/dashboard', label: t('supplier.dashboard.title'), icon: Activity },
      { path: '/supplier/usage', label: t('workspace.usage'), icon: ChartColumn },
      { path: '/supplier/settlements', label: t('workspace.bills'), icon: ReceiptText },
      ticketItem,
      profileItem,
    ]
  }
  return finalizeNav([
    { path: '/supplier/dashboard', label: t('supplier.dashboard.title'), icon: Activity },
    { path: '/supplier/accounts', label: t('workspace.pool'), icon: Database },
    { path: '/supplier/tasks', label: t('workspace.tasks'), icon: ListChecks },
    { path: '/supplier/usage', label: t('workspace.usage'), icon: ChartColumn },
    { path: '/supplier/settlements', label: t('workspace.bills'), icon: ReceiptText },
    ticketItem,
    { path: '/supplier-marketplace', label: t('nav.supplierMarketplace'), icon: Network, hideInSimpleMode: true },
    profileItem
  ])
})

// Personal navigation items (for admin's "My Account" section, without Dashboard).
// Admins access 可用渠道 from this section just like regular users — there is no
// separate admin entry, since the page is purely a user-facing view.
const personalNavItems = computed((): NavItem[] => finalizeNav(buildSelfNavItems(false)))

// Custom menu items filtered by visibility
const customMenuItemsForUser = computed(() => {
  const items = appStore.cachedPublicSettings?.custom_menu_items ?? []
  return items
    .filter((item) => item.visibility === 'user')
    .sort((a, b) => a.sort_order - b.sort_order)
})

const customMenuItemsForAdmin = computed(() => {
  return adminSettingsStore.customMenuItems
    .filter((item) => item.visibility === 'admin')
    .sort((a, b) => a.sort_order - b.sort_order)
})

// Admin navigation items
const adminNavItems = computed((): NavItem[] => {
  const baseItems: NavItem[] = [
    { path: '/admin/dashboard', label: t('nav.dashboard'), icon: Activity },
    { path: '/admin/ops', label: t('nav.ops'), icon: ChartColumn, featureFlag: flagOpsMonitoring },
    { path: '/admin/users', label: t('nav.users'), icon: UsersRound, hideInSimpleMode: true },
    { path: '/admin/groups', label: t('nav.groups'), icon: Folder, hideInSimpleMode: true },
    {
      path: '/admin/channels',
      label: t('nav.channelManagement'),
      icon: Network,
      hideInSimpleMode: true,
      children: [
        { path: '/admin/channels/pricing', label: t('nav.channelPricing'), icon: Tag },
        { path: '/admin/channels/monitor', label: t('nav.channelMonitor'), icon: Radio, featureFlag: flagChannelMonitor },
      ],
    },
    { path: '/admin/subscriptions', label: t('nav.subscriptions'), icon: CreditCard, hideInSimpleMode: true },
    { path: '/admin/accounts', label: t('nav.accounts'), icon: Database },
    { path: '/admin/suppliers', label: t('workspace.suppliers'), icon: UsersRound, hideInSimpleMode: true },
    { path: '/admin/supplier-settlements', label: t('workspace.settlements'), icon: CreditCard, hideInSimpleMode: true },
    { path: '/admin/tickets', label: t('workspace.tickets'), icon: MessageSquareText },
    { path: '/admin/announcements', label: t('nav.announcements'), icon: Bell },
    { path: '/admin/proxies', label: t('nav.proxies'), icon: Server },
    { path: '/admin/risk-control', label: t('nav.riskControl'), icon: ShieldCheck, hideInSimpleMode: true, featureFlag: flagRiskControl },
    { path: '/admin/redeem', label: t('nav.redeemCodes'), icon: Ticket, hideInSimpleMode: true },
    { path: '/admin/promo-codes', label: t('nav.promoCodes'), icon: Gift, hideInSimpleMode: true },
    {
      path: '/admin/orders',
      label: t('nav.orderManagement'),
      icon: ShoppingBag,
      hideInSimpleMode: true,
      featureFlag: flagAdminPayment,
      children: [
        { path: '/admin/orders/dashboard', label: t('nav.paymentDashboard'), icon: ChartColumn },
        { path: '/admin/orders', label: t('nav.orderManagement'), icon: ShoppingBag },
        { path: '/admin/orders/plans', label: t('nav.paymentPlans'), icon: CreditCard },
      ],
    },
    { path: '/admin/usage', label: t('nav.usage'), icon: ChartColumn }
  ]

  const visible = applyFeatureFlags(baseItems)

  // 简单模式下，在系统设置前插入 API密钥
  if (authStore.isSimpleMode) {
    const filtered = visible.filter(item => !item.hideInSimpleMode)
    filtered.push({ path: '/keys', label: t('nav.apiKeys'), icon: KeyRound })
    filtered.push({ path: '/admin/settings', label: t('nav.settings'), icon: Settings })
    for (const cm of customMenuItemsForAdmin.value) {
      filtered.push({ path: `/custom/${cm.id}`, label: cm.label, icon: null, iconSvg: cm.icon_svg })
    }
    return filtered
  }

  visible.push({ path: '/admin/settings', label: t('nav.settings'), icon: Settings })
  for (const cm of customMenuItemsForAdmin.value) {
    visible.push({ path: `/custom/${cm.id}`, label: cm.label, icon: null, iconSvg: cm.icon_svg })
  }
  return visible
})

function closeMobile() {
  appStore.setMobileOpen(false)
}

function handleMenuItemClick(itemPath: string) {
  if (mobileOpen.value) {
    closeMobile()
  }

  // Map paths to tour selectors
  const pathToSelector: Record<string, string> = {
    '/admin/groups': '#sidebar-group-manage',
    '/admin/accounts': '#sidebar-channel-manage',
    '/keys': '[data-tour="sidebar-my-keys"]'
  }

  const selector = pathToSelector[itemPath]
  if (selector && onboardingStore.isCurrentStep(selector)) {
    onboardingStore.nextStep(500)
  }
}

function isActive(path: string): boolean {
  return route.path === path || route.path.startsWith(path + '/')
}

function isGroupActive(item: NavItem): boolean {
  if (!item.children) return false
  return item.children.some(child => route.path === child.path)
}

function isGroupExpanded(item: NavItem): boolean {
  return expandedGroups.value.has(item.path)
}

const tourIds: Record<string, string> = {
  '/admin/accounts': 'sidebar-channel-manage',
  '/admin/groups': 'sidebar-group-manage',
  '/admin/redeem': 'sidebar-wallet'
}

const sections = computed(() => {
  if (isAdmin.value) {
    const groups = [{ name: '', items: adminNavItems.value }]
    if (!authStore.isSimpleMode) groups.push({ name: t('nav.myAccount'), items: personalNavItems.value })
    return groups
  }
  if (hasSupplierProfile.value) return [{ name: '', items: supplierNavItems.value }]
  return appStore.backendModeEnabled ? [] : [{ name: '', items: userNavItems.value }]
})

function openPlatform(id: AccountPlatform) {
  load.platform = id
  closeMobile()
  void router.push('/supplier/dashboard')
}

function handleGroupClick(item: NavItem) {
  if (sidebarCollapsed.value) appStore.toggleSidebar()
  if (isGroupExpanded(item)) expandedGroups.value.delete(item.path)
  else expandedGroups.value.add(item.path)
}

watch(isAdmin, (active) => { if (active) void adminSettingsStore.fetch() }, { immediate: true })
watch(isMobile, () => closeMobile())
watch(() => route.path, () => {
  closeMobile()
  for (const item of isAdmin.value ? adminNavItems.value : []) {
    if (isGroupActive(item)) expandedGroups.value.add(item.path)
  }
}, { immediate: true })
</script>

<style scoped>
.sidebar-brand {
  min-width: 0;
  flex: 1;
}
.sidebar-nav :deep(svg) { height: 16px; width: 16px; flex: none; }
.sidebar-svg-icon {
  color: currentColor;
}
.sidebar-svg-icon :deep(svg) {
  display: block;
}
.sidebar-bottom { display: grid; gap: 9px; padding: 8px 16px 16px; }
.account-summary, .sidebar-footer {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px;
  border-radius: 9px;
  border: 1px solid var(--line);
  background: var(--panel);
}
.account-summary:hover { background: var(--soft); }
.sidebar-footer { background: transparent; color: var(--muted); padding: 7px 9px; }
.compact { width: 64px; }
.compact .sidebar-header { padding: 0 16px; }
.compact .sidebar-bottom { padding-inline: 8px; }
.compact .sidebar-link { justify-content: center; }
@media (max-width: 1023px) { .sidebar { width: min(288px, 90vw); } }
@media (max-height: 680px) { .sidebar-footer, .account-summary { display: none; } }
</style>
