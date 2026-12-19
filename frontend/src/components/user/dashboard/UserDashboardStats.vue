<template>
  <section>
    <h2 class="workspace-section">{{ t('workspace.accountUse') }}</h2>
    <div class="workspace-grid" :class="{ three: isSimple }">
      <MetricCard v-if="!isSimple" compact :label="t('dashboard.balance')" :value="'$' + formatBalance(balance)">
        <div class="workspace-tools"><i class="workspace-dot bg-emerald-500" />{{ t('common.available') }}</div>
      </MetricCard>
      <MetricCard compact :label="t('dashboard.apiKeys')" :value="formatNumber(stats.total_api_keys || 0)"
        :detail="formatNumber(stats.active_api_keys || 0) + ' ' + t('common.active')" />
      <MetricCard compact :label="t('dashboard.todayRequests')" :value="formatNumber(stats.today_requests || 0)"
        :detail="t('common.total') + ' ' + formatNumber(stats.total_requests || 0)" />
      <MetricCard compact :label="t('dashboard.todayCost')" :value="'$' + formatCost(stats.today_actual_cost || 0)"
        :title="t('dashboard.standard') + ' $' + formatCost(stats.today_cost || 0)"
        :hint="t('common.total') + ' $' + formatCost(stats.total_actual_cost || 0) + ' / $' + formatCost(stats.total_cost || 0)" />
    </div>
  </section>
  <section>
    <h2 class="workspace-section">{{ t('workspace.performance') }}</h2>
    <div class="workspace-grid">
      <MetricCard :label="t('dashboard.todayTokens')" :value="formatTokens(stats.today_tokens || 0)" :title="formatNumber(stats.today_tokens || 0)"
        :detail="t('dashboard.input') + ' ' + formatTokens(stats.today_input_tokens || 0) + ' · ' + t('dashboard.output') + ' ' + formatTokens(stats.today_output_tokens || 0)"
        :hint="t('dashboard.standard') + ' $' + formatCost(stats.today_cost || 0)" />
      <MetricCard :label="t('dashboard.totalTokens')" :value="formatTokens(stats.total_tokens || 0)" :title="formatNumber(stats.total_tokens || 0)"
        :detail="t('dashboard.input') + ' ' + formatTokens(stats.total_input_tokens || 0) + ' · ' + t('dashboard.output') + ' ' + formatTokens(stats.total_output_tokens || 0)"
        :hint="t('dashboard.standard') + ' $' + formatCost(stats.total_cost || 0)" />
      <MetricCard :label="t('monitor.liveRpm')" :value="formatTokens(stats.rpm || 0)" unit="RPM"
        :detail="formatTokens(stats.tpm || 0) + ' TPM'" :hint="t('dashboard.performance')" />
      <MetricCard :label="t('dashboard.avgResponse')" :value="formatDuration(stats.average_duration_ms || 0)" :hint="t('dashboard.averageTime')" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import MetricCard from '@/components/workspace/MetricCard.vue'
import type { UserDashboardStats as UserStatsType } from '@/api/usage'

defineProps<{
  stats: UserStatsType
  balance: number
  isSimple: boolean
}>()
const { t } = useI18n()

const formatBalance = (b: number) =>
  new Intl.NumberFormat('en-US', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2
  }).format(b)

const formatNumber = (n: number) => n.toLocaleString()
const formatCost = (c: number) => c.toFixed(4)
const formatTokens = (t: number) => {
  if (t >= 1_000_000) return `${(t / 1_000_000).toFixed(1)}M`
  if (t >= 1000) return `${(t / 1000).toFixed(1)}K`
  return t.toString()
}
const formatDuration = (ms: number) => ms >= 1000 ? `${(ms / 1000).toFixed(2)}s` : `${ms.toFixed(0)}ms`
</script>
