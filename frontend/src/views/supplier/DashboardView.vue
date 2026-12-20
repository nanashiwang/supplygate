<template>
  <AppLayout>
    <div class="space-y-6">
      <WorkspaceHeading :title="t('monitor.title')" :description="t('monitor.description')">
        <LoadStatus />
        <RouterLink to="/supplier/tasks?connect=1" class="btn btn-primary"><Plus />{{ t('pool.add') }}</RouterLink>
      </WorkspaceHeading>
      <div v-if="!current || !load.data" class="flex justify-center py-16">
        <LoadingSpinner v-if="!load.failed" />
        <EmptyState v-else :title="t('workspace.loadFailed')" />
      </div>
      <template v-else>
        <section>
          <h2 class="workspace-section">{{ t('monitor.myLoad') }}{{ load.platform ? ' · ' + load.selectedName : '' }}</h2>
          <div class="workspace-grid">
            <MetricCard :label="t('monitor.liveRpm')" :value="formatRate(current.rpm)" :detail="t('monitor.perMinute')" :hint="t('monitor.minuteHint')">
              <template #indicator><Sparkline :values="current.requests" /></template>
            </MetricCard>
            <MetricCard :label="t('monitor.liveTpm')" :value="compact(current.tpm)" :title="formatCount(current.tpm)"
              :detail="t('monitor.tokensPerMinute')" :hint="t('monitor.minuteHint')">
              <template #indicator><Sparkline :values="current.tokens" /></template>
            </MetricCard>
            <MetricCard :label="t('monitor.inPool')" :value="formatCount(current.accounts)" :unit="t('monitor.count')"
              :detail="t('monitor.poolDetail', { available: current.available, limited: current.limited, invalid: current.invalid })"
              :hint="paused ? t('monitor.other', { count: paused }) : t('monitor.poolHint')">
              <template #indicator><AvailabilityBar :load="current" /></template>
            </MetricCard>
            <MetricCard :label="t('monitor.amount')" :value="formatAmount(current.today_amount)"
              :detail="t('monitor.requestSummary', { count: formatCount(current.today_requests), tokens: compact(current.today_tokens) })"
              :hint="t('monitor.amountHint')" />
          </div>
        </section>
        <section>
          <div class="workspace-section">
            <h2>{{ t('monitor.across') }}</h2>
            <span class="workspace-caption">{{ t('monitor.selectHint') }}</span>
          </div>
          <div class="grid gap-3 md:grid-cols-2">
            <button v-for="row in load.data.platforms" :key="row.platform" class="workspace-box platform-load"
              :aria-pressed="focus === row.platform" :class="{ 'is-selected': focus === row.platform }" @click="selectTrend(row)">
              <span class="flex items-center gap-2">
                <strong class="text-sm">{{ platformName(row.platform) }}</strong>
                <span class="workspace-caption">{{ t('monitor.trendLink') }} ↘</span>
              </span>
              <span class="workspace-chip" :title="t('monitor.todayAverage')">
                <i class="workspace-dot" :class="row.available ? 'bg-emerald-500' : row.accounts ? 'bg-amber-500' : 'bg-gray-300'"></i>
                {{ t(row.available ? 'monitor.healthy' : row.accounts ? 'monitor.unavailable' : 'monitor.idle') }}
                <span v-if="row.average_ms" class="workspace-caption">{{ Math.round(row.average_ms) }} ms</span>
              </span>
              <span class="readings">
                <span>RPM · {{ t('monitor.lastHour') }}<b>{{ formatRate(row.rpm) }}</b></span>
                <span>TPM<b :title="formatCount(row.tpm)">{{ compact(row.tpm) }}</b></span>
              </span>
              <span class="flex justify-between">
                <Sparkline :values="row.requests" />
                <Sparkline :values="row.tokens" />
              </span>
              <span class="readings">
                <span>{{ t('monitor.capacity') }}<b>{{ row.available }} / {{ row.accounts }} <AvailabilityBar :load="row" class="ml-1 hidden align-middle sm:inline-flex" /></b></span>
                <span>{{ t('monitor.queue') }}<b>{{ row.pending }} / {{ row.returned }}</b></span>
              </span>
              <span class="readings">
                <span>{{ t('monitor.perRpm') }}<b>{{ row.available ? formatRate(row.rpm / row.available) : '—' }}</b></span>
                <span>{{ t('monitor.perTpm') }}<b>{{ row.available ? compact(row.tpm / row.available) : '—' }}</b></span>
              </span>
            </button>
            <button class="workspace-box platform-load bg-gray-50 dark:bg-dark-900 md:col-span-2" :aria-pressed="!focus" @click="selectTrend(load.data.total)">
              <strong class="text-sm">{{ t('workspace.total') }}</strong>
              <span class="readings">
                <span>RPM<b>{{ formatRate(load.data.total.rpm) }}</b></span>
                <span>TPM<b>{{ compact(load.data.total.tpm) }}</b></span>
              </span>
              <span class="readings">
                <span>{{ t('monitor.capacity') }}<b>{{ load.data.total.available }} / {{ load.data.total.accounts }}</b></span>
                <span>{{ t('monitor.queue') }}<b>{{ load.data.total.pending }} / {{ load.data.total.returned }}</b></span>
              </span>
            </button>
          </div>
        </section>
        <div ref="chart" class="scroll-mt-32">
          <LoadTrend :current="trend" />
        </div>
        <button class="workspace-tool !h-auto min-h-8 !whitespace-normal text-left" :aria-expanded="history" @click="history = !history">
          <ChevronDown :class="{ 'rotate-180': history }" /> {{ t('monitor.allHistory') }}
        </button>
        <SupplierHistory v-if="history" :today="load.data.observed_at.slice(0, 10)" />
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, ChevronDown } from '@lucide/vue'
import { useWorkloadStore, platformName } from '@/stores/workload'
import { compact, formatAmount, formatCount, formatRate } from '@/utils/supplierReport'
import type { PlatformLoad } from '@/api/supplier'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import MetricCard from '@/components/workspace/MetricCard.vue'
import Sparkline from '@/components/workspace/Sparkline.vue'
import AvailabilityBar from './components/AvailabilityBar.vue'
import LoadTrend from './components/LoadTrend.vue'
import LoadStatus from './components/LoadStatus.vue'

const SupplierHistory = defineAsyncComponent(() => import('./components/SupplierHistory.vue'))
const { t } = useI18n()
const load = useWorkloadStore()
const chart = ref<HTMLElement>()
const history = ref(false)
const focus = ref(load.platform)
const current = computed(() => load.current)
const paused = computed(() => {
  const row = current.value
  return row ? row.accounts - row.available - row.invalid - row.limited : 0
})
const trend = computed(() => load.byPlatform.get(focus.value) ?? load.data!.total)
watch(() => load.platform, value => { focus.value = value })
async function selectTrend(row: PlatformLoad) {
  focus.value = row.platform
  await nextTick()
  chart.value?.scrollIntoView({ block: 'nearest', behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' })
}
</script>

<style scoped>
.platform-load { display: grid; gap: 8px; text-align: left; font-variant-numeric: tabular-nums; transition: background .15s; }
.readings { display: flex; justify-content: space-between; gap: 8px; font-size: 12px; line-height: 16px; color: var(--muted); }
.readings > :last-child { text-align: right; }
.readings b { display: block; color: var(--ink); font-size: 14px; line-height: 20px; font-weight: 500; }
</style>
