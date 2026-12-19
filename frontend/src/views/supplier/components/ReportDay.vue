<template>
  <article class="workspace-box text-sm tabular-nums" :class="{ 'bg-gray-50 dark:bg-dark-900 md:col-span-2': days }">
    <div class="flex items-center justify-between gap-2">
      <h3 class="font-semibold">{{ days ? t('report.total', { days }) : point.date }}</h3>
      <span v-if="!days" class="workspace-chip">
        <i class="workspace-dot bg-amber-500" />{{ t(today ? 'report.todayEstimate' : 'report.estimate') }}
      </span>
    </div>
    <dl class="mt-2 grid grid-cols-2 gap-2">
      <div v-for="[label, value] in rows" :key="label" class="even:text-right">
        <dt class="workspace-caption">{{ t('report.' + label) }}</dt>
        <dd :class="{ 'font-semibold': label === 'rate' }">{{ value }}</dd>
      </div>
    </dl>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SupplierReportPoint } from '@/api/supplier'
import { formatAmount, formatCount } from '@/utils/supplierReport'
const props = defineProps<{ point: SupplierReportPoint; days?: number; today?: boolean }>()
const { t } = useI18n()
const rows = computed(() => [
  [props.days ? 'activeDays' : 'active', formatCount(props.point.active_accounts)],
  ['requestsLabel', formatCount(props.point.requests)],
  ['input', formatCount(props.point.input_tokens)],
  ['output', formatCount(props.point.output_tokens)],
  ['standard', formatAmount(props.point.cost)],
  ['rate', formatAmount(props.point.settlement)]
])
</script>
