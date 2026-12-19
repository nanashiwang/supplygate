<template>
  <AppLayout>
    <div class="space-y-6">
      <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
      <EmptyState v-else-if="failed" :title="t('userSubscriptions.failedToLoad')" :action-text="t('workspace.retry')" @action="loadSubscriptions" />
      <EmptyState
        v-else-if="!subscriptions.length" :icon="CreditCard" :title="t('userSubscriptions.noActiveSubscriptions')"
        :description="t(canPurchase ? 'userSubscriptions.exploreHint' : 'userSubscriptions.noActiveSubscriptionsDesc')"
        :action-text="canPurchase ? t('userSubscriptions.explore') : undefined" action-to="/purchase?tab=subscription"
      />
      <template v-else>
        <div class="workspace-grid three">
          <MetricCard compact :label="t('userSubscriptions.activeCount')" :value="active.length"
            :hint="t('workspace.allPlans') + ' · ' + subscriptions.length" />
          <MetricCard compact :label="t('userSubscriptions.ending')" :value="ending.length"
            :hint="ending[0]?.group?.name || t('userSubscriptions.noUpcoming')" />
          <MetricCard compact :label="t('userSubscriptions.next')" :value="firstExpiry ? formatDateOnly(new Date(firstExpiry)) : '—'"
            :hint="t('userSubscriptions.activeUntil')" />
        </div>
        <div class="workspace-tools">
          <div class="tabs">
            <button v-for="item in filters" :key="item" class="tab" :class="{ 'tab-active': filter === item }"
              :aria-pressed="filter === item" @click="filter = item">
              {{ t(item ? 'userSubscriptions.status.' + item : 'common.all') }}
            </button>
          </div>
          <label class="workspace-search">
            <Search />
            <input v-model.trim="search" class="input" type="search" :aria-label="t('userSubscriptions.find')" :placeholder="t('userSubscriptions.find')">
          </label>
          <button class="workspace-icon ml-auto" :aria-label="t('common.refresh')" @click="loadSubscriptions"><RefreshCw /></button>
          <RouterLink v-if="canPurchase" class="btn btn-primary" to="/purchase?tab=subscription">
            <Plus />{{ t('userSubscriptions.explore') }}
          </RouterLink>
        </div>
        <EmptyState v-if="!visible.length" :title="t('userSubscriptions.missing')" :icon="Search" />
        <div v-else class="grid gap-4 xl:grid-cols-2">
          <article v-for="sub in visible" :key="sub.id" class="workspace-panel space-y-5">
            <div class="flex flex-wrap items-center justify-between gap-3">
              <div class="min-w-0">
                <h2 class="flex items-center gap-2 [overflow-wrap:anywhere]">
                  <PlatformIcon v-if="sub.group?.platform" :platform="sub.group.platform" class="shrink-0" />
                  {{ sub.group?.name || 'Group #' + sub.group_id }}
                </h2>
                <p v-if="sub.group?.description" class="workspace-description mt-1 [overflow-wrap:anywhere]">{{ sub.group.description }}</p>
              </div>
              <div class="workspace-tools">
                <span class="workspace-chip">
                  <span class="workspace-dot" :class="sub.status === 'active' ? 'bg-emerald-500' : sub.status === 'revoked' ? 'bg-red-500' : 'bg-gray-400'" />
                  {{ t('userSubscriptions.status.' + sub.status) }}
                </span>
                <RouterLink v-if="canPurchase && sub.status === 'active'" class="btn btn-secondary btn-sm"
                  :to="{ path: '/purchase', query: { tab: 'subscription', group: String(sub.group_id) } }">
                  {{ t('payment.renewNow') }}
                </RouterLink>
              </div>
            </div>
            <div class="flex flex-wrap justify-between gap-2 border-t pt-4 text-sm">
              <span class="workspace-description">{{ t('userSubscriptions.expires') }}</span>
              <span :class="{ 'text-amber-600 dark:text-amber-400': ending.includes(sub) }">{{ expiration(sub) }}</span>
            </div>
            <div v-if="sub.group?.daily_limit_usd || sub.group?.weekly_limit_usd || sub.group?.monthly_limit_usd" class="space-y-4">
              <div v-for="entry in limits(sub)" :key="entry.name" class="space-y-1.5">
                <div class="flex flex-wrap items-baseline justify-between gap-2 text-sm">
                  <span class="font-medium">{{ t('userSubscriptions.' + entry.name) }}</span>
                  <span class="tabular-nums">${{ entry.used.toFixed(2) }} <span class="workspace-description">/ ${{ entry.limit.toFixed(2) }}</span></span>
                </div>
                <div class="h-1.5 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700" role="progressbar"
                  :aria-label="t('userSubscriptions.' + entry.name)" :aria-valuenow="Math.round(entry.percent)" aria-valuemin="0" aria-valuemax="100">
                  <div class="h-full rounded-full" :style="{width: entry.percent + '%'}"
                    :class="entry.percent >= 90 ? 'bg-red-500' : entry.percent >= 70 ? 'bg-amber-500' : 'bg-gray-900 dark:bg-gray-100'" />
                </div>
                <p class="workspace-caption">{{ entry.reset }}</p>
              </div>
            </div>
            <div v-else class="workspace-box flex items-center gap-3">
              <InfinityIcon :size="24" />
              <div>
                <p class="text-sm font-medium">{{ t('userSubscriptions.unlimited') }}</p>
                <p class="workspace-caption">{{ t('userSubscriptions.unlimitedDesc') }}</p>
              </div>
            </div>
          </article>
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useNow } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { CreditCard, Infinity as InfinityIcon, Plus, RefreshCw, Search } from '@lucide/vue'
import { useAuthStore } from '@/stores/auth'
import subscriptionsAPI from '@/api/subscriptions'
import type { UserSubscription } from '@/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import MetricCard from '@/components/workspace/MetricCard.vue'
import { formatDateOnly } from '@/utils/format'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { platformLabel } from '@/utils/platformColors'

