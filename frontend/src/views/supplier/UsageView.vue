<template>
  <AppLayout>
    <div class="workspace-report space-y-5">
      <WorkspaceHeading :title="t('workspace.usage')" :description="t('report.description')">
        <RouterLink to="/supplier/dashboard" class="btn btn-secondary btn-sm">
          <Activity :size="15" />{{ t('report.liveMonitor') }}
        </RouterLink>
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          :disabled="loading || !dates.length || activeTab === 'calls'"
          @click="exportActiveTab"
        >
          <Download :size="15" />{{ t('report.exportCsv') }}
        </button>
        <RouterLink to="/supplier/settlements" class="btn btn-secondary btn-sm">
          <FileText :size="15" />{{ t('workspace.financeStatements') }}
        </RouterLink>
      </WorkspaceHeading>

      <!-- Filter Card -->
      <section class="bill-card space-y-3">
        <div class="workspace-tools">
          <div class="segment-group">
            <button v-for="days in [7, 14, 30, 60]" :key="days" :aria-pressed="preset === days" @click="preset = days">
              {{ t('report.days', { days }) }}
            </button>
          </div>
          <div class="workspace-tools w-full sm:w-auto">
            <input type="date" class="input" :value="start" :max="today" :aria-label="t('report.start')" @change="chooseDate('start', $event)" />
            <span class="workspace-description">{{ t('report.to') }}</span>
            <input type="date" class="input" :value="end" :max="today" :aria-label="t('report.end')" @change="chooseDate('end', $event)" />
          </div>
        </div>

        <form class="workspace-tools" @submit.prevent="query">
          <select v-model="mode" class="input w-40" :aria-label="t('market.access')">
            <option value="">{{ t('market.allModes') }}</option>
            <option value="subscription">{{ t('market.subscription') }}</option>
            <option value="api">{{ t('market.api') }}</option>
          </select>
          <label class="workspace-search">
            <Search />
            <input
              v-model="search"
              type="search"
              class="input"
              :aria-label="t('report.accountHint')"
              :placeholder="t('report.accountHint')"
              maxlength="120"
            />
          </label>
          <button type="submit" class="btn btn-primary btn-sm" :disabled="loading || !dates.length">
            {{ t('report.check') }}
          </button>
          <button v-if="applied" type="button" class="workspace-chip" :aria-label="t('report.reset')" @click="clearSearch">
            <span class="max-w-48 truncate">{{ applied }}</span><X :size="14" />
          </button>
        </form>

        <p v-if="today && !dates.length" class="text-sm text-rose-600" role="alert">{{ t('report.rangeError') }}</p>
      </section>

      <!-- Info Notice Banner -->
      <div class="bill-notice">
        <Info :size="16" class="mt-0.5 shrink-0 text-sky-600 dark:text-sky-400" />
        <div class="min-w-0 flex-1 space-y-1.5 text-xs leading-5">
          <p>
            {{ t('report.noticeBanner', { timezone: billTimezone }) }}
            <RouterLink to="/supplier/dashboard" class="ml-1 font-medium text-primary-600 hover:underline dark:text-primary-400">
              {{ t('report.liveMonitor') }} →
            </RouterLink>
          </p>
          <details class="text-gray-600 dark:text-dark-300">
            <summary class="cursor-pointer font-medium text-gray-700 dark:text-dark-200">{{ t('report.billExplainTitle') }}</summary>
            <p class="mt-1">{{ t('report.billExplainBody') }}</p>
          </details>
        </div>
      </div>

      <div v-if="loading || (!today && !load.failed)" class="flex justify-center py-12"><LoadingSpinner /></div>
      <EmptyState v-else-if="failed" :title="t('workspace.loadFailed')" :action-text="t('workspace.retry')" @action="attempt++" />

      <template v-else-if="dates.length">
        <!-- 4 Summary Stat Cards -->
        <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <div class="bill-stat-card">
            <div class="bill-stat-label">{{ t('report.officialCostCard') }}</div>
            <div class="bill-stat-value tabular-nums">{{ formatAmount(summary.official_cost) }}</div>
            <div class="bill-stat-sub text-emerald-700 dark:text-emerald-400">
              {{ t('report.estimatedIncomeSub', { amount: formatAmount(summary.settled_amount) }) }}
            </div>
          </div>

          <div class="bill-stat-card">
            <div class="bill-stat-label">{{ t('report.requests') }}</div>
            <div class="bill-stat-value tabular-nums">{{ formatCount(summary.requests) }}</div>
            <div class="bill-stat-sub">{{ t('report.daysActive', { days: activeDays, count: dates.length }) }}</div>
          </div>

          <div class="bill-stat-card">
            <div class="bill-stat-label">{{ t('report.activeAccountsCard') }}</div>
            <div class="bill-stat-value tabular-nums">
              {{ formatCount(summary.active_accounts) }}
              <span class="ml-1 text-sm font-normal text-gray-500 dark:text-dark-400">{{ t('monitor.count') }}</span>
            </div>
            <div class="bill-stat-sub">{{ t('report.activeAccountsHint') }}</div>
          </div>

          <div class="bill-stat-card" :title="formatCount(summary.total_tokens) + ' tokens'">
            <div class="bill-stat-label">{{ t('report.totalTokensCard') }}</div>
            <div class="bill-stat-value tabular-nums">{{ compact(summary.total_tokens) }}</div>
            <div class="bill-stat-sub tabular-nums">
              {{ t('report.tokensBreakdownSub', { input: compact(summary.input_tokens), output: compact(summary.output_tokens) }) }}
            </div>
          </div>
        </div>

        <!-- Daily Trend Chart -->
        <section class="bill-card spectrum space-y-4">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 class="text-sm font-semibold">{{ t('report.trend') }}</h2>
              <p class="workspace-caption mt-1">{{ start }} {{ t('report.to') }} {{ end }} · {{ billTimezone }}</p>
            </div>
            <div class="segment-group">
              <button type="button" :aria-pressed="chartMetric === 'settlement'" @click="chartMetric = 'settlement'">
                {{ t('report.metricSettlement') }}
              </button>
              <button type="button" :aria-pressed="chartMetric === 'cost'" @click="chartMetric = 'cost'">
                {{ t('report.metricOfficial') }}
              </button>
              <button type="button" :aria-pressed="chartMetric === 'requests'" @click="chartMetric = 'requests'">
                {{ t('report.metricRequests') }}
              </button>
            </div>
          </div>
          <TrendChart
            v-if="summary.requests > 0"
            :label="chartLabel"
            :labels="dates.map(day => day.slice(5))"
            :values="chartValues"
            :format="chartFormatter"
          />
          <EmptyState v-else :icon="ChartNoAxesCombined" :title="t('monitor.empty')" />
        </section>

        <!-- Multi-Dimension Breakdown Tabs -->
        <section class="bill-card space-y-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="tabs">
              <button
                v-for="tab in breakdownTabs"
                :key="tab.id"
                type="button"
                class="tab"
                :class="{ 'tab-active': activeTab === tab.id }"
                :aria-pressed="activeTab === tab.id"
                @click="activeTab = tab.id"
              >
                <span>{{ tab.label }}</span>
                <span v-if="tab.count !== null" class="tab-badge tabular-nums">{{ tab.count }}</span>
              </button>
            </div>
            <span class="workspace-caption">{{ billTimezone }} · USD</span>
          </div>

          <!-- By Day -->
          <div v-if="activeTab === 'day'" class="overflow-x-auto">
            <table class="bill-table w-full min-w-[640px] text-sm tabular-nums">
              <thead>
                <tr>
                  <th class="text-left">{{ t('report.colDate') }}</th>
                  <th class="text-right">{{ t('report.colActiveAccounts') }}</th>
                  <th class="text-right">{{ t('report.colRequests') }}</th>
                  <th class="text-right">{{ t('report.colTokens') }}</th>
                  <th class="text-right">{{ t('report.colOfficialCost') }}</th>
                  <th class="text-right">{{ t('report.colEstSettlement') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="point in reverseDays" :key="point.date">
                  <td class="font-medium">
                    {{ point.date }}
                    <span v-if="point.date === today" class="ml-1.5 rounded bg-sky-100 px-1.5 py-0.5 text-[11px] font-medium text-sky-700 dark:bg-sky-900/40 dark:text-sky-300">
                      {{ t('report.todayEstimate') }}
                    </span>
                  </td>
                  <td class="text-right">{{ formatCount(point.active_accounts) }}</td>
                  <td class="text-right">{{ formatCount(point.requests) }}</td>
                  <td class="text-right" :title="formatCount(point.total_tokens)">{{ compact(point.total_tokens) }}</td>
                  <td class="text-right">{{ formatAmount(point.cost) }}</td>
                  <td class="text-right font-semibold text-emerald-700 dark:text-emerald-400">{{ formatAmount(point.settlement) }}</td>
                </tr>
              </tbody>
              <tfoot>
                <tr class="font-semibold">
                  <td>{{ t('report.total', { days: dates.length }) }}</td>
                  <td class="text-right">{{ formatCount(summary.active_accounts) }}</td>
                  <td class="text-right">{{ formatCount(summary.requests) }}</td>
                  <td class="text-right">{{ compact(summary.total_tokens) }}</td>
                  <td class="text-right">{{ formatAmount(summary.official_cost) }}</td>
                  <td class="text-right text-emerald-700 dark:text-emerald-400">{{ formatAmount(summary.settled_amount) }}</td>
                </tr>
              </tfoot>
            </table>
          </div>

          <!-- By Account -->
          <div v-else-if="activeTab === 'account'" class="overflow-x-auto">
            <EmptyState v-if="!byAccount.length" :title="t('monitor.empty')" />
            <table v-else class="bill-table w-full min-w-[680px] text-sm tabular-nums">
              <thead>
                <tr>
                  <th class="text-left">{{ t('report.colAccount') }}</th>
                  <th class="text-left">{{ t('report.colVendorChannel') }}</th>
                  <th class="text-left">{{ t('report.colMode') }}</th>
                  <th class="text-right">{{ t('report.colRequests') }}</th>
                  <th class="text-right">{{ t('report.colTokens') }}</th>
                  <th class="text-right">{{ t('report.colOfficialCost') }}</th>
                  <th class="text-right">{{ t('report.colEstSettlement') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in byAccount" :key="row.account_id">
                  <td>
                    <button
                      type="button"
                      class="text-left font-medium text-primary-600 hover:underline dark:text-primary-400"
                      :title="t('report.filterByAccountHint')"
                      @click="filterByAccount(row.account_id)"
                    >
                      {{ row.account_name || `${t('market.account')} #${row.account_id}` }}
                    </button>
                    <span class="workspace-caption ml-1.5">#{{ row.account_id }}</span>
                    <span v-if="row.withdrawn" class="ml-1.5 rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-500 dark:bg-dark-800 dark:text-dark-400">
                      {{ t('report.withdrawnTag') }}
                    </span>
                  </td>
                  <td>
                    <div class="flex items-center gap-1.5">
                      <PlatformIcon v-if="row.platform" :platform="row.platform" size="xs" />
                      <span>{{ row.channel || (row.platform ? platformName(row.platform) : '—') }}</span>
                    </div>
                  </td>
                  <td>{{ row.supply_mode ? t('market.' + row.supply_mode) : '—' }}</td>
                  <td class="text-right">{{ formatCount(row.requests) }}</td>
                  <td class="text-right" :title="formatCount(row.total_tokens)">{{ compact(row.total_tokens) }}</td>
                  <td class="text-right">{{ formatAmount(row.official_cost) }}</td>
                  <td class="text-right font-semibold text-emerald-700 dark:text-emerald-400">{{ formatAmount(row.settled_amount) }}</td>
                </tr>
              </tbody>
            </table>
          </div>

          <!-- By Channel / Vendor -->
          <div v-else-if="activeTab === 'channel'" class="overflow-x-auto">
            <EmptyState v-if="!byChannel.length" :title="t('monitor.empty')" />
            <table v-else class="bill-table w-full min-w-[640px] text-sm tabular-nums">
              <thead>
                <tr>
                  <th class="text-left">{{ t('report.colVendorChannel') }}</th>
                  <th class="text-left">{{ t('report.colMode') }}</th>
                  <th class="text-right">{{ t('report.colActiveAccounts') }}</th>
                  <th class="text-right">{{ t('report.colRequests') }}</th>
                  <th class="text-right">{{ t('report.colTokens') }}</th>
                  <th class="text-right">{{ t('report.colOfficialCost') }}</th>
                  <th class="text-right">{{ t('report.colEstSettlement') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(row, idx) in byChannel" :key="idx">
                  <td>
                    <div class="flex items-center gap-1.5 font-medium">
                      <PlatformIcon v-if="row.platform" :platform="row.platform" size="xs" />
                      <span>{{ row.channel || (row.platform ? platformName(row.platform) : '—') }}</span>
                    </div>
                  </td>
                  <td>{{ row.supply_mode ? t('market.' + row.supply_mode) : '—' }}</td>
                  <td class="text-right">{{ formatCount(row.active_accounts) }}</td>
                  <td class="text-right">{{ formatCount(row.requests) }}</td>
                  <td class="text-right" :title="formatCount(row.total_tokens)">{{ compact(row.total_tokens) }}</td>
                  <td class="text-right">{{ formatAmount(row.official_cost) }}</td>
                  <td class="text-right font-semibold text-emerald-700 dark:text-emerald-400">{{ formatAmount(row.settled_amount) }}</td>
                </tr>
              </tbody>
            </table>
          </div>

          <!-- By Model -->
          <div v-else-if="activeTab === 'model'" class="overflow-x-auto">
            <EmptyState v-if="!byModel.length" :title="t('monitor.empty')" />
            <table v-else class="bill-table w-full min-w-[640px] text-sm tabular-nums">
              <thead>
                <tr>
                  <th class="text-left">{{ t('report.colModel') }}</th>
                  <th class="text-left">{{ t('supply.platform') }}</th>
                  <th class="text-right">{{ t('report.colRequests') }}</th>
                  <th class="text-right">{{ t('report.colTokens') }}</th>
                  <th class="text-right">{{ t('report.colOfficialCost') }}</th>
                  <th class="text-right">{{ t('report.colEstSettlement') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in byModel" :key="row.model">
                  <td class="font-mono text-xs font-medium">{{ row.model }}</td>
                  <td>
                    <div class="flex items-center gap-1.5">
                      <PlatformIcon v-if="row.platform" :platform="row.platform" size="xs" />
                      <span>{{ row.platform ? platformName(row.platform) : '—' }}</span>
                    </div>
                  </td>
                  <td class="text-right">{{ formatCount(row.requests) }}</td>
                  <td class="text-right">
                    <div>{{ compact(row.total_tokens) }}</div>
                    <div class="workspace-caption text-[11px]">{{ compact(row.input_tokens) }} ↑ / {{ compact(row.output_tokens) }} ↓</div>
                  </td>
                  <td class="text-right">{{ formatAmount(row.official_cost) }}</td>
                  <td class="text-right font-semibold text-emerald-700 dark:text-emerald-400">{{ formatAmount(row.settled_amount) }}</td>
                </tr>
              </tbody>
            </table>
          </div>

          <!-- Per-call Details -->
          <div v-else class="space-y-3">
            <p v-if="dates.length > 31" class="rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:bg-amber-950/30 dark:text-amber-300">
              {{ t('report.recentClampedNotice', { start: recentFilter.start_date, end: recentFilter.end_date }) }}
            </p>
            <SupplierCallTable :filter="recentFilter" :timezone="billTimezone" />
          </div>
        </section>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Activity, ChartNoAxesCombined, Download, FileText, Info, Search, X } from '@lucide/vue'
import { supplierAPI, type SupplierBillBreakdown, type SupplierReportPoint } from '@/api/supplier'
import { compact, fillReport, formatAmount, formatCount, offsetDay, reportDates } from '@/utils/supplierReport'
import { downloadCsv } from '@/utils/csvExport'
import { platformName, useWorkloadStore } from '@/stores/workload'
import AppLayout from '@/components/layout/AppLayout.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import TrendChart from '@/components/workspace/TrendChart.vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import SupplierCallTable from './components/SupplierCallTable.vue'
import type { SupplyMode } from '@/api/supplyCatalog'

type BreakdownTab = 'day' | 'account' | 'channel' | 'model' | 'calls'
type ChartMetric = 'settlement' | 'cost' | 'requests'

const { t } = useI18n()
const route = useRoute()
const load = useWorkloadStore()

const today = computed(() => load.data?.observed_at.slice(0, 10) ?? '')
const preset = ref(7)
const custom = ref({ start: '', end: '' })
const start = computed(() => preset.value && today.value ? offsetDay(today.value, 1 - preset.value) : custom.value.start)
const end = computed(() => preset.value ? today.value : custom.value.end)
const dates = computed(() => end.value <= today.value ? reportDates(start.value, end.value, 60) : [])

function chooseDate(field: 'start' | 'end', event: Event) {
  custom.value = { start: start.value, end: end.value, [field]: (event.target as HTMLInputElement).value }
  preset.value = 0
}

const initialSearch = typeof route.query.search === 'string' ? route.query.search.trim() : ''
const search = ref(initialSearch)
const applied = ref(initialSearch)
const mode = ref<SupplyMode | ''>('')
const activeTab = ref<BreakdownTab>('day')
const chartMetric = ref<ChartMetric>('settlement')

const filter = computed(() => ({
  start_date: start.value,
  end_date: end.value,
  platform: load.platform,
  search: applied.value,
  supply_mode: mode.value
}))

const recentFilter = computed(() => {
  const recentStart = dates.value.length > 31 && end.value ? offsetDay(end.value, -30) : start.value
  return {
    ...filter.value,
    start_date: recentStart
  }
})

const attempt = ref(0)
const loading = ref(false)
const failed = ref(false)
const breakdown = ref<SupplierBillBreakdown | null>(null)
const points = ref<SupplierReportPoint[]>([])

const billTimezone = computed(() => breakdown.value?.timezone || load.data?.timezone || 'Asia/Shanghai')
const reverseDays = computed(() => [...points.value].reverse())
const byAccount = computed(() => breakdown.value?.by_account ?? [])
const byChannel = computed(() => breakdown.value?.by_channel ?? [])
const byModel = computed(() => breakdown.value?.by_model ?? [])
const activeDays = computed(() => points.value.filter(p => p.requests > 0).length)

const summary = computed(() => {
  if (breakdown.value) return breakdown.value.summary
  let official_cost = 0
  let settled_amount = 0
  let requests = 0
  let input_tokens = 0
  let output_tokens = 0
  let total_tokens = 0
  let active_accounts = 0
  for (const p of points.value) {
    official_cost += p.cost
    settled_amount += p.settlement
    requests += p.requests
    input_tokens += p.input_tokens
    output_tokens += p.output_tokens
    total_tokens += p.total_tokens
    active_accounts = Math.max(active_accounts, p.active_accounts)
  }
  return { official_cost, settled_amount, requests, active_accounts, input_tokens, output_tokens, total_tokens }
})

const breakdownTabs = computed(() => [
  { id: 'day' as const, label: t('report.tabByDay'), count: dates.value.length },
  { id: 'account' as const, label: t('report.tabByAccount'), count: byAccount.value.length },
  { id: 'channel' as const, label: t('report.tabByChannel'), count: byChannel.value.length },
  { id: 'model' as const, label: t('report.tabByModel'), count: byModel.value.length },
  { id: 'calls' as const, label: t('report.tabCalls'), count: null }
])

const chartLabel = computed(() => {
  if (chartMetric.value === 'cost') return t('report.metricOfficial')
  if (chartMetric.value === 'requests') return t('report.metricRequests')
  return t('report.metricSettlement')
})
const chartValues = computed(() => points.value.map(item => {
  if (chartMetric.value === 'cost') return item.cost
  if (chartMetric.value === 'requests') return item.requests
  return item.settlement
}))
const chartFormatter = computed(() => chartMetric.value === 'requests' ? formatCount : formatAmount)

function query() {
  applied.value = search.value.trim()
  attempt.value++
}
function clearSearch() {
  search.value = ''
  applied.value = ''
}
function filterByAccount(accountId: number) {
  const token = `#${accountId}`
  search.value = token
  applied.value = token
}

watch(search, value => { if (!value) applied.value = '' })
watch(() => route.query.search, val => {
  if (typeof val === 'string' && val.trim() !== applied.value) {
    search.value = val.trim()
    applied.value = val.trim()
  }
})

watch([dates, filter, attempt], async ([keys, params], _, onCleanup) => {
  failed.value = false
  loading.value = keys.length > 0
  if (!keys.length) return
  const request = new AbortController()
  onCleanup(() => request.abort())
  try {
    if (typeof supplierAPI.billBreakdown === 'function') {
      const result = await supplierAPI.billBreakdown(params, request.signal)
      if (!request.signal.aborted) {
        breakdown.value = result
        points.value = fillReport(keys, result.daily ?? [])
      }
    } else {
      const result = await supplierAPI.report(params, request.signal)
      if (!request.signal.aborted) {
        breakdown.value = null
        points.value = fillReport(keys, result)
      }
    }
  } catch {
    if (!request.signal.aborted) failed.value = true
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}, { immediate: true })

function exportActiveTab() {
  const rangeTag = `${start.value}_${end.value}`
  if (activeTab.value === 'day') {
    downloadCsv(
      `offline-bill-daily-${rangeTag}.csv`,
      [t('report.colDate'), t('report.colActiveAccounts'), t('report.colRequests'), t('report.colTokens'), t('report.colOfficialCost'), t('report.colEstSettlement')],
      reverseDays.value.map(p => [p.date, p.active_accounts, p.requests, p.total_tokens, p.cost, p.settlement])
    )
    return
  }
  if (activeTab.value === 'account') {
    downloadCsv(
      `offline-bill-accounts-${rangeTag}.csv`,
      [t('report.colAccount'), 'ID', t('report.colVendorChannel'), t('report.colMode'), t('report.colRequests'), t('report.colTokens'), t('report.colOfficialCost'), t('report.colEstSettlement')],
      byAccount.value.map(r => [r.account_name || `#${r.account_id}`, r.account_id, r.channel || r.platform, r.supply_mode ? t('market.' + r.supply_mode) : '', r.requests, r.total_tokens, r.official_cost, r.settled_amount])
    )
    return
  }
  if (activeTab.value === 'channel') {
    downloadCsv(
      `offline-bill-channels-${rangeTag}.csv`,
      [t('report.colVendorChannel'), t('report.colMode'), t('report.colActiveAccounts'), t('report.colRequests'), t('report.colTokens'), t('report.colOfficialCost'), t('report.colEstSettlement')],
      byChannel.value.map(r => [r.channel || r.platform, r.supply_mode ? t('market.' + r.supply_mode) : '', r.active_accounts, r.requests, r.total_tokens, r.official_cost, r.settled_amount])
    )
    return
  }
  if (activeTab.value === 'model') {
    downloadCsv(
      `offline-bill-models-${rangeTag}.csv`,
      [t('report.colModel'), t('supply.platform'), t('report.colRequests'), t('report.input'), t('report.output'), t('report.colTokens'), t('report.colOfficialCost'), t('report.colEstSettlement')],
      byModel.value.map(r => [r.model, r.platform, r.requests, r.input_tokens, r.output_tokens, r.total_tokens, r.official_cost, r.settled_amount])
    )
  }
}
</script>

<style scoped>
.bill-card {
  border: 1px solid var(--line);
  border-radius: 14px;
  background: var(--panel);
  padding: 18px 20px;
}
.bill-notice {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  border: 1px solid rgb(14 165 233 / 24%);
  border-radius: 12px;
  background: rgb(14 165 233 / 7%);
  padding: 12px 14px;
}
.bill-stat-card {
  border: 1px solid var(--line);
  border-radius: 14px;
  background: var(--panel);
  padding: 16px 18px;
}
.bill-stat-label {
  font-size: 12px;
  color: var(--muted);
}
.bill-stat-value {
  margin-top: 8px;
  font-size: 24px;
  font-weight: 600;
  line-height: 1.2;
}
.bill-stat-sub {
  margin-top: 6px;
  font-size: 12px;
  color: var(--muted);
}
.tab-badge {
  margin-left: 6px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: 99px;
  font-size: 11px;
  background: var(--soft);
  color: var(--muted);
}
.tab-active .tab-badge {
  background: rgb(59 130 246 / 14%);
  color: var(--ink);
}
.bill-table th,
.bill-table td {
  padding: 11px 10px;
  white-space: nowrap;
}
.bill-table th {
  font-size: 12px;
  font-weight: 500;
  color: var(--muted);
  border-bottom: 1px solid var(--line);
}
.bill-table tbody tr {
  border-bottom: 1px solid rgb(148 163 184 / 15%);
}
.bill-table tbody tr:hover {
  background: var(--canvas);
}
.bill-table tfoot td {
  border-top: 1px solid var(--line);
  padding-top: 12px;
}
</style>
