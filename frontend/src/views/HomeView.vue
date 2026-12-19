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
      <div class="workspace-heading">
        <div>
          <h1>{{ app.siteName }}</h1>
          <p class="mt-1">{{ subtitle }}</p>
        </div>
        <div class="workspace-tools">
          <RouterLink v-if="allowRegistration" to="/register" class="btn btn-secondary">{{ t('auth.createAccount') }}</RouterLink>
          <RouterLink :to="entry" class="btn btn-primary">
            {{ t(auth.isAuthenticated ? 'home.goToDashboard' : 'home.getStarted') }} <ArrowRight :size="16" />
          </RouterLink>
        </div>
      </div>

      <section id="quick-start" class="workspace-panel spectrum">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h2 class="flex items-center gap-2"><Terminal :size="18" />{{ t('workspace.quickStart') }}</h2>
          <div class="tabs" role="group" :aria-label="t('workspace.gateway')">
            <button
              v-for="protocol in protocols" :key="protocol.id" class="tab flex items-center gap-1.5"
              :aria-pressed="selected.id === protocol.id" :class="{ 'tab-active': selected.id === protocol.id }"
              @click="selected = protocol"
            >
              <PlatformIcon :platform="protocol.id" :style="{ color: protocol.color }" />{{ protocol.name }}
            </button>
          </div>
        </div>
        <div class="mt-5 flex min-w-0 items-center gap-3 rounded-[10px] border px-3 py-2">
          <span class="workspace-chip shrink-0 text-xs font-semibold">{{ selected.method }}</span>
          <code class="min-w-0 flex-1 break-all text-sm">{{ endpoint }}</code>
          <button class="workspace-icon" :aria-label="t('workspace.copy')" @click="copyToClipboard(endpoint)">
            <Check v-if="copied" /><Copy v-else />
          </button>
        </div>
        <div class="mt-4 flex items-center justify-between gap-3">
          <span class="workspace-caption">{{ t('workspace.examples') }} · cURL</span>
          <RouterLink :to="auth.isAuthenticated ? '/keys' : '/login'" class="workspace-tool"><KeyRound />{{ t('nav.apiKeys') }}<ArrowUpRight /></RouterLink>
        </div>
        <pre class="mt-2 overflow-x-auto rounded-[10px] bg-gray-50 p-4 text-[13px] leading-6 dark:bg-dark-900"><code>{{ example }}</code></pre>
      </section>
      <section class="grid gap-4 sm:grid-cols-3">
        <RouterLink v-for="item in links" :key="item.label" :to="item.to" class="entry-card">
          <div class="flex items-center justify-between gap-2 text-sm font-semibold">
            <component :is="item.icon" :size="17" /> <span class="flex-1">{{ item.label }}</span><ArrowUpRight :size="15" />
          </div>
          <p class="workspace-description mt-3">{{ item.hint }}</p>
        </RouterLink>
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
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRight, ArrowUpRight, ChartColumn, Check, Copy, CreditCard, Database, KeyRound, Terminal } from '@lucide/vue'
import { useAppStore, useAuthStore } from '@/stores'
import { useClipboard } from '@/composables/useClipboard'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import PublicHeader from '@/components/layout/PublicHeader.vue'

const auth = useAuthStore()
const app = useAppStore()
const { t } = useI18n()
const { copied, copyToClipboard } = useClipboard()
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
  return auth.hasSupplierProfile ? '/supplier/dashboard' : '/dashboard'
})
const links = computed(() => [
  { label: t('keyUsage.title'), hint: t('workspace.queryHint'), icon: ChartColumn, to: '/key-usage' },
  { label: t('workspace.account'), hint: t('workspace.accountHint'), icon: CreditCard, to: auth.isSimpleMode ? '/keys' : '/subscriptions' },
  {
    label: t('workspace.supplier'), hint: t('workspace.supplierHint'), icon: Database,
    to: auth.isAdmin ? '/admin/suppliers' : auth.hasSupplierProfile ? '/supplier/dashboard' : auth.isAuthenticated ? '/supplier-marketplace' : allowRegistration.value ? '/register' : '/login'
  }
])
const protocols = [
  { id: 'openai', name: 'OpenAI', method: 'GET', path: '/v1/models', color: 'currentColor', headers: ['Authorization: Bearer $API_KEY'] },
  { id: 'anthropic', name: 'Claude', method: 'POST', path: '/v1/messages', color: '#e17e5e', headers: ['x-api-key: $API_KEY', 'anthropic-version: 2023-06-01', 'Content-Type: application/json'] },
  { id: 'gemini', name: 'Gemini', method: 'GET', path: '/v1beta/models', color: '#6875ea', headers: ['x-goog-api-key: $API_KEY'] }
] as const
const selected = ref<typeof protocols[number]>(protocols[0])
const endpoint = computed(() => (app.apiBaseUrl || window.location.origin).replace(/\/+$/, '').replace(/\/v1(?:beta)?$/, '') + selected.value.path)
const example = computed(() => {
  const url = endpoint.value.replace(/'/g, "'\\''")
  const lines = [`curl '${url}'`, ...selected.value.headers.map(header => `-H "${header}"`)]
  if (selected.value.id === 'anthropic') lines.push(`-d '{"model":"claude-sonnet-4-6","max_tokens":128,"messages":[{"role":"user","content":"Hello"}]}'`)
  return lines.join(' \\\n  ')
})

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
.public-shell .workspace-heading h1 { font-size: 32px; line-height: 40px; letter-spacing: -.04em; }
@media (max-width: 640px) {
  :global(#app:has(.public-shell)) { padding-block: 0; }
  .public-shell { border-radius: 0; min-height: 100dvh; margin: 0; }
  .tab { padding-inline: 6px; font-size: 12px; }
}
</style>