const { t } = useI18n()
const auth = useAuthStore()
const canPurchase = computed(() => !auth.isSimpleMode && isFeatureFlagEnabled(FeatureFlags.payment))
const now = useNow({ interval: 60_000 })
const subscriptions = ref<UserSubscription[]>([])
const loading = ref(true)
const failed = ref(false)
const filters = ['', 'active', 'expired', 'revoked'] as const
const filter = ref<typeof filters[number]>('')
const search = ref('')
const active = computed(() => subscriptions.value.filter(sub => sub.status === 'active'))
const withExpiry = computed(() => active.value.filter(sub => sub.expires_at && Date.parse(sub.expires_at) > now.value.getTime())
  .sort((a, b) => Date.parse(a.expires_at!) - Date.parse(b.expires_at!)))
const firstExpiry = computed(() => withExpiry.value[0]?.expires_at)
const ending = computed(() => withExpiry.value.filter(sub => Date.parse(sub.expires_at!) - now.value.getTime() <= 7 * 86400000))
const visible = computed(() => subscriptions.value.filter(sub => {
  if (filter.value && sub.status !== filter.value) return false
  const fields = [sub.group?.name, sub.group?.platform, platformLabel(sub.group?.platform || ''), String(sub.group_id)]
  return !search.value || fields.some(field => field?.toLowerCase().includes(search.value.toLowerCase()))
}))

function expiration(sub: UserSubscription) {
  if (!sub.expires_at) return t('userSubscriptions.noExpiration')
  const date = new Date(sub.expires_at)
  const days = Math.ceil((date.getTime() - now.value.getTime()) / 86400000)
  const text = formatDateOnly(date)
  return days > 0 && sub.status === 'active' ? t('userSubscriptions.daysRemaining', { days }) + ' · ' + text : text
}

function resetLabel(start: string | null, hours: number) {
  if (!start) return t('userSubscriptions.windowNotActive')
  const diff = Date.parse(start) + hours * 3600000 - now.value.getTime()
  if (diff <= 0) return t('userSubscriptions.windowNotActive')
  const minutes = Math.ceil(diff / 60000)
  const wholeHours = Math.floor(minutes / 60)
  const time = wholeHours >= 24 ? Math.floor(wholeHours / 24) + 'd ' + wholeHours % 24 + 'h'
    : wholeHours ? wholeHours + 'h ' + minutes % 60 + 'm' : minutes + 'm'
  return t('userSubscriptions.resetIn', { time })
}

const windows = [
  { name: 'daily', hours: 24 },
  { name: 'weekly', hours: 168 },
  { name: 'monthly', hours: 720 }
] as const
function limits(sub: UserSubscription) {
  return windows.flatMap(({ name, hours }) => {
    const limit = sub.group?.[`${name}_limit_usd`]
    if (!limit) return []
    const used = sub[`${name}_usage_usd`] || 0
    const reset = resetLabel(sub[`${name}_window_start`], hours)
    return [{ name, used, limit, reset, percent: Math.max(0, Math.min(100, 100 * used / limit)) }]
  })
}

async function loadSubscriptions() {
  loading.value = true
  failed.value = false
  try {
    subscriptions.value = await subscriptionsAPI.getMySubscriptions()
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(loadSubscriptions)
</script>
