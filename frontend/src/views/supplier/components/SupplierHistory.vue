<template>
  <div class="space-y-6">
    <div v-if="failed" class="text-center">
      <button class="btn btn-secondary" @click="refreshAll">{{ t('workspace.loadFailed') }} · {{ t('workspace.retry') }}</button>
    </div>
    <div v-if="stats" class="workspace-grid">
      <MetricCard compact :label="t('monitor.requests')" :value="formatCount(stats.total_requests)" />
      <MetricCard compact :label="t('monitor.volume')" :value="compact(stats.total_tokens)" :title="formatCount(stats.total_tokens)" />
      <MetricCard compact :label="t('monitor.income')" :value="formatAmount(stats.total_settlement_cost)"
        :hint="t('monitor.cost') + ' ' + formatAmount(stats.total_cost)" />
      <MetricCard compact :label="t('dashboard.avgResponse')" :value="Math.round(stats.average_duration_ms)" unit="ms" />
    </div>
    <UserDashboardCharts
      v-model:startDate="startDate" v-model:endDate="endDate" v-model:granularity="granularity"
      :loading="loading" :trend="trend" :models="models" @dateRangeChange="loadCharts"
      @granularityChange="loadCharts" @refresh="refreshAll"
    />
    <SupplierRecentUsage :data="recent" :loading="loadingRecent" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { supplierAPI, type SupplierDashboardStats } from '@/api/supplier'
import type { SupplierUsage } from '@/api/supplier'
import type { TrendDataPoint, ModelStat } from '@/types'
import { offsetDay, compact, formatAmount, formatCount } from '@/utils/supplierReport'
import MetricCard from '@/components/workspace/MetricCard.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import SupplierRecentUsage from './SupplierRecentUsage.vue'

const props = defineProps<{ today: string }>()
const { t } = useI18n()
const stats = ref<SupplierDashboardStats>()
const loading = ref(false)
const loadingRecent = ref(false)
const failed = ref(false)
const trend = ref<TrendDataPoint[]>([])
const models = ref<ModelStat[]>([])
const recent = ref<SupplierUsage[]>([])
const startDate = ref(offsetDay(props.today, -6))
const endDate = ref(props.today)
const granularity = ref('day')
let sequence = 0

async function loadCharts() {
  loading.value = true
  const current = ++sequence
  try {
    const dates = { start_date: startDate.value, end_date: endDate.value }
    const [usage, distribution] = await Promise.all([
      supplierAPI.dashboardTrend({ ...dates, granularity: granularity.value as 'day' | 'hour' }),
      supplierAPI.dashboardModels(dates)
    ])
    if (current === sequence) {
      trend.value = usage.trend ?? []
      models.value = distribution.models ?? []
    }
  } catch {
    if (current === sequence) failed.value = true
  } finally {
    if (current === sequence) loading.value = false
  }
}

async function refreshAll() {
  failed.value = false
  loadingRecent.value = true
  void loadCharts()
  try {
    const [summary, logs] = await Promise.all([
      supplierAPI.dashboardStats(),
      supplierAPI.dashboardRecent({ start_date: offsetDay(props.today, -6), end_date: props.today, page_size: 5 })
    ])
    stats.value = summary
    recent.value = logs.items ?? []
  } catch {
    failed.value = true
  } finally {
    loadingRecent.value = false
  }
}
onMounted(refreshAll)
</script>
