<template>
  <ol class="guide">
    <li v-for="(step, i) in steps" :key="step.key">
      <RouterLink :to="step.path">
        <span class="number">{{ i + 1 }}</span>
        <span>
          <strong>{{ t('supplyOps.' + step.key) }}</strong>
          <span class="workspace-caption">{{ t('supplyOps.' + step.key + 'Hint') }}</span>
        </span>
        <ArrowUpRight :size="15" />
      </RouterLink>
    </li>
  </ol>
</template>

<script setup lang="ts">
import { ArrowUpRight } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores'

const { t } = useI18n()
const auth = useAuthStore()
const steps = [
  { key: 'invite', path: '/admin/users' },
  { key: 'pricing', path: '/admin/pricing' },
  { key: 'review', path: '/admin/suppliers' },
  { key: 'key', path: '/keys' },
  { key: 'check', path: '/admin/provider-usage' },
  { key: 'pay', path: '/admin/supplier-settlements' }
].filter(step => !auth.isSimpleMode || !['invite', 'pay'].includes(step.key))
</script>

<style scoped>
.guide { display: grid; gap: 2px; }
li + li { border-top: 1px solid var(--line); }
a { display: grid; grid-template-columns: 24px 1fr auto; align-items: center; gap: 12px; padding: 11px 6px; border-radius: 8px; }
a:hover { background: var(--soft); }
.number { border-radius: 50%; background: var(--soft); text-align: center; line-height: 24px; font-weight: 600; font-size: 12px; }
strong { display: block; font-size: 14px; font-weight: 550; }
.workspace-caption { display: block; line-height: 1.55; margin-top: 3px; }
svg { color: var(--muted); }
</style>
