<template>
  <AppLayout>
    <div class="space-y-6 ops" :class="{ 'workspace-report': report }">
      <header class="workspace-heading">
        <div>
          <h1>{{ t(report ? 'workspace.providerUsage' : 'workspace.operations') }}</h1>
          <p class="mt-1">{{ t(report ? 'supplyOps.intro' : 'supplyOps.overview') }}</p>
        </div>
        <div class="workspace-tools">
          <span v-if="updated && !failed" class="workspace-caption">{{ t('supplyOps.updated', { time: updated }) }}</span>
          <button class="workspace-icon" :aria-label="t('supplyOps.refresh')" :disabled="loading" @click="load()">
            <RefreshCw :class="{ 'animate-spin': loading }" />
          </button>
          <button class="btn btn-secondary btn-sm" @click="guide = true"><Compass /> {{ t('supplyOps.guide') }}</button>
        </div>
      </header>

      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="workspace-tools">
          <div class="segment-group" role="group" :aria-label="t('supplyOps.period')">
            <button v-for="key in presets" :key="key" :aria-pressed="preset === key" @click="choose(key)">
              {{ t('supplyOps.' + key) }}
            </button>
          </div>
          <form v-if="report" class="workspace-tools dates" @submit.prevent="applyDates">
            <input v-model="start" type="date" class="input" :aria-label="t('supplyOps.start')" required>
            <span class="workspace-caption">–</span>
            <input v-model="end" type="date" class="input" :aria-label="t('supplyOps.end')" required>
            <button class="btn btn-secondary btn-sm">{{ t('supplyOps.apply') }}</button>
          </form>
        </div>
        <span v-if="data" class="workspace-caption tabular-nums">{{ rangeLabel }} · {{ data.timezone }}</span>
      </div>
      <form v-if="report" class="workspace-tools filter" @submit.prevent="search">
        <label class="workspace-search">
          <Search />
          <input v-model.trim="text" class="input" type="search" :placeholder="t('supplyOps.search')" :aria-label="t('supplyOps.search')" maxlength="100">
        </label>
        <button class="btn btn-secondary btn-sm">{{ t('supplyOps.apply') }}</button>
        <button v-if="filtered" class="workspace-chip" type="button" :aria-label="t('supplyOps.clear')" @click="clear">
          <span class="max-w-44 truncate">{{ userID ? '#' + userID : applied }}</span> <X :size="13" />
        </button>
        <span class="workspace-caption">{{ t('supplyOps.scope') }}</span>
      </form>
      <div v-if="invalid" class="text-sm text-red-600" role="alert">{{ t('supplyOps.invalid') }}</div>
      <div v-if="failed" class="workspace-panel workspace-tools" role="alert">
        {{ t('supplyOps.failed') }}
        <button class="btn btn-secondary btn-sm" @click="load()">{{ t('supplyOps.refresh') }}</button>
      </div>
      <div v-if="!data && loading" class="flex justify-center py-16"><LoadingSpinner /></div>
      <template v-if="data && summary">
        <div class="workspace-grid" :class="{ five: report }" :aria-busy="loading">
          <MetricCard v-if="report" compact :label="t('supplyOps.official') + ' (USD)'" :value="usd(summary.official)"
            :title="exactUSD(summary.official)" :hint="summary.pending_requests ? t('supplyOps.pendingPrice', { n: summary.pending_requests }) : t('supplyOps.officialNote')">
            <template #indicator><ChartPie /></template>
          </MetricCard>
          <MetricCard compact :label="t('supplyOps.estimated') + ' (USD)'" :value="usd(summary.supply)"
            :title="exactUSD(summary.supply)" :hint="t('supplyOps.estimatedNote')">
            <template #indicator><CircleDollarSign /></template>
          </MetricCard>
          <MetricCard compact :label="t('supplyOps.charged') + ' (USD)'" :value="usd(summary.charged)"
            :title="exactUSD(summary.charged)" :hint="t('supplyOps.standard') + ' ' + usd(summary.standard)">
            <template #indicator><Wallet /></template>
          </MetricCard>
          <MetricCard compact :label="t('supplyOps.request')" :value="formatCount(summary.requests)"
            :hint="formatCount(summary.tokens) + ' tokens'" :title="t('supplyOps.tokenNote')">
            <template #indicator><Activity /></template>
          </MetricCard>
          <MetricCard compact :label="t('supplyOps.active')" :value="formatCount(summary.active)"
            :hint="t('supplyOps.activeHint', { n: summary.providers })" :title="t('supplyOps.activeNote')">
            <template #indicator><UsersRound /></template>
          </MetricCard>
        </div>
        <div v-if="!report || summary.requests" :class="{ split: !report }">
          <section v-if="summary.requests" class="workspace-panel spectrum">
            <div class="workspace-section">
              <h2>{{ t('supplyOps.trends') }}</h2>
              <div class="segment-group">
                <button v-for="item in charts" :key="item.key" :aria-pressed="item.key === metric" @click="metric = item.key">{{ item.label }}</button>
              </div>
            </div>
            <TrendChart :key="metric" class="mt-6" :values="data.trend.map(p => p[metric])"
              :labels="data.trend.map(p => p.bucket.slice(-5))" :label="chartLabel" :format="metric === 'supply' || metric === 'official' ? usd : compact" />
          </section>
          <section v-else-if="!summary.providers" class="workspace-panel spectrum setup">
            <h2>{{ t('supplyOps.first') }}</h2>
            <OperationsGuide class="mt-2" />
          </section>
          <section v-else class="workspace-panel spectrum inactive">
            <Activity :size="26" />
            <h2>{{ t('supplyOps.noTraffic') }}</h2>
            <p class="workspace-description max-w-sm">{{ t('supplyOps.noTrafficHint') }}</p>
            <div class="workspace-tools mt-2">
              <RouterLink to="/admin/suppliers" class="btn btn-secondary btn-sm">{{ t('workspace.suppliers') }}</RouterLink>
              <RouterLink to="/keys" class="btn btn-primary btn-sm">{{ t('workspace.gatewayKeys') }} <ArrowRight /></RouterLink>
            </div>
          </section>
          <OperationsQueue v-if="!report" :summary="summary" :month="data.statement_month" />
        </div>
        <p v-if="report && !summary.requests && summary.providers" class="workspace-description">{{ t('supplyOps.noTraffic') }}</p>
        <ProviderTable v-if="report || summary.providers" :data="data" :full="report" :filtered="filtered"
          @open="selected = $event" @clear="clear" @change="load" />
        <ProviderDetail v-if="selected" :row="selected" :period="data" @close="selected = undefined" />
      </template>
      <BaseDialog :show="guide" :title="t('supplyOps.guide')" @close="guide = false">
        <OperationsGuide />
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core'
import { Activity, ArrowRight, ChartPie, CircleDollarSign, Compass, RefreshCw, Search, UsersRound, Wallet, X } from '@lucide/vue'
import type { ReportPreset, SupplyProvider, SupplyQuery, SupplyReport } from '@/api/admin/suppliers'
import { suppliersAPI } from '@/api/admin/suppliers'
import { compact, formatCount, offsetDay } from '@/utils/supplierReport'
import { exactUSD, usd } from '@/utils/supplyOperations'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import MetricCard from '@/components/workspace/MetricCard.vue'
import TrendChart from '@/components/workspace/TrendChart.vue'
import OperationsGuide from '@/components/admin/supply/OperationsGuide.vue'
import OperationsQueue from '@/components/admin/supply/OperationsQueue.vue'
import ProviderDetail from '@/components/admin/supply/ProviderDetail.vue'
import ProviderTable from '@/components/admin/supply/ProviderTable.vue'

