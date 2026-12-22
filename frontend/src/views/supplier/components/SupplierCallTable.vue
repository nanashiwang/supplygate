<template>
  <section class="workspace-panel min-w-0 space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2>{{ t('market.calls') }} <span class="workspace-caption">· {{ formatCount(total) }}</span></h2>
      <span class="workspace-caption">{{ timezone }} · USD</span>
    </div>
    <div v-if="loading" class="flex justify-center py-8"><LoadingSpinner /></div>
    <EmptyState v-else-if="failed" :title="t('workspace.loadFailed')" :action-text="t('workspace.retry')" @action="attempt++" />
    <EmptyState v-else-if="!rows.length" :title="t('monitor.empty')" />
    <div v-else class="overflow-x-auto">
      <table class="w-full text-left text-sm tabular-nums">
        <thead class="workspace-caption">
          <tr>
            <th>{{ t('market.time') }}</th><th>{{ t('market.channel') }} / {{ t('market.model') }}</th>
            <th>{{ t('market.usage') }}</th><th>{{ t('market.official') }}</th>
            <th>{{ t('market.discount') }}</th><th>{{ t('market.settled') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
          <tr v-for="row in rows" :key="row.id">
            <td>
              <span>{{ timestamp(row.created_at) }}</span>
              <small class="workspace-caption block">{{ t('market.account') }} #{{ row.account_id }}</small>
            </td>
            <td>
              <span class="font-mono text-xs">{{ row.model }}</span>
              <small v-if="row.channel" class="workspace-caption block">{{ t('market.' + row.supply_mode) }} · {{ row.channel }}</small>
            </td>
            <td>
              <span v-if="row.image_count">{{ t('market.images', { n: row.image_count }) }}</span>
              <span v-else>{{ formatCount(row.input_tokens + row.output_tokens + row.cache_creation_tokens + row.cache_read_tokens) }} tokens</span>
              <small class="workspace-caption block">{{ formatCount(row.input_tokens) }} ↑ / {{ formatCount(row.output_tokens) }} ↓</small>
              <small v-if="row.cache_read_tokens" class="workspace-caption block">{{ t('market.read') }} · {{ formatCount(row.cache_read_tokens) }}</small>
              <small v-if="row.cache_creation_tokens" class="workspace-caption block">{{ t('market.write') }} · {{ formatCount(row.cache_creation_tokens) }}</small>
            </td>
            <td :data-label="t('market.official')">{{ row.pending ? '—' : priceUSD(row.total_cost) }}</td>
            <td :data-label="t('market.discount')">{{ formatPercent(row.discount) }}</td>
            <td class="font-semibold" :data-label="t('market.settled')"><span v-if="row.pending" class="text-amber-600">{{ t('market.pending') }}</span>
              <span v-else class="text-emerald-700 dark:text-emerald-400">{{ priceUSD(row.actual_cost) }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <Pagination v-if="total > size" v-model:page="page" :total="total" :page-size="size" :show-page-size-selector="false" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { supplierAPI, type SupplierReportParams, type SupplierUsage } from '@/api/supplier'
import { priceUSD, formatPercent } from '@/api/supplyCatalog'
import { formatCount } from '@/utils/supplierReport'
import EmptyState from '@/components/common/EmptyState.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'

const props = defineProps<{ filter: SupplierReportParams; timezone?: string }>()
const { t } = useI18n()
const page = ref(1)
const size = 20
const total = ref(0)
const rows = ref<SupplierUsage[]>([])
const loading = ref(false)
const failed = ref(false)
const attempt = ref(0)
const time = computed(() => new Intl.DateTimeFormat('sv-SE', {
  timeZone: props.timezone, year: 'numeric', month: '2-digit', day: '2-digit',
  hour: '2-digit', minute: '2-digit', second: '2-digit'
}))
function timestamp(value: string) {
  return time.value.format(new Date(value))
}
watch(() => props.filter, () => { page.value = 1 }, { flush: 'sync' })
watch([page, attempt, () => props.filter], async (_, __, onCleanup) => {
  let active = true
  onCleanup(() => { active = false })
  loading.value = true
  failed.value = false
  try {
    const result = await supplierAPI.dashboardRecent({ ...props.filter, page: page.value, page_size: size })
    if (!active) return
    rows.value = result.items
    total.value = result.total
  } catch {
    if (active) failed.value = true
  } finally {
    if (active) loading.value = false
  }
}, { immediate: true })
</script>

<style scoped>
th, td { padding: .85rem .65rem; white-space: nowrap; }
th { font-weight: 500; }
td:last-child, th:last-child { text-align: right; }
@media (max-width: 767px) {
  table,tbody { display: block; }
  thead { position: absolute; clip-path: inset(50%); height: 1px; width: 1px; overflow: hidden; }
  tr { display: grid; grid-template-columns: 1fr 1fr; gap: .7rem; padding: 1rem 0; }
  td { padding: 0; white-space: normal; overflow-wrap: anywhere; font-size: .8rem; }
  td:nth-child(even) { text-align: right; }
  [data-label]::before { content: attr(data-label); display: block; color: var(--muted); font-size: .75rem; font-weight: 400; }
}
</style>
