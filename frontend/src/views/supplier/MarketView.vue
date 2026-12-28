<template>
  <AppLayout>
    <div class="space-y-5">
      <WorkspaceHeading :title="t('workspace.tasks')" :description="t('market.subtitle')">
        <button class="workspace-icon" :aria-label="t('common.refresh')" :disabled="loading" @click="load">
          <RefreshCw :class="{ 'animate-spin': loading }" />
        </button>
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          :disabled="loading || !filtered.length"
          @click="exportPriceList"
        >
          <Download :size="15" />{{ t('market.exportCsv') }}
        </button>
        <RouterLink to="/supplier/supply" class="btn btn-primary btn-sm">
          <Upload :size="15" />{{ t('market.goSupply') }}
        </RouterLink>
      </WorkspaceHeading>

      <section class="grid gap-3 sm:grid-cols-2" :aria-label="t('market.choose')">
        <button v-for="m in modes" :key="m.id" class="mode-card" :aria-pressed="mode === m.id" @click="chooseMode(m.id)">
          <span class="flex items-center gap-2 font-semibold">
            <component :is="m.icon" :size="18" />
            {{ t('market.' + m.id) }}
            <span v-if="market" class="mode-count tabular-nums">{{ modeSummary[m.id].countText }}</span>
            <Check v-if="mode === m.id" :size="17" class="ml-auto shrink-0 text-primary-600 dark:text-primary-400" />
          </span>
          <span class="workspace-caption mt-2 block text-left leading-5">{{ t('market.' + m.id + 'Note') }}</span>
          <span v-if="market && modeSummary[m.id].badges.length" class="mode-badges">
            <span v-for="item in modeSummary[m.id].badges.slice(0, 4)" :key="item.name" class="mode-badge">
              <PlatformIcon :platform="item.platform" size="xs" />{{ item.name }}
            </span>
            <span v-if="modeSummary[m.id].badges.length > 4" class="mode-badge">
              {{ t('market.moreChannels', { n: modeSummary[m.id].badges.length - 4 }) }}
            </span>
          </span>
        </button>
      </section>

      <p v-if="paused" class="workspace-box text-sm">
        {{ t('supply.paused') }} <RouterLink class="underline" to="/tickets">{{ t('workspace.tickets') }}</RouterLink>
      </p>
      <p v-if="error" role="alert" class="text-sm text-rose-600">{{ error }}</p>

      <section class="workspace-panel min-w-0 space-y-4">
        <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
        <EmptyState v-else-if="!market" :title="t('workspace.loadFailed')" :action-text="t('workspace.retry')" @action="load" />
        <EmptyState v-else-if="!offers.length" :icon="ListChecks" :title="t('market.paused')" :description="t('market.empty')" />

        <template v-else>
          <!-- Channel filter pills with item counts -->
          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="channel-pill"
              :aria-pressed="channel === ''"
              @click="channel = ''"
            >
              <span>{{ t('market.all') }}</span>
              <span class="pill-count tabular-nums">{{ platformFilteredOffers.length }}</span>
            </button>
            <button
              v-for="item in channelSummary"
              :key="item.name"
              type="button"
              class="channel-pill"
              :aria-pressed="channel === item.name"
              @click="channel = item.name"
            >
              <PlatformIcon :platform="item.platform" size="xs" />
              <span>{{ item.name }}</span>
              <span class="pill-count tabular-nums">{{ item.count }}</span>
            </button>
          </div>

          <!-- Platform quick filter + Channel select + Search -->
          <div class="workspace-tools">
            <div v-if="mode === 'api' && platforms.length > 1" class="segment-group" role="group" :aria-label="t('market.platformFilter')">
              <button type="button" :aria-pressed="!platform" @click="platform = ''">{{ t('market.allPlatforms') }}</button>
              <button v-for="item in platforms" :key="item" type="button" :aria-pressed="platform === item" @click="platform = item">
                {{ platformName(item) }}
              </button>
            </div>
            <select v-if="mode === 'api'" v-model="channel" class="input w-48" :aria-label="t('market.channel')">
              <option value="">{{ t('market.allChannels') }}</option>
              <option v-for="item in channels" :key="item" :value="item">{{ item }}</option>
            </select>
            <label class="workspace-search">
              <Search />
              <input
                v-model.trim="search"
                type="search"
                class="input"
                :aria-label="t('market.search')"
                :placeholder="t('market.search')"
              />
            </label>
            <span class="workspace-caption ml-auto tabular-nums">
              {{ t('market.totalOffers', { count: filtered.length }) }}
            </span>
          </div>

          <!-- Channel notice callout if selected channel has conditions -->
          <div v-if="channel && selectedChannelConditions.length" class="rounded-lg bg-amber-50/80 px-3.5 py-2.5 text-xs text-amber-800 dark:bg-amber-950/30 dark:text-amber-300">
            <strong>{{ t('market.channelNotice') }}：</strong>{{ selectedChannelConditions.join('；') }}
          </div>

          <EmptyState v-if="!filtered.length" :title="t('workspace.noMatch')" />

          <SubscriptionOffers
            v-else-if="mode === 'subscription'"
            :offers="filtered"
            :paused="paused"
            @select="selected = $event"
          />

          <template v-else>
            <div>
              <div class="price-line headings workspace-caption">
                <span>{{ t('market.channel') }} / {{ t('market.model') }}</span>
                <span>{{ t('market.base') }}<span class="mt-1 block text-xs">{{ t('market.unit') }}</span></span>
                <span>{{ t('market.discount') }}</span>
                <span>{{ t('market.perDollar') }}</span>
                <span class="text-right">{{ t('market.actionCol') }}</span>
              </div>
              <article v-for="q in visible" :key="JSON.stringify([q.channel, q.model])" class="price-line">
                <div class="min-w-0">
                  <div class="flex items-center gap-2 font-medium">
                    <PlatformIcon :platform="q.platform" size="sm" />
                    <span>{{ q.channel }}</span>
                  </div>
                  <p class="mt-1 break-all font-mono text-xs">{{ q.model }}</p>
                  <p v-if="q.condition" class="workspace-caption mt-1">{{ q.condition }}</p>
                  <p v-if="q.auth === 'project'" class="workspace-caption mt-1">{{ t('market.project') }}</p>
                </div>
                <OfficialModelPrice class="base" :q="q" />
                <span class="ratio font-semibold tabular-nums">{{ formatPercent(q.discount) }}</span>
                <div class="income font-semibold tabular-nums text-emerald-700 dark:text-emerald-400">
                  <span class="workspace-caption mr-1 md:hidden">{{ t('market.perDollar') }}</span>{{ priceUSD(q.discount) }}
                </div>
                <div class="connect flex flex-wrap items-center justify-end gap-1.5">
                  <RouterLink
                    v-if="!paused"
                    :to="{ path: '/supplier/supply', query: { mode: q.mode, channel: q.channel, model: q.model } }"
                    class="btn btn-primary btn-sm"
                  >
                    {{ t('market.goSupply') }}
                  </RouterLink>
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm"
                    :disabled="paused"
                    @click="selected = q"
                  >
                    {{ t('market.connect') }}
                  </button>
                </div>
              </article>
            </div>
            <Pagination v-if="filtered.length > size" v-model:page="page" :page-size="size" :total="filtered.length" :show-page-size-selector="false" />
          </template>
        </template>
      </section>

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <button v-if="market && !market.configured && !paused" class="btn btn-secondary btn-sm" @click="legacy = true">{{ t('market.legacy') }}</button>
        <button v-if="!paused" class="text-gray-500 underline dark:text-dark-300" @click="identity = true">{{ t('market.identity') }}</button>
        <span class="workspace-caption">{{ t('market.identityHint') }}</span>
      </div>

      <QuotedSupplyDialog
        v-if="selected && market"
        :quote="selected"
        :market="market"
        :grant="grant"
        :account="returningAccount"
        @close="clear"
        @submitted="submitted"
      />
      <SupplyConnectionDialog
        v-if="identity || legacy"
        :identity-only="identity"
        :account="null"
        initial-platform=""
        :requested-provider="provider"
        @submitted="submitted"
        @linked="submitted"
        @close="clear"
      />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Check, Cloud, Download, KeyRound, ListChecks, RefreshCw, Search, Upload } from '@lucide/vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import SupplyConnectionDialog from './components/SupplyConnectionDialog.vue'