const props = withDefaults(defineProps<{ report?: boolean }>(), { report: false })
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const visibility = useDocumentVisibility()
const presets: ReportPreset[] = ['today', 'yesterday', '7d', 'month', 'last_month']
const preset = ref<ReportPreset>()
const start = ref('')
const end = ref('')
const custom = ref<SupplyQuery>({})
const text = ref('')
const applied = ref('')
const userID = ref<number>()
const filtered = computed(() => Boolean(applied.value || userID.value))
const data = ref<SupplyReport>()
const summary = computed(() => data.value?.summary)
const updated = ref('')
const guide = ref(false)
const loading = ref(false)
const failed = ref(false)
const invalid = ref(false)
const selected = ref<SupplyProvider>()
const metric = ref<'official' | 'supply' | 'requests' | 'tokens'>(props.report ? 'official' : 'supply')
const charts = computed(() => [
  { key: 'official', label: t('supplyOps.official') },
  { key: 'supply', label: t('supplyOps.estimated') },
  { key: 'requests', label: t('supplyOps.request') },
  { key: 'tokens', label: 'Tokens' }
] as const)
const chartLabel = computed(() => charts.value.find(c => c.key === metric.value)?.label || '')
const rangeLabel = computed(() => {
  const d = data.value
  if (!d) return ''
  return d.start_date === d.end_date ? d.start_date : d.start_date + ' – ' + d.end_date
})

