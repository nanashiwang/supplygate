<template>
  <section class="workspace-panel queue">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2>{{ t('supplyOps.todo') }}</h2>
      <RouterLink to="/keys" class="workspace-tool"><KeyRound />{{ t('workspace.gatewayKeys') }}<ArrowUpRight /></RouterLink>
    </div>
    <div class="queue-rows">
      <RouterLink to="/admin/suppliers">
        <ListChecks />
        <span>{{ t('supplyOps.pending') }}</span>
        <b :class="{ amber: summary.pending }">{{ formatCount(summary.pending) }}</b>
        <ChevronRight />
      </RouterLink>
      <RouterLink to="/admin/accounts">
        <Database />
        <span>{{ t('supplyOps.inventory') }}</span>
        <b>{{ formatCount(summary.available) }} / {{ formatCount(summary.accounts) }}</b>
        <ChevronRight />
      </RouterLink>
    </div>
    <template v-if="!auth.isSimpleMode">
      <div class="flex flex-wrap items-center justify-between gap-1 pt-3">
        <h3>{{ t('supplyOps.bill') }} · {{ month }}</h3>
        <RouterLink :to="billing()" class="workspace-tool">{{ t('supplyOps.settle') }}<ArrowUpRight /></RouterLink>
      </div>
      <div class="queue-rows">
        <RouterLink :to="billing('draft')">
          <FileText />
          <span>{{ t('supplyOps.draft') }}</span><b>{{ formatCount(summary.drafts) }}</b>
          <ChevronRight />
        </RouterLink>
        <RouterLink :to="billing('confirmed')">
          <Clock3 />
          <span>{{ t('supplyOps.confirmed') }} ({{ summary.confirmed }})</span>
          <b :title="exactUSD(summary.outstanding)">{{ usd(summary.outstanding) }}</b>
          <ChevronRight />
        </RouterLink>
        <RouterLink :to="billing('paid')">
          <CircleCheck />
          <span>{{ t('supplyOps.paid') }}</span>
          <b :title="exactUSD(summary.paid)">{{ usd(summary.paid) }}</b>
          <ChevronRight />
        </RouterLink>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, ChevronRight, CircleCheck, Clock3, Database, FileText, KeyRound, ListChecks } from '@lucide/vue'
import type { SupplyReport } from '@/api/admin/suppliers'
import { useAuthStore } from '@/stores'
import { formatCount } from '@/utils/supplierReport'
import { usd, exactUSD } from '@/utils/supplyOperations'

const { t } = useI18n()
const auth = useAuthStore()
const props = defineProps<{ summary: SupplyReport['summary']; month: string }>()
function billing(status?: string) {
  return { path: '/admin/supplier-settlements', query: { status, period_month: props.month } }
}
</script>

<style scoped>
.queue { display: flex; flex-direction: column; gap: 8px; }
.queue h3 { font-size: 14px; font-weight: 550; }
.queue-rows { display: grid; flex: auto; font-size: 13px; }
.queue-rows a { display: grid; align-items: center; grid-template-columns: 16px 1fr auto 14px; gap: 9px; min-height: 38px; padding: 6px 4px; }
.queue-rows a + a { border-top: 1px solid var(--line); }
.queue-rows a:hover { background: var(--soft); }
.queue-rows svg { height: 15px; width: 15px; color: var(--muted); }
.queue-rows b { font-variant-numeric: tabular-nums; font-weight: 600; overflow-wrap: anywhere; }
.queue-rows .amber { color: #ac4b04; background: #ffad221f; padding: 0 8px; line-height: 22px; border-radius: 99px; }
:global(.dark) .queue-rows .amber { color: #ffd188; }
</style>