import OfficialModelPrice from './components/OfficialModelPrice.vue'
import SubscriptionOffers from './components/SubscriptionOffers.vue'
import QuotedSupplyDialog from './components/QuotedSupplyDialog.vue'
import { flowPrice, formatPercent, priceUSD, supplyCatalogAPI, type ProjectGrant, type SupplyMarket, type SupplyMode, type SupplyOffer, type SupplyProtocol } from '@/api/supplyCatalog'
import { supplierAPI } from '@/api/supplier'
import { subscriptionSeries } from '@/utils/subscriptionPricing'
import { downloadCsv } from '@/utils/csvExport'
import type { Account } from '@/types'
import { hasSupplyOAuthReturn, takeProjectReturn } from '@/utils/supplyOAuth'
import { useAuthStore } from '@/stores'
import { useWorkloadStore } from '@/stores/workload'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const workload = useWorkloadStore()
const paused = computed(() => !!auth.user?.supplier_status && !auth.user.has_supplier_access && auth.user.supplier_status !== 'approved')
const modes = [{ id: 'subscription', icon: Cloud }, { id: 'api', icon: KeyRound }] as const
const provider = route.query.oauth === 'openai' || route.query.oauth === 'anthropic' || route.query.oauth === 'gemini' ? route.query.oauth : undefined
const identity = ref(!paused.value && (hasSupplyOAuthReturn() || !!provider))
const legacy = ref(false)
const market = ref<SupplyMarket>()
const loading = ref(true)
const error = ref('')
const mode = ref<SupplyMode>(route.query.mode === 'api' ? 'api' : 'subscription')
const platform = ref<SupplyProtocol | ''>('')
const channel = ref('')
const search = ref('')
const page = ref(1)
const size = 20
const selected = ref<SupplyOffer>()
const grant = ref<ProjectGrant>()
const returningAccount = ref<Account>()

