<template>
  <AppLayout>
    <div class="workspace-report space-y-6">
      <div class="space-y-3">
        <WorkspaceHeading :title="t('workspace.usage')" :description="t('report.description')" />
        <div class="workspace-tools">
          <div class="segment-group">
            <button v-for="days in [7, 14, 30]" :key="days" :aria-pressed="preset === days"
              @click="preset = days">{{ t('report.days', { days }) }}</button>
          </div>
          <div class="workspace-tools w-full sm:w-auto">
            <input type="date" class="input" :value="start" :max="today" :aria-label="t('report.start')" @change="chooseDate('start', $event)">
            <span class="workspace-description">{{ t('report.to') }}</span>
            <input type="date" class="input" :value="end" :max="today" :aria-label="t('report.end')" @change="chooseDate('end', $event)">
          </div>
        </div>
        <p v-if="today && !dates.length" class="text-sm text-red-600" role="alert">{{ t('report.rangeError') }}</p>
      </div>
      <form class="workspace-tools" @submit.prevent="query">
        <select v-model="mode" class="input w-40" :aria-label="t('market.access')">
          <option value="">{{ t('market.allModes') }}</option>
          <option value="subscription">{{ t('market.subscription') }}</option>
          <option value="api">{{ t('market.api') }}</option>
        </select>
        <label class="workspace-search">
          <Search />
          <input v-model="search" type="search" class="input" :aria-label="t('report.accountHint')" :placeholder="t('report.accountHint')" maxlength="120">
        </label>
        <button type="submit" class="btn btn-secondary" :disabled="loading || !dates.length">{{ t('report.check') }}</button>
        <button v-if="applied" type="button" class="workspace-chip" :aria-label="t('report.reset')" @click="search = applied = ''">
          <span class="max-w-48 truncate">{{ applied }}</span><X :size="14" />
        </button>
        <RouterLink to="/supplier/settlements" class="workspace-description ml-auto flex items-center gap-1 hover:underline">
          <FileText :size="15" />{{ t('report.statementHint') }}
        </RouterLink>
      </form>

      <div v-if="loading || (!today && !load.failed)" class="flex justify-center py-12"><LoadingSpinner /></div>
      <EmptyState v-else-if="failed" :title="t('workspace.loadFailed')" :action-text="t('workspace.retry')" @action="attempt++" />
      <template v-else-if="dates.length">
        <div class="workspace-grid">
          <MetricCard :label="t('report.volume')" :value="formatAmount(total.settlement)" :hint="t('report.estimateHint')">
            <div class="font-medium tabular-nums">{{ start }} {{ t('report.to') }} {{ end }}</div>
            <div class="workspace-caption">{{ t('report.standard') }} · {{ formatAmount(total.cost) }}</div>
          </MetricCard>
          <MetricCard :label="t('report.requests')" :value="formatCount(total.requests)" :detail="'Tokens ' + compact(total.total_tokens)"
            :title="formatCount(total.total_tokens) + ' tokens'" :hint="t('report.daysActive', {days: activeDays, count: dates.length})" />
          <MetricCard :label="t('report.peak')" :value="formatCount(peak)" :unit="t('monitor.count')"
            :detail="t('report.peakNote')" :hint="peak ? points.find(p => p.active_accounts === peak)?.date : t('report.activeHint')" />
          <MetricCard :label="t('report.dailyAvg')" :value="formatRate(total.active_accounts / dates.length)" :unit="t('monitor.count')"
            :detail="t('report.avgNote', {days: dates.length})" :hint="t('report.activeDays') + ' · ' + formatCount(total.active_accounts)" />
        </div>
        <SupplierCallTable :filter="filter" :timezone="load.data?.timezone" />
        <details class="space-y-4">
          <summary class="cursor-pointer text-sm font-medium">{{ t('market.daily') }}</summary>
        <section class="workspace-panel spectrum space-y-6">
          <div>
            <h2>{{ t('report.trend') }}</h2>
            <p class="workspace-description mt-2">{{ t('report.trendNote') }}</p>
          </div>
          <TrendChart v-if="total.requests" :label="t('report.rate')" :labels="dates.map(day => day.slice(5))"
            :values="points.map(item => item.settlement)" :format="formatAmount" />
          <EmptyState v-else :icon="ChartNoAxesCombined" :title="t('monitor.empty')" />
        </section>
        <section class="workspace-panel spectrum space-y-6">
          <div>
            <h2>{{ t('report.detail') }}</h2>
            <p class="workspace-description mt-2">{{ t('report.dateZone', { timezone: load.data?.timezone }) }}</p>
          </div>
          <div class="grid gap-3 md:grid-cols-2">
            <ReportDay v-for="point in reverseDays" :key="point.date" :point="point" :today="point.date === today" />
            <ReportDay :point="total" :days="dates.length" />
          </div>
        </section>
        </details>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChartNoAxesCombined, FileText, Search, X } from '@lucide/vue'
