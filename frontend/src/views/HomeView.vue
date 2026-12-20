<template>
  <div v-if="homeContent" class="min-h-screen">
    <iframe v-if="isHomeContentUrl" :src="homeContent" class="h-screen w-full border-0" allowfullscreen />
    <!-- Custom home content is configured by the administrator. -->
    <div v-else v-html="homeContent" />
  </div>
  <div v-else class="public-shell">
    <PublicHeader>
      <RouterLink :to="entry" class="btn btn-primary btn-sm ml-1">
        {{ t(auth.isAuthenticated ? 'home.dashboard' : 'home.login') }}
      </RouterLink>
    </PublicHeader>
    <main class="mx-auto flex w-full max-w-[1104px] flex-1 flex-col justify-center gap-6 px-4 py-10 sm:px-8 sm:py-16">
      <section class="welcome spectrum">
        <div class="flex flex-wrap items-center gap-2">
          <span v-for="item in services" :key="item.id" class="workspace-chip">
            <PlatformIcon :platform="item.id" :style="{ color: item.color }" />{{ item.name }}
          </span>
        </div>
        <h1 class="mt-5 text-2xl font-semibold tracking-tight sm:text-4xl">{{ t('supply.welcome') }}</h1>
        <p class="mt-3 max-w-2xl text-sm leading-6 text-gray-600 dark:text-dark-300">{{ subtitle }}</p>
        <div class="workspace-tools mt-6">
          <RouterLink :to="entry" class="btn btn-primary">
            {{ t(auth.isAuthenticated ? 'home.goToDashboard' : 'supply.signIn') }} <ArrowRight :size="16" />
          </RouterLink>
          <RouterLink v-if="allowRegistration" to="/register" class="btn btn-secondary">{{ t('auth.createAccount') }}</RouterLink>
        </div>
      </section>
      <section id="quick-start" class="space-y-3">
        <h2 class="workspace-section">{{ t('workspace.supplier') }}</h2>
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <RouterLink v-for="item in links" :key="item.label" :to="item.to" class="entry-card">
            <div class="flex items-center justify-between gap-2 text-sm font-semibold">
              <component :is="item.icon" :size="17" /> <span class="flex-1">{{ t(item.label) }}</span><ArrowUpRight :size="15" />
            </div>
            <p class="workspace-description mt-3">{{ t(item.hint) }}</p>
          </RouterLink>
        </div>
      </section>
    </main>
    <footer class="workspace-caption flex flex-wrap items-center justify-between gap-2 border-t px-5 py-4">
      <span>&copy; {{ new Date().getFullYear() }} {{ app.siteName }}</span>
      <a href="https://github.com/hlaym129-stack/supplygate" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1">
        GitHub <ArrowUpRight :size="13" />
      </a>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { Activity, ArrowRight, ArrowUpRight, ChartColumn, Database, ListChecks, MessageSquareText, ReceiptText } from '@lucide/vue'
import { useAppStore, useAuthStore } from '@/stores'
import { platforms } from '@/stores/workload'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import PublicHeader from '@/components/layout/PublicHeader.vue'

const auth = useAuthStore()
const app = useAppStore()
const { t } = useI18n()
const services = platforms.filter(item => item.id !== 'antigravity')
const homeContent = computed(() => app.cachedPublicSettings?.home_content?.trim() || '')
const isHomeContentUrl = computed(() => /^https?:\/\//i.test(homeContent.value))
const subtitle = computed(() => {
  const custom = app.cachedPublicSettings?.site_subtitle
  return custom && custom !== 'Subscription to API Conversion Platform' ? custom : t('home.heroSubtitle')
})
const allowRegistration = computed(() => !auth.isAuthenticated && app.cachedPublicSettings?.registration_enabled && !app.backendModeEnabled)
const entry = computed(() => {
  if (!auth.isAuthenticated) return '/login'
  if (auth.isAdmin) return '/admin/dashboard'
  return '/supplier/dashboard'
})
const links = computed(() => [
  { label: 'monitor.title', hint: 'supply.liveHint', icon: Activity, to: auth.isAdmin ? '/admin/dashboard' : '/supplier/dashboard' },
  { label: 'workspace.pool', hint: 'supply.poolHint', icon: Database, to: auth.isAdmin ? '/admin/accounts' : '/supplier/accounts' },
  { label: 'workspace.tasks', hint: 'supply.taskHint', icon: ListChecks, to: auth.isAdmin ? '/admin/suppliers' : '/supplier/tasks' },
  { label: 'workspace.usage', hint: 'supply.usageHint', icon: ChartColumn, to: auth.isAdmin ? '/admin/usage' : '/supplier/usage' },
  { label: 'workspace.bills', hint: 'supply.billHint', icon: ReceiptText, to: auth.isAdmin ? '/admin/supplier-settlements' : '/supplier/settlements' },
  { label: 'workspace.tickets', hint: 'supply.ticketHint', icon: MessageSquareText, to: auth.isAdmin ? '/admin/tickets' : '/tickets' }
])

onMounted(() => {
  auth.checkAuth()
  if (!app.publicSettingsLoaded) void app.fetchPublicSettings()
})
</script>

<style scoped>
.public-shell { display: flex; flex-direction: column; min-height: calc(100dvh - 16px); background: var(--panel); border-radius: 14px; box-shadow: var(--elevation); margin: 0 8px; }
:global(#app:has(.public-shell)) { padding-block: 8px; }
.entry-card { border: 1px solid var(--line); border-radius: 14px; padding: 20px; background: linear-gradient(var(--panel), var(--soft)); box-shadow: 0 1px 2px #0001; }
.entry-card:hover { border-color: var(--muted); }
.welcome { border-radius: 16px; border: 1px solid var(--line); padding: clamp(24px, 4vw, 48px); background: linear-gradient(var(--panel), var(--soft)); }
.welcome .workspace-chip { background: var(--panel); }
.entry-card { transition: border-color 150ms; }
.entry-card:focus-visible { outline: 2px solid var(--ink); outline-offset: 2px; }
@media (max-width: 640px) {
  :global(#app:has(.public-shell)) { padding-block: 0; }
  .public-shell { border-radius: 0; min-height: 100dvh; margin: 0; }
}
</style>
