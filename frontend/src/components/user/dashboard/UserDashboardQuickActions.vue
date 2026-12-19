<template>
  <section class="workspace-panel">
    <h2>{{ t('dashboard.quickActions') }}</h2>
    <div class="mt-4 grid gap-2">
      <RouterLink v-for="item in actions" :key="item.path" :to="item.path" class="action workspace-box">
        <component :is="item.icon" :size="18" />
        <span class="min-w-0">
          <span class="block text-sm font-medium">{{ t('dashboard.' + item.label) }}</span>
          <span class="workspace-caption block">{{ t('dashboard.' + item.hint) }}</span>
        </span>
        <ArrowUpRight class="ml-auto" :size="15" />
      </RouterLink>
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, ChartColumn, Gift, KeyRound } from '@lucide/vue'
import { useAuthStore } from '@/stores'
const { t } = useI18n()
const auth = useAuthStore()
const actions = [
  { path: '/keys', label: 'createApiKey', hint: 'generateNewKey', icon: KeyRound },
  { path: '/usage', label: 'viewUsage', hint: 'checkDetailedLogs', icon: ChartColumn },
  ...auth.isSimpleMode ? [] : [{ path: '/redeem', label: 'redeemCode', hint: 'addBalanceWithCode', icon: Gift }]
]
</script>

<style scoped>
.action { display: flex; align-items: center; gap: 12px; }
.action:hover { background: var(--soft); }
.action svg { flex: none; }
</style>
