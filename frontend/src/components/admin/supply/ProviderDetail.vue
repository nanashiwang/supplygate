<template>
  <BaseDialog :show="true" :title="t('supplyOps.dashboard') + ' · ' + providerName(row)" width="extra-wide" @close="emit('close')">
    <div class="space-y-4" :aria-busy="loading">
      <div class="flex flex-wrap justify-between gap-2 text-sm">
        <span class="break-all">#{{ row.user_id }}<template v-if="row.email"> · {{ row.email }}</template></span>
        <span class="workspace-caption">{{ period.start_date }} – {{ period.end_date }} · {{ period.timezone }}</span>
      </div>
      <div v-if="chips.length" class="workspace-tools">
        <button v-for="chip in chips" :key="chip.key" class="workspace-chip" @click="removeFilter(chip.key)">
          <span class="truncate">{{ chip.label }}</span><X :size="13" class="shrink-0" />
        </button>
        <button class="workspace-tool" @click="reset">{{ t('supplyOps.clear') }}</button>
      </div>
      <div v-if="failed" class="workspace-tools" role="alert">
        {{ t('supplyOps.failed') }}
        <button class="btn btn-secondary btn-sm" @click="load(callPage)">{{ t('supplyOps.refresh') }}</button>
      </div>
      <div v-else-if="!detail" class="flex justify-center py-12"><LoadingSpinner /></div>
      <template v-else>
        <div class="money">
          <div v-for="key in amountKeys" :key="key">
            <span class="workspace-caption">{{ amountLabel(key) }}</span>
            <strong>{{ exactUSD(detail.summary[key]) }}</strong>
          </div>
        </div>
        <div class="workspace-tools workspace-caption">
          <span>{{ t('supplyOps.request') }} {{ formatCount(detail.total) }}</span>
          <span>· {{ formatCount(detail.summary.tokens) }} tokens</span>
          <span v-if="detail.summary.pending_requests" class="text-amber-600 dark:text-amber-400">
            {{ t('supplyOps.pendingPrice', { n: detail.summary.pending_requests }) }}
          </span>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="segment-group" role="group" :aria-label="t('supplyOps.dashboard')">
            <button v-for="key in tabs" :key="key" :aria-pressed="tab === key" @click="switchTab(key)">
              {{ t('supplyOps.' + key) }} <small>{{ formatCount(key === 'calls' ? detail.total : detail[key].length) }}</small>
            </button>
          </div>
          <div class="workspace-tools list-tools">
            <label v-if="tab === 'accounts' || tab === 'models'" class="workspace-search">
              <Search />
              <input v-model.trim="query" type="search" class="input" :placeholder="searchLabel" :aria-label="searchLabel">
            </label>
            <button v-if="tab === 'calls'" class="workspace-tool" :disabled="!detail.calls.length || loading" @click="exportCalls">
              <Download />{{ t('supplyOps.export') }}
            </button>
            <button v-else class="workspace-tool" :disabled="!rows.length" @click="exportRows">
              <Download />{{ t('supplyOps.exportRows') }}
            </button>
          </div>
        </div>
        <template v-if="tab !== 'calls'">
          <p v-if="!rows.length" class="workspace-description py-6 text-center">{{ t(query ? 'supplyOps.noRows' : 'supplyOps.noTraffic') }}</p>
          <template v-else>
            <p class="workspace-caption">{{ t('supplyOps.drillHint') }}</p>
            <div class="records" tabindex="0">
              <table class="breakdown">
                <thead>
                  <tr>
                    <th>{{ dimension }}</th>
                    <th>{{ t('supplyOps.official') }}</th>
                    <th>{{ t('supplyOps.share') }}</th>
                    <th>{{ t('supplyOps.request') }}</th>
                    <th>Tokens</th>
                    <th>{{ t('supplyOps.charged') }}</th>
                    <th>{{ t('supplyOps.estimated') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="item in visibleRows" :key="item.account_id || item.name">
                    <td>
                      <button class="name" :title="rowLabel(item)" :disabled="!item.requests" @click="drill(item)">
                        {{ rowLabel(item) }} <ChevronRight v-if="item.requests" :size="14" />
                      </button>
                      <small v-if="item.pool || item.withdrawn">
                        {{ item.pool ? poolLabel(item.pool) : '' }} {{ item.withdrawn ? t('supplyOps.withdrawn') : '' }}
                      </small>
                    </td>
                    <td :data-label="t('supplyOps.official')"><strong :title="exactUSD(item.official)">{{ usd(item.official) }}</strong></td>
                    <td :data-label="t('supplyOps.share')">
                      <div class="share">
                        <span><i :style="{ width: share(item) + '%' }"></i></span>{{ share(item).toFixed(1) }}%
                      </div>
                    </td>
                    <td :data-label="t('supplyOps.request')">
                      {{ formatCount(item.requests) }}
                      <small v-if="item.pending_requests">{{ t('supplyOps.pendingPrice', { n: item.pending_requests }) }}</small>
                    </td>
                    <td data-label="Tokens">{{ formatCount(item.tokens) }}</td>
                    <td :data-label="t('supplyOps.charged')" :title="exactUSD(item.charged)">{{ usd(item.charged) }}</td>
                    <td :data-label="t('supplyOps.estimated')" :title="exactUSD(item.supply)">{{ usd(item.supply) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <Pagination v-if="rows.length > pageSize" v-model:page="groupPage" :total="rows.length"
              :page-size="pageSize" :show-page-size-selector="false" />
          </template>
        </template>
        <p v-else-if="!detail.total" class="workspace-description py-6 text-center">{{ t('supplyOps.noTraffic') }}</p>
        <template v-else>
          <div class="records" :aria-busy="loading" tabindex="0">
            <table class="calls">
              <thead>
                <tr>
                  <th>{{ t('supplyOps.when') }} / {{ t('supplyOps.requestId') }}</th>
                  <th>{{ t('supplyOps.account') }} / Key ID</th>
                  <th>{{ t('supplyOps.model') }} / {{ t('supplyOps.pool') }}</th>
                  <th>Tokens</th>
                  <th v-for="key in amountKeys" :key="key">{{ amountLabel(key) }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="call in detail.calls" :key="call.id">
                  <td>
                    {{ reportTime(call.created_at, period.timezone) }}
                    <small :title="call.request_id">{{ call.request_id || '#' + call.id }}</small>
                  </td>
                  <td>
                    <span :title="call.account_name">#{{ call.account_id }} {{ call.account_name }}</span>
                    <small>Key #{{ call.key_id }}</small>
                  </td>
                  <td>{{ call.model }}
                    <small>{{ poolLabel(call.pool) }}<template v-if="call.channel"> · {{ call.channel }}</template></small>
                    <small v-if="call.pending">{{ t('supplyOps.pendingLabel') }}</small>
                    <small v-else-if="call.discount !== undefined">{{ formatPercent(call.discount) }}</small>
                  </td>
                  <td>{{ formatCount(call.tokens) }}</td>
                  <td v-for="key in amountKeys" :key="key" :title="exactUSD(call[key])">{{ usd(call[key]) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <Pagination v-if="detail.total > detail.page_size" :page="detail.page" :total="detail.total"
            :page-size="detail.page_size" :show-page-size-selector="false" @update:page="load" />
        </template>
      </template>
    </div>
    <template #footer>
      <div class="workspace-tools justify-end">
        <RouterLink :to="{ path: '/admin/suppliers', query: { supplier_id: row.supplier_id } }" class="btn btn-secondary">
          {{ t('supplyOps.reviewLink') }}
        </RouterLink>
        <RouterLink v-if="!auth.isSimpleMode" :to="statementRoute(row, period.statement_month)" class="btn btn-primary">
          {{ period.statement_month }} · {{ t('supplyOps.settle') }} <ArrowRight />
        </RouterLink>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRight, ChevronRight, Download, Search, X } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import { suppliersAPI, type SupplyBreakdown, type SupplyDetail, type SupplyDrilldown, type SupplyProvider, type SupplyReport } from '@/api/admin/suppliers'
import { formatPercent } from '@/api/supplyCatalog'
import { getPoolScopeOption } from '@/constants/poolScopes'
import { useAuthStore } from '@/stores'
import { formatCount } from '@/utils/supplierReport'
import { downloadUsageCSV, exactUSD, providerName, reportTime, statementRoute, usd } from '@/utils/supplyOperations'

const props = defineProps<{ row: SupplyProvider; period: SupplyReport }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const auth = useAuthStore()
const detail = ref<SupplyDetail>()
const failed = ref(false)
const loading = ref(false)
let request: AbortController | undefined
const pageSize = 10
const callPage = ref(1)
const groupPage = ref(1)
const tabs = ['accounts', 'models', 'pools', 'calls'] as const
type Tab = typeof tabs[number]
const tab = ref<Tab>('accounts')
const query = ref('')
const filters = ref<SupplyDrilldown>({})
const amountKeys = ['official', 'supply', 'charged', 'standard'] as const
const amountLabel = (key: typeof amountKeys[number]) => t('supplyOps.' + (key === 'supply' ? 'estimated' : key))
const dimension = computed(() => t('supplyOps.' + ({ accounts: 'account', models: 'model', pools: 'pool', calls: 'calls' })[tab.value]))
const searchLabel = computed(() => t(tab.value === 'accounts' ? 'supplyOps.accountSearch' : 'supplyOps.modelSearch'))
const chips = computed(() => {
  const { account_id, pool, model } = filters.value
  const result: { key: keyof SupplyDrilldown; label: string }[] = []
  if (pool) result.push({ key: 'pool', label: poolLabel(pool) })
  if (account_id) result.push({ key: 'account_id', label: t('supplyOps.account') + ' #' + account_id })
  if (model) result.push({ key: 'model', label: model })
  return result
})

function poolLabel(pool: string) {
  const option = getPoolScopeOption(pool)
  return option ? t(option.labelKey) : pool === 'unknown' ? t('supplyOps.unknownPool') : pool
}
function rowLabel(item: SupplyBreakdown) {
  if (item.account_id) return ('#' + item.account_id + ' ' + item.name).trim()
  return tab.value === 'pools' ? poolLabel(item.name) : item.name
}
function share(item: SupplyBreakdown) {
  const total = detail.value?.summary.official
  return total ? item.official / total * 100 : 0
}
const rows = computed(() => {
  if (!detail.value || tab.value === 'calls') return []
  const all = detail.value[tab.value]
  const needle = query.value.toLowerCase()
  return needle ? all.filter(item => rowLabel(item).toLowerCase().includes(needle)) : all
})
const visibleRows = computed(() => rows.value.slice((groupPage.value - 1) * pageSize, groupPage.value * pageSize))
watch(query, () => { groupPage.value = 1 })

function switchTab(next: Tab) {
  query.value = ''
  groupPage.value = 1
  tab.value = next
}
function drill(item: SupplyBreakdown) {
  if (tab.value === 'accounts') filters.value.account_id = item.account_id
  if (tab.value === 'models') filters.value.model = item.name
  if (tab.value === 'pools') filters.value.pool = item.name
  switchTab(!filters.value.account_id ? 'accounts' : !filters.value.model ? 'models' : 'calls')
  void load(1)
}
function removeFilter(key: keyof SupplyDrilldown) {
  delete filters.value[key]
  switchTab(key === 'account_id' ? 'accounts' : key === 'model' ? 'models' : 'pools')
  void load(1)
}
function reset() {
  filters.value = {}
  switchTab('accounts')
  void load(1)
}
async function load(page: number) {
  request?.abort()
  const active = new AbortController()
  request = active
  callPage.value = page
  failed.value = false
  loading.value = true
  if (page === 1) detail.value = undefined
  try {
    const { start_date, end_date } = props.period
    const data = await suppliersAPI.detail(props.row.supplier_id, {
      start_date, end_date, page, page_size: pageSize, ...filters.value
    }, active.signal)
    if (!active.signal.aborted) detail.value = data
  } catch {
    if (!active.signal.aborted) failed.value = true
  } finally {
    if (!active.signal.aborted) loading.value = false
  }
}

const filename = computed(() => ['starpool', props.row.user_id, props.period.start_date, props.period.end_date, tab.value].join('-'))
function exportRows() {
  downloadUsageCSV(
    [dimension.value, t('supplyOps.pool'), t('supplyOps.request'), 'Tokens', ...amountKeys.map(k => amountLabel(k) + ' (USD)'), t('supplyOps.pendingLabel')],
    rows.value.map(item => [rowLabel(item), item.pool || (tab.value === 'pools' ? item.name : ''), item.requests, item.tokens,
      ...amountKeys.map(k => item[k]), item.pending_requests]),
    filename.value
  )
}
function exportCalls() {
  if (!detail.value) return
  const { calls, page } = detail.value
  downloadUsageCSV(
    [t('supplyOps.when'), t('supplyOps.requestId'), 'Account ID', t('supplyOps.account'), 'Key ID', t('supplyOps.model'), t('supplyOps.pool'),
      'Tokens', ...amountKeys.map(k => amountLabel(k) + ' (USD)'), t('supplyOps.pendingLabel')],
    calls.map(c => [c.created_at, c.request_id || '#' + c.id, c.account_id, c.account_name, c.key_id, c.model, c.pool,
      c.tokens, ...amountKeys.map(k => c[k]), c.pending ? 1 : 0]),
    filename.value + '-p' + page
  )
}
onMounted(() => load(1))
onUnmounted(() => request?.abort())
</script>

<style scoped>
.money { display: grid; gap: 12px; grid-template-columns: repeat(4, minmax(0, 1fr)); padding: 16px; border-radius: 12px; background: var(--soft); font-variant-numeric: tabular-nums; }
.money strong { display: block; margin-top: 5px; font-size: 18px; overflow-wrap: anywhere; }
.money > :first-child strong, .name:enabled { color: var(--color-primary-600, #4f46e5); }
.dark .money > :first-child strong, .dark .name:enabled { color: #a5b4fc; }
.list-tools { flex-wrap: nowrap; }
.list-tools .workspace-search { flex: 1; min-width: 0; width: 210px; }
.segment-group button[aria-pressed=true] { font-weight: 650; box-shadow: inset 0 -2px currentColor; }
.records { border-radius: 12px; border: 1px solid var(--line); font-size: 13px; font-variant-numeric: tabular-nums; overflow: auto; }
.records[aria-busy=true] { opacity: .6; }
table { width: 100%; text-align: right; white-space: nowrap; }
th, td { padding: 11px 12px; }
th { color: var(--muted); font-weight: 500; font-size: 12px; background: var(--soft); }
td { border-top: 1px solid var(--line); }
tr:hover td { background: color-mix(in srgb, var(--soft) 56%, transparent); }
th:first-child, td:first-child, .calls th:nth-child(-n+3), .calls td:nth-child(-n+3) { text-align: left; }
small { color: var(--muted); font-size: 12px; }
td small, .calls td span { display: block; max-width: 200px; overflow: hidden; text-overflow: ellipsis; }
.name { display: flex; align-items: center; text-align: left; font-weight: 550; max-width: 275px; overflow-wrap: anywhere; white-space: normal; }
.name:enabled:hover { text-decoration: underline; }
.name svg { flex-shrink: 0; }
.share { display: flex; align-items: center; justify-content: space-between; gap: 8px; width: 112px; margin-left: auto; font-size: 12px; }
.share span { width: 60px; height: 5px; background: var(--line); border-radius: 3px; }
.share i { display: block; height: 100%; border-radius: inherit; background: #818cf8; }
@media(max-width: 720px) {
  .money { grid-template-columns: repeat(2, minmax(0, 1fr)); padding: 12px; }
  .money strong { font-size: 15px; margin-top: 0; }
  .segment-group button { font-size: 12px; padding: 6px; }
  .list-tools { width: 100%; justify-content: flex-end; }
  .breakdown thead { display: none; }
  .breakdown, .breakdown tbody { display: block; }
  .breakdown tr { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 9px; padding: 12px; }
  .breakdown tr + tr { border-top: 1px solid var(--line); }
  .breakdown td { border: 0; padding: 0; text-align: left; white-space: normal; overflow-wrap: anywhere; }
  .breakdown td:first-child { grid-column: 1 / -1; }
  .breakdown td[data-label]::before { content: attr(data-label); display: block; color: var(--muted); font-size: 11px; }
  .share { margin: 0; max-width: 100%; }
  th, td { padding: 10px 8px; }
}
</style>
