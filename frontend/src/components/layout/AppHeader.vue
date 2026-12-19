<template>
  <header class="workspace-topbar">
    <div class="header-main">
      <button
        class="workspace-icon -ml-1.5" aria-controls="workspace-sidebar"
        :aria-expanded="isMobile ? app.mobileOpen : !app.sidebarCollapsed"
        :aria-label="t(isMobile || app.sidebarCollapsed ? 'nav.expand' : 'nav.collapse')"
        @click="isMobile ? app.toggleMobileSidebar() : app.toggleSidebar()"
      ><PanelLeft /></button>
      <span class="h-4 border-l" />
      <span class="truncate text-sm font-medium">{{ title }}</span>
      <PlatformTabs v-if="filterable && !narrow" class="ml-1" />
      <nav v-else-if="!supplier && !narrow && shortcuts.length" class="shortcut-tabs">
        <RouterLink v-for="link in shortcuts" :key="link.to" :to="link.to">
          <component :is="link.icon" :size="14" />{{ link.label }}
        </RouterLink>
      </nav>
    </div>
    <div class="flex shrink-0 items-center gap-1">
      <SubscriptionProgressMini v-if="!auth.isSimpleMode && !supplier" />
      <AnnouncementBell />
      <RouterLink
        :to="auth.isAdmin ? '/admin/tickets' : '/tickets'"
        class="workspace-tool" :aria-label="t('workspace.feedback')"
      >
        <MessageSquareText /><span class="hidden xl:inline">{{ t(auth.isAdmin ? 'workspace.tickets' : 'workspace.feedback') }}</span>
      </RouterLink>
      <button
        v-if="!auth.isSimpleMode" class="workspace-tool" :aria-label="t('workspace.guide')"
        @click="supplier ? guideOpen = true : onboarding.replay()"
      >
        <Compass /><span class="hidden xl:inline">{{ t('workspace.guide') }}</span>
      </button>
      <a
        v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer"
        class="workspace-tool" :aria-label="t('nav.docs')"
      ><BookOpen /><span class="hidden xl:inline">{{ t('nav.docs') }}</span></a>
      <RouterLink v-else :to="app.cachedPublicSettings?.home_content ? '/keys' : '/home#quick-start'" class="workspace-tool" :aria-label="t('workspace.apiDocs')">
        <BookOpen /><span class="hidden xl:inline">{{ t('workspace.apiDocs') }}</span>
      </RouterLink>
    </div>
    <PlatformTabs v-if="filterable && narrow" class="basis-full" />
  </header>
  <BaseDialog v-if="supplier" :show="guideOpen" :title="t('workspace.guideSupplier')" @close="guideOpen = false">
    <nav class="grid gap-2">
      <RouterLink v-for="item in guideItems" :key="item.to" :to="item.to" class="workspace-box flex items-center gap-3 hover:bg-gray-50 dark:hover:bg-dark-800"
        @click="guideOpen = false">
        <component :is="item.icon" :size="18" class="shrink-0" />
        <div>
          <p class="text-sm font-medium">{{ t(item.label) }}</p>
          <p class="workspace-caption mt-1">{{ t('workspace.' + item.note) }}</p>
        </div>
        <ChevronRight class="ml-auto shrink-0" :size="16" />
      </RouterLink>
    </nav>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useMediaQuery } from '@vueuse/core'
import { Activity, BookOpen, Building2, ChevronRight, Compass, CreditCard, Database, KeyRound, MessageSquareText, PanelLeft, ReceiptText } from '@lucide/vue'
import { useAppStore, useAuthStore, useOnboardingStore } from '@/stores'
import { sanitizeUrl } from '@/utils/url'
import BaseDialog from '@/components/common/BaseDialog.vue'
import SubscriptionProgressMini from '@/components/common/SubscriptionProgressMini.vue'
import AnnouncementBell from '@/components/common/AnnouncementBell.vue'
import PlatformTabs from '@/components/workspace/PlatformTabs.vue'

defineProps<{ title: string }>()
const { t } = useI18n()
const app = useAppStore()
const auth = useAuthStore()
const onboarding = useOnboardingStore()
const route = useRoute()
const isMobile = useMediaQuery('(max-width: 1023px)')
const narrow = useMediaQuery('(max-width: 1150px)')
const docUrl = computed(() => sanitizeUrl(app.docUrl || '', { allowRelative: true }))
const supplier = computed(() => !auth.isAdmin && auth.hasSupplierProfile)
const guideOpen = ref(false)
const guideItems = computed(() => [
  { to: '/supplier/profile', icon: Building2, label: 'supplier.dashboard.profile', note: 'guideProfile' },
  ...(auth.isSupplier ? [{ to: '/supplier/accounts', icon: Database, label: 'workspace.pool', note: 'guidePool' }] : []),
  { to: '/supplier/dashboard', icon: Activity, label: 'monitor.title', note: 'guideLive' },
  { to: '/supplier/usage', icon: ReceiptText, label: 'workspace.usage', note: 'guideSettle' },
  { to: '/tickets', icon: MessageSquareText, label: 'workspace.tickets', note: 'guideHelp' }
])
const filterable = computed(() => supplier.value && [
  'SupplierDashboard', 'SupplierAccounts', 'SupplierTasks', 'SupplierUsage'
].includes(String(route.name)))
const shortcuts = computed(() => {
  if (auth.isSimpleMode) return []
  if (auth.isAdmin) return [
    { to: '/admin/dashboard', label: t('nav.dashboard'), icon: Activity },
    { to: '/admin/accounts', label: t('nav.accounts'), icon: Database },
    { to: '/admin/subscriptions', label: t('nav.subscriptions'), icon: CreditCard }
  ]
  return [
    { to: '/dashboard', label: t('nav.dashboard'), icon: Activity },
    { to: '/keys', label: t('nav.apiKeys'), icon: KeyRound },
    { to: '/subscriptions', label: t('nav.mySubscriptions'), icon: CreditCard }
  ]
})
</script>

<style scoped>
.workspace-topbar {
  position: sticky;
  inset-block-start: 0;
  z-index: 25;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 49px;
  border-radius: 14px 14px 0 0;
  border-bottom: 1px solid var(--line);
  padding: 8px 24px;
  background-color: var(--panel);
}
.header-main { display: flex; align-items: center; min-width: 0; gap: 12px; }
.header-main > span { flex: none; }
.shortcut-tabs {
  display: inline-flex;
  padding: 2px;
  border: 1px solid var(--line);
  border-radius: 99px;
  background: var(--canvas);
  white-space: nowrap;
}
.shortcut-tabs a { display: flex; align-items: center; gap: 6px; height: 26px; padding: 0 12px; color: var(--muted); border-radius: 99px; font-size: 12px; }
.shortcut-tabs a:hover { color: var(--ink); }
.shortcut-tabs [aria-current=page] { background: var(--panel); color: var(--ink); box-shadow: var(--elevation); font-weight: 600; }
@media (max-width: 1150px) {
  .workspace-topbar { flex-wrap: wrap; padding: 8px 16px; border-radius: 0; }
  .header-main { flex: 1; }
  .header-main .truncate { flex: 0 1 auto; }
}
@media (max-width: 470px) {
  .workspace-topbar { padding-inline: 12px; }
  .header-main { gap: 8px; }
  .workspace-tool { padding-inline: 5px; }
}
</style>