import { supplierAPI, type SupplierReportPoint } from '@/api/supplier'
import { compact, emptyReportPoint, fillReport, formatAmount, formatCount, formatRate, offsetDay, reportDates } from '@/utils/supplierReport'
import { useWorkloadStore } from '@/stores/workload'
import AppLayout from '@/components/layout/AppLayout.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import MetricCard from '@/components/workspace/MetricCard.vue'
import TrendChart from '@/components/workspace/TrendChart.vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import SupplierCallTable from './components/SupplierCallTable.vue'
import type { SupplyMode } from '@/api/supplyCatalog'
import ReportDay from './components/ReportDay.vue'

const { t } = useI18n()
const load = useWorkloadStore()
const today = computed(() => load.data?.observed_at.slice(0, 10) ?? '')
const preset = ref(7)
const custom = ref({ start: '', end: '' })
const start = computed(() => preset.value && today.value ? offsetDay(today.value, 1 - preset.value) : custom.value.start)
const end = computed(() => preset.value ? today.value : custom.value.end)
const dates = computed(() => end.value <= today.value ? reportDates(start.value, end.value) : [])
function chooseDate(field: 'start' | 'end', event: Event) {
  custom.value = { start: start.value, end: end.value, [field]: (event.target as HTMLInputElement).value }
  preset.value = 0
}

const search = ref('')
const applied = ref('')
const mode = ref<SupplyMode | ''>('')
const filter = computed(() => ({
  start_date: start.value, end_date: end.value, platform: load.platform, search: applied.value, supply_mode: mode.value
}))
const attempt = ref(0)
const loading = ref(false)
const failed = ref(false)
const points = ref<SupplierReportPoint[]>([])
const reverseDays = computed(() => [...points.value].reverse())
const peak = computed(() => Math.max(0, ...points.value.map(p => p.active_accounts)))
const activeDays = computed(() => points.value.filter(p => p.requests > 0).length)
const total = computed(() => {
  const row = emptyReportPoint('')
  for (const point of points.value) {
    row.requests += point.requests
    row.input_tokens += point.input_tokens
    row.output_tokens += point.output_tokens
    row.total_tokens += point.total_tokens
    row.active_accounts += point.active_accounts
    row.cost += point.cost
    row.settlement += point.settlement
  }
  return row
})
function query() {
  applied.value = search.value.trim()
  attempt.value++
}
watch(search, value => { if (!value) applied.value = '' })

watch([dates, filter, attempt], async ([keys, params], _, onCleanup) => {
  failed.value = false
  loading.value = keys.length > 0
  if (!keys.length) return
  const request = new AbortController()
  onCleanup(() => request.abort())
  try {
    const result = await supplierAPI.report(params, request.signal)
    if (!request.signal.aborted) points.value = fillReport(keys, result)
  } catch {
    if (!request.signal.aborted) failed.value = true
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}, { immediate: true })
</script>
