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
        <div class="workspace-caption truncate">{{ t(isAdmin ? 'workspace.admin' : 'workspace.supplier') }}</div>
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
      <div v-if="!isAdmin && !sidebarCollapsed" class="sidebar-section">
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
      <RouterLink v-if="!isAdmin && !sidebarCollapsed" class="account-summary" to="/tickets" @click="closeMobile">
        <span class="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-gray-100 dark:bg-dark-700"><MessageSquareText :size="16" /></span>
        <span class="min-w-0 flex-1">
          <span class="block truncate text-xs font-semibold">{{ t('workspace.help') }}</span>
          <span class="workspace-caption block truncate">{{ t('workspace.helpHint') }}</span>
        </span>
        <ArrowUpRight :size="14" />
      </RouterLink>
      <AccountMenu :compact="sidebarCollapsed" />
      <div v-if="!sidebarCollapsed" class="sidebar-footer">
        <Layers :size="16" />
        <div class="min-w-0">
          <div class="text-[10px] leading-3 text-gray-500 dark:text-dark-400">POWERED BY</div>
          <div class="truncate text-[11px] font-medium leading-3">StarPool · Sub2API</div>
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
  Settings, ShieldCheck, ShoppingBag, Tag, Ticket, UsersRound, X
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

const expandedGroups = ref<Set<string>>(new Set())

// Public-settings flags go through the registry in utils/featureFlags.ts,
// which handles the opt-in vs opt-out fallback when settings haven't loaded
// yet. Admin-only flags (not in public settings) stay inline below.
const flagChannelMonitor = makeSidebarFlag(FeatureFlags.channelMonitor)
const flagRiskControl = makeSidebarFlag(FeatureFlags.riskControl)
const flagOpsMonitoring = () => adminSettingsStore.opsMonitoringEnabled
const flagAdminPayment = () => adminSettingsStore.paymentEnabled

const supplierNavItems = computed((): NavItem[] => [
  { path: '/supplier/dashboard', label: t('monitor.title'), icon: Activity },
  { path: '/supplier/accounts', label: t('workspace.pool'), icon: Database },
  { path: '/supplier/tasks', label: t('workspace.tasks'), icon: ListChecks },
  { path: '/supplier/usage', label: t('workspace.usage'), icon: ChartColumn },
  { path: '/supplier/settlements', label: t('workspace.bills'), icon: ReceiptText },
  { path: '/tickets', label: t('workspace.tickets'), icon: MessageSquareText }
])

const customMenuItemsForAdmin = computed(() => {
  return adminSettingsStore.customMenuItems
    .filter((item) => item.visibility === 'admin')
    .sort((a, b) => a.sort_order - b.sort_order)
})

// Admin navigation items
const adminNavItems = computed((): NavItem[] => {
  const baseItems: NavItem[] = [
    { path: '/admin/dashboard', label: t('workspace.operations'), icon: Activity },
    { path: '/admin/provider-usage', label: t('workspace.providerUsage'), icon: ChartColumn },
    { path: '/admin/platform-stats', label: t('workspace.platformStats'), icon: Layers },
    { path: '/admin/suppliers', label: t('workspace.suppliers'), icon: ListChecks },
    { path: '/keys', label: t('workspace.gatewayKeys'), icon: KeyRound },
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
  if (!isAdmin.value) return [{ name: '', items: supplierNavItems.value }]
  const remaining = new Map(adminNavItems.value.map(item => [item.path, item]))
  const section = (name: string, paths: string[]) => {
    const items: NavItem[] = []
    for (const path of paths) {
      const item = remaining.get(path)
      if (item) items.push(item)
      remaining.delete(path)
    }
    return { name, items }
  }
  return [
    section(t('workspace.opsGroup'), [
      '/admin/dashboard', '/admin/provider-usage', '/admin/suppliers', '/admin/users', '/admin/tickets'
    ]),
    section(t('workspace.capacityGroup'), [
      '/keys', '/admin/groups', '/admin/accounts', '/admin/channels', '/admin/usage',
      '/admin/platform-stats', '/admin/ops', '/admin/proxies'
    ]),
    section(t('workspace.billingGroup'), [
      '/admin/supplier-settlements', '/admin/subscriptions', '/admin/orders', '/admin/redeem', '/admin/promo-codes'
    ]),
    { name: t('workspace.systemGroup'), items: [...remaining.values()] }
  ].filter(section => section.items.length)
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