const offers = computed(() => market.value?.offers.filter(q => q.mode === mode.value) || [])
const platforms = computed(() => Array.from(new Set(offers.value.map(q => q.platform))))
const platformFilteredOffers = computed(() => offers.value.filter(q => !platform.value || q.platform === platform.value))
const channels = computed(() => Array.from(new Set(platformFilteredOffers.value.map(q => q.channel))))
const channelSummary = computed(() => {
  const map = new Map<string, { name: string; platform: SupplyProtocol; count: number }>()
  for (const q of platformFilteredOffers.value) {
    const existing = map.get(q.channel)
    if (existing) existing.count++
    else map.set(q.channel, { name: q.channel, platform: q.platform, count: 1 })
  }
  return Array.from(map.values())
})

const filtered = computed(() => offers.value.filter(q =>
  (!platform.value || q.platform === platform.value) &&
  (!channel.value || q.channel === channel.value) &&
  [q.model, q.channel, q.condition, platformName(q.platform)].join(' ').toLowerCase().includes(search.value.toLowerCase())
))
const visible = computed(() => filtered.value.slice((page.value - 1) * size, page.value * size))
const selectedChannelConditions = computed(() =>
  Array.from(new Set(offers.value.filter(q => q.channel === channel.value).map(q => q.condition?.trim()).filter((v): v is string => !!v)))
)

const modeSummary = computed(() => {
  const all = market.value?.offers || []
  const subOffers = all.filter(q => q.mode === 'subscription')
  const apiOffers = all.filter(q => q.mode === 'api')
  const subBadges = subscriptionSeries(subOffers).map(g => ({ name: g.name, platform: g.models[0].platform }))
  const apiMap = new Map<string, { name: string; platform: SupplyProtocol }>()
  for (const q of apiOffers) {
    if (!apiMap.has(q.channel)) apiMap.set(q.channel, { name: q.channel, platform: q.platform })
  }
  const apiBadges = Array.from(apiMap.values())
  return {
    subscription: {
      countText: subBadges.length ? t('market.subscriptionSummary', { types: subBadges.length, models: subOffers.length }) : t('market.modeEmpty'),
      badges: subBadges
    },
    api: {
      countText: apiBadges.length ? t('market.apiSummary', { channels: apiBadges.length, models: apiOffers.length }) : t('market.modeEmpty'),
      badges: apiBadges
    }
  }
})

function platformName(value: SupplyProtocol) {
  if (value === 'openai') return 'OpenAI'
  if (value === 'anthropic') return 'Anthropic'
  if (value === 'antigravity') return 'Antigravity'
  return 'Google'
}

watch(platform, () => {
  if (channel.value && !channels.value.includes(channel.value)) channel.value = ''
})
watch([search, channel, platform, mode], () => { page.value = 1 })
let disposed = false

function chooseMode(value: SupplyMode) {
  mode.value = value
  platform.value = ''
  search.value = channel.value = ''
  void router.replace({ query: { mode: value } })
}

function exportPriceList() {
  if (!filtered.value.length) return
  const headers = [
    t('market.access'),
    t('market.channel'),
    t('supply.platform'),
    t('market.model'),
    t('market.base'),
    t('market.discount'),
    t('market.perDollar'),
    t('market.channelNotice')
  ]
  const rows = filtered.value.map(q => [
    t('market.' + q.mode),
    q.channel,
    q.platform,
    q.model,
    flowPrice(q),
    formatPercent(q.discount),
    priceUSD(q.discount),
    q.condition || ''
  ])
  const dateTag = new Date().toISOString().slice(0, 10)
  downloadCsv(`price-list-${mode.value}-${dateTag}.csv`, headers, rows)
}