let request: AbortController | undefined
let page = 1
async function load(next = page, quiet = false) {
  request?.abort()
  const active = new AbortController()
  request = active
  page = next
  loading.value = true
  failed.value = false
  if (!quiet) {
    invalid.value = false
    selected.value = undefined
    data.value = undefined
    updated.value = ''
  }
  try {
    const result = await suppliersAPI.report({
      ...(preset.value ? { preset: preset.value } : custom.value),
      page, page_size: props.report ? 20 : 5, user_id: userID.value, search: applied.value || undefined
    }, active.signal)
    if (active.signal.aborted) return
    data.value = result
    updated.value = new Date().toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit' })
    start.value = result.start_date
    end.value = result.end_date
  } catch (e) {
    if (active.signal.aborted) return
    if ((e as { reason?: string }).reason === 'INVALID_SUPPLY_DATES') invalid.value = true
    else failed.value = true
  } finally {
    if (!active.signal.aborted) loading.value = false
  }
}

function choose(key: ReportPreset) {
  preset.value = key
  invalid.value = false
  void load(1)
}
function applyDates() {
  const valid = (day: string) => /^\d{4}-\d{2}-\d{2}$/.test(day) && Number.isFinite(Date.parse(day)) && offsetDay(day, 0) === day
  if (!valid(start.value) || !valid(end.value) || start.value > end.value || end.value > offsetDay(start.value, 365)) {
    invalid.value = true
    return
  }
  invalid.value = false
  preset.value = undefined
  custom.value = { start_date: start.value, end_date: end.value }
  void load(1)
}
function search() {
  userID.value = undefined
  applied.value = text.value
  if (route.query.user_id) {
    // Avoid storing provider emails in navigation history.
    const rest = { ...route.query }
    delete rest.user_id
    void router.replace({ query: rest })
  } else {
    void load(1)
  }
}
function clear() {
  text.value = ''
  search()
}
watch(() => [props.report, route.query.user_id, route.query.start_date, route.query.end_date], () => {
  guide.value = false
  selected.value = undefined
  invalid.value = false
  const id = Number(route.query.user_id)
  userID.value = props.report && Number.isSafeInteger(id) && id > 0 ? id : undefined
  if (!props.report || userID.value) text.value = applied.value = ''
  if (props.report && route.query.start_date && route.query.end_date) {
    start.value = String(route.query.start_date)
    end.value = String(route.query.end_date)
    applyDates()
  } else {
    choose(props.report ? 'month' : 'today')
  }
}, { immediate: true })
useIntervalFn(() => {
  if (!props.report && visibility.value === 'visible' && !loading.value && !selected.value && !guide.value) void load(1, true)
}, 60_000)
onUnmounted(() => request?.abort())
</script>

<style scoped>
.ops { min-width: 0; }
.workspace-grid :deep(svg) { width: 16px; height: 16px; color: var(--muted); }
.workspace-heading { align-items: center; }
.workspace-section h2 { color: var(--ink); }
.split { display: grid; grid-template-columns: minmax(0, 1.9fr) minmax(310px, 1fr); gap: 16px; }
.inactive { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 12px; padding: 32px; text-align: center; }
.inactive > svg { color: var(--muted); }
.filter .workspace-search { width: min(295px, 100%); }
.filter .workspace-caption { margin-left: auto; }
@media(max-width: 1140px) {
  .split { grid-template-columns: 1fr; }
  .filter .workspace-caption { margin-left: 0; }
}
@media(max-width: 639px) {
  .ops .segment-group { width: 100%; }
  .ops .segment-group button { flex: 1 0 auto; font-size: 13px; padding: 6px 8px; }
  .dates { display: grid; grid-template-columns: minmax(0,1fr) auto minmax(0,1fr) auto; width: 100%; gap: 5px; }
  .dates input.input { min-width: 0; width: 100%; padding-inline: 4px; font-size: 12px; }
  .filter .workspace-search { flex: 1 1 200px; }
  .filter .workspace-caption { width: 100%; }
}
</style>
