<template>
  <section class="workspace-panel space-y-6">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h2>{{ platformName(current.platform) || t('monitor.system') }} · {{ t('monitor.trend') }}</h2>
        <p class="workspace-description mt-2">
          {{ t(period === 'hour' ? 'monitor.trendNote' : period === 'day' ? 'monitor.hourly' : 'monitor.daily') }}
          {{ load.data?.timezone }}
        </p>
      </div>
      <div class="segment-group">
        <button v-for="range in periods" :key="range" :aria-pressed="period === range" @click="period = range">
          {{ t('monitor.' + range) }}
        </button>
      </div>
    </div>
    <div class="tabs w-fit">
      <button v-for="(metric, i) in metrics" :key="metric" class="tab" :class="{ 'tab-active': mode === i }"
        :aria-pressed="mode === i" @click="mode = i">
        {{ metric }}
        <span v-if="period === 'hour'" class="ml-1 font-normal tabular-nums">{{ i ? compact(current.tpm) : formatRate(current.rpm) }}</span>
      </button>
    </div>
    <div v-if="loading || failed" class="flex h-60 items-center justify-center">
      <LoadingSpinner v-if="loading" />
      <button v-else class="btn btn-secondary" @click="attempt++">{{ t('workspace.loadFailed') }} · {{ t('workspace.retry') }}</button>
    </div>
    <TrendChart v-else-if="values.some(Boolean)" :values="values" :labels="labels" :label="metrics[mode]" />
    <EmptyState v-else :icon="ChartNoAxesCombined" :title="t('monitor.empty')">
      <template #action>
        <RouterLink to="/platform-usage" class="text-sm text-primary-600 hover:underline dark:text-primary-400">
          {{ t('platformUsage.title') }} · {{ t('platformUsage.demo') }} →
        </RouterLink>
      </template>
    </EmptyState>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChartNoAxesCombined } from '@lucide/vue'
import { supplierAPI, type PlatformLoad, type SupplierReportPoint } from '@/api/supplier'
import { useWorkloadStore, platformName } from '@/stores/workload'
import { compact, fillReport, formatRate, timeBuckets } from '@/utils/supplierReport'
import TrendChart from '@/components/workspace/TrendChart.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'

const props = defineProps<{ current: PlatformLoad }>()
const { t } = useI18n()
const load = useWorkloadStore()
const periods = ['hour', 'day', 'week'] as const
const period = ref<typeof periods[number]>('hour')
const mode = ref(0)
const metrics = computed(() => period.value === 'hour' ? ['RPM', 'TPM'] : [t('workspace.requests'), 'Tokens'])
const attempt = ref(0)
const loading = ref(false)
const failed = ref(false)
const points = ref<SupplierReportPoint[]>([])
const buckets = computed(() => timeBuckets(load.data!.observed_at, period.value))
const labels = computed(() => buckets.value.map(key => period.value === 'hour' ? key : period.value === 'day' ? key.slice(11) : key.slice(5)))
const values = computed(() => {
  if (period.value === 'hour') return mode.value ? props.current.tokens : props.current.requests
  return fillReport(buckets.value, points.value).map(p => mode.value ? p.total_tokens : p.requests)
})

// Keep the lightweight minute chart live. Refresh longer ranges once per minute.
watch([period, () => props.current.platform, () => load.data!.observed_at.slice(0, 16), attempt],
  async ([range, platform], previous, onCleanup) => {
    failed.value = false
    if (range === 'hour') {
      loading.value = false
      return
    }
    const request = new AbortController()
    onCleanup(() => request.abort())
    if (range !== previous[0] || platform !== previous[1]) loading.value = true
    try {
      const keys = buckets.value
      const result = await supplierAPI.report({
        start_date: keys[0].slice(0, 10), end_date: keys[keys.length - 1].slice(0, 10),
        platform, granularity: range === 'day' ? 'hour' : 'day'
      }, request.signal)
      if (!request.signal.aborted) points.value = result
    } catch {
      if (!request.signal.aborted) failed.value = true
    } finally {
      if (!request.signal.aborted) loading.value = false
    }
  })
</script>