function clear() {
  selected.value = grant.value = returningAccount.value = undefined
  legacy.value = identity.value = false
}

function submitted() {
  clear()
  workload.platform = ''
  if (auth.user) void workload.refresh(auth.user.id)
  void router.push('/supplier/accounts')
}

async function load() {
  loading.value = true
  error.value = ''
  const callback = takeProjectReturn()
  try {
    const data = await supplyCatalogAPI.market()
    if (disposed) return
    market.value = data
    platform.value = ''
    channel.value = search.value = ''
    page.value = 1
    if (!route.query.mode && !offers.value.length && data.offers.length) mode.value = data.offers[0].mode
    if (callback && !paused.value) {
      mode.value = 'subscription'
      const q = offers.value.find(item => item.channel === callback.channel && item.model === callback.model && item.auth === 'project')
      if (!q || data.revision !== callback.revision) {
        error.value = t('market.expired')
        return
      }
      let account: Account | undefined
      if (callback.account) {
        const existing = await supplierAPI.listAccounts(1, 100, { search: '#' + callback.account, supply_mode: 'subscription' })
        account = existing.items.find(a => a.id === callback.account && a.supply_channel === q.channel && a.type === 'oauth' && a.platform === q.platform)
        if (disposed) return
        if (!account) {
          error.value = t('market.expired')
          return
        }
      }
      const result = await supplyCatalogAPI.completeProject(callback.state, callback.code)
      if (disposed) {
        void supplyCatalogAPI.cancelProject(result.grant_id).catch(() => {})
        return
      }
      grant.value = result
      returningAccount.value = account
      selected.value = q
    }
  } catch {
    if (callback) error.value = t('supply.oauthFailed')
    else market.value = undefined
  } finally {
    if (callback) callback.code = ''
    loading.value = false
  }
}

onMounted(load)
onBeforeUnmount(() => { disposed = true })
</script>

<style scoped>
.mode-card { padding: 1.05rem 1.2rem; border: 1px solid var(--line); border-radius: 14px; text-align: left; background: var(--panel); transition: border-color .15s ease, background-color .15s ease; }
.mode-card[aria-pressed="true"], .mode-card:hover { border-color: rgb(59 130 246 / 75%); background: rgb(59 130 246 / 5%); }
.mode-count { font-size: .75rem; font-weight: 500; padding: .15rem .5rem; border-radius: 999px; background: rgb(148 163 184 / 14%); color: var(--muted); white-space: nowrap; }
.mode-badges { margin-top: .65rem; display: flex; flex-wrap: wrap; gap: .375rem; }
.mode-badge { display: inline-flex; align-items: center; gap: .3rem; padding: .18rem .5rem; border-radius: 6px; border: 1px solid rgb(148 163 184 / 24%); background: var(--panel); font-size: .72rem; line-height: 1.2; color: var(--ink); }
.segment-group > button { font-size: .8125rem; padding: .35rem .65rem; color: var(--muted); }
.segment-group > button[aria-pressed="true"] { color: var(--ink); font-weight: 600; background: rgb(59 130 246 / 10%); }
.channel-pill { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 99px; padding: 5px 12px; font-size: 12px; color: var(--muted); background: var(--panel); transition: border-color .15s ease, background-color .15s ease, color .15s ease; }
.channel-pill:hover { color: var(--ink); border-color: var(--muted); }
.channel-pill[aria-pressed="true"] { border-color: rgb(59 130 246 / 75%); background: rgb(59 130 246 / 8%); color: var(--ink); font-weight: 600; }
.pill-count { font-size: 11px; color: var(--muted); }
.price-line { padding: 1rem 0; display: grid; gap: 1rem; grid-template-columns: minmax(0, 2fr) 1.45fr 0.85fr 0.9fr 9.5rem; align-items: center; font-size: .875rem; border-top: 1px solid rgb(148 163 184 / 18%); }
.headings { font-size: .75rem; border-top: none; padding: .4rem 0 .85rem; }
@media (max-width: 767px) {
  .headings { display: none; }
  .price-line:not(.headings) { grid-template-columns: minmax(0, 1fr) auto; gap: .65rem; }
  .base { grid-row: 2; font-size: .75rem; }
  .ratio { grid-column: 2; grid-row: 1; text-align: right; }
  .income { grid-row: 3; }
  .connect { grid-column: 2; grid-row: 2 / 4; }
}
</style>
