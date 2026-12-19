<template>
  <AppLayout>
    <div class="space-y-6">
      <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
      <template v-else>
        <div v-if="failed" role="alert" class="workspace-box workspace-tools text-sm">
          {{ t('workspace.loadFailed') }}
          <button class="btn btn-secondary btn-sm ml-auto" @click="refreshAll">{{ t('workspace.retry') }}</button>
        </div>
        <UserDashboardStats v-if="stats" :stats="stats" :balance="auth.user?.balance || 0" :is-simple="auth.isSimpleMode" />
        <UserDashboardCharts
          v-model:startDate="startDate" v-model:endDate="endDate" v-model:granularity="granularity"
          :loading="loadingCharts" :trend="trend" :models="models"
          @dateRangeChange="loadCharts" @granularityChange="loadCharts" @refresh="refreshAll"
        />
        <div class="grid gap-4 lg:grid-cols-3">
          <UserDashboardRecentUsage class="lg:col-span-2" :data="recent" :loading="loadingUsage" />
          <UserDashboardQuickActions />
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { usageAPI, type UserDashboardStats as UserStatsType } from '@/api/usage'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import type { UsageLog, TrendDataPoint, ModelStat } from '@/types'

const { t } = useI18n()
const auth = useAuthStore()
const stats = ref<UserStatsType>()
const loading = ref(true)
const loadingUsage = ref(false)
const loadingCharts = ref(false)
const failed = ref(false)
const trend = ref<TrendDataPoint[]>([])
const models = ref<ModelStat[]>([])
const recent = ref<UsageLog[]>([])

function dateDaysAgo(days: number) {
  const date = new Date()
  date.setDate(date.getDate() - days)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}
const startDate = ref(dateDaysAgo(6))
const endDate = ref(dateDaysAgo(0))
const granularity = ref('day')
let sequence = 0
async function loadCharts() {
  const current = ++sequence
  loadingCharts.value = true
  try {
    const dates = { start_date: startDate.value, end_date: endDate.value }
    const [history, distribution] = await Promise.all([
      usageAPI.getDashboardTrend({ ...dates, granularity: granularity.value as 'day' | 'hour' }),
      usageAPI.getDashboardModels(dates)
    ])
    if (current === sequence) {
      trend.value = history.trend || []
      models.value = distribution.models || []
    }
  } catch {
    if (current === sequence) failed.value = true
  } finally {
    if (current === sequence) loadingCharts.value = false
  }
}
async function loadRecent() {
  loadingUsage.value = true
  try {
    const logs = await usageAPI.getByDateRange(dateDaysAgo(6), dateDaysAgo(0))
    recent.value = logs.items.slice(0, 5)
  } catch {
    failed.value = true
  } finally {
    loadingUsage.value = false
  }
}
async function refreshAll() {
  failed.value = false
  void loadCharts()
  void loadRecent()
  try {
    await auth.refreshUser()
    stats.value = await usageAPI.getDashboardStats()
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(refreshAll)
</script>
