<template>
  <BaseDialog :show="true" :title="t('supplyOps.details') + ' · ' + providerName(row)" width="extra-wide" @close="emit('close')">
    <div class="space-y-5">
      <div class="flex flex-wrap justify-between gap-2 text-sm">
        <span class="break-all">#{{ row.user_id }}<template v-if="row.email"> · {{ row.email }}</template></span>
        <span class="workspace-caption">{{ period.start_date }} – {{ period.end_date }} · {{ period.timezone }}</span>
      </div>
      <div class="money">
        <div v-for="key in amountKeys" :key="key">
          <span class="workspace-caption">{{ amountLabel(key) }}</span>
          <strong>{{ exactUSD(row[key]) }}</strong>
        </div>
      </div>
      <div v-if="failed" class="workspace-tools" role="alert">
        {{ t('supplyOps.failed') }}
        <button class="btn btn-secondary btn-sm" @click="load(currentPage)">{{ t('supplyOps.refresh') }}</button>
      </div>
      <div v-else-if="!detail" class="flex justify-center py-12"><LoadingSpinner /></div>
      <p v-else-if="!detail.total" class="workspace-description py-4">{{ t('supplyOps.noTraffic') }}</p>
      <template v-else>
        <div class="grid min-w-0 gap-4 md:grid-cols-2">
          <section v-for="group in groups" :key="group.title" class="min-w-0">
            <h3>{{ group.title }}</h3>
            <div class="rank">
              <div v-for="item in group.rows" :key="item.account_id || item.name">
                <span class="truncate" :title="item.name">
                  {{ item.name || '#' + item.account_id }}
                  <small v-if="item.withdrawn"> · {{ t('supplyOps.withdrawn') }}</small>
                </span>
                <small>{{ formatCount(item.requests) }} · {{ compact(item.tokens) }} tokens</small>
                <strong :title="exactUSD(item.supply)">{{ usd(item.supply) }}</strong>
              </div>
            </div>
          </section>
        </div>
        <div>
          <div class="flex items-center justify-between gap-2">
            <h3>{{ t('supplyOps.calls') }} ({{ formatCount(detail.total) }})</h3>
            <button class="workspace-tool" :disabled="loading" @click="exportCalls"><Download />{{ t('supplyOps.export') }}</button>
          </div>
          <div class="records" :aria-busy="loading" tabindex="0">
            <table>
              <thead>
                <tr>
                  <th>{{ t('supplyOps.when') }} / {{ t('supplyOps.requestId') }}</th>
                  <th>{{ t('supplyOps.account') }} / Key ID</th>
                  <th>{{ t('supplyOps.model') }}</th>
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
                    <span :title="call.account_name">{{ call.account_name || '#' + call.account_id }}</span>
                    <small>Key #{{ call.key_id }}</small>
                  </td>
                  <td>{{ call.model }}
                    <small v-if="call.channel">{{ call.supply_mode === 'subscription' ? '订阅' : 'API' }} · {{ call.channel }} · {{ call.pending ? '待核价' : formatPercent(call.discount) }}</small>
                  </td>
                  <td>{{ formatCount(call.tokens) }}</td>
                  <td v-for="key in amountKeys" :key="key" :title="exactUSD(call[key])">{{ usd(call[key]) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <Pagination v-if="detail.total > detail.page_size" class="mt-3" :page="detail.page" :total="detail.total"
            :page-size="detail.page_size" :show-page-size-selector="false" @update:page="load" />
        </div>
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
import { formatPercent } from '@/api/supplyCatalog'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRight, Download } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import { suppliersAPI, type SupplyDetail, type SupplyProvider, type SupplyReport } from '@/api/admin/suppliers'
import { useAuthStore } from '@/stores'
import { compact, formatCount } from '@/utils/supplierReport'
import { downloadUsageCSV, exactUSD, providerName, reportTime, statementRoute, usd } from '@/utils/supplyOperations'

const props = defineProps<{ row: SupplyProvider; period: SupplyReport }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const auth = useAuthStore()
const detail = ref<SupplyDetail>()
const failed = ref(false)
const loading = ref(false)
const currentPage = ref(1)
let request: AbortController | undefined
const amountKeys = ['standard', 'charged', 'supply'] as const
const amountLabel = (key: typeof amountKeys[number]) => t('supplyOps.' + (key === 'supply' ? 'estimated' : key))
const groups = computed(() => [
  { title: t('supplyOps.topAccounts'), rows: detail.value?.accounts || [] },
  { title: t('supplyOps.topModels'), rows: detail.value?.models || [] }
])

async function load(page: number) {
  request?.abort()
  const active = new AbortController()
  request = active
  currentPage.value = page
  failed.value = false
  loading.value = true
  try {
    const { start_date, end_date } = props.period
    const data = await suppliersAPI.detail(props.row.supplier_id, { start_date, end_date, page, page_size: 10 }, active.signal)
    if (!active.signal.aborted) detail.value = data
  } catch {
    if (!active.signal.aborted) failed.value = true
  } finally {
    if (!active.signal.aborted) loading.value = false
  }
}

function exportCalls() {
  if (!detail.value) return
  const { calls, page, start_date, end_date } = detail.value
  downloadUsageCSV(
    [t('supplyOps.when'), t('supplyOps.requestId'), 'Account ID', t('supplyOps.account'), 'Key ID', t('supplyOps.model'),
      'Tokens', ...amountKeys.map(k => amountLabel(k) + ' (USD)')],
    calls.map(c => [c.created_at, c.request_id || '#' + c.id, c.account_id, c.account_name, c.key_id, c.model,
      c.tokens, c.standard, c.charged, c.supply]),
    'starpool-user-' + props.row.user_id + '-' + start_date + '-' + end_date + '-p' + page
  )
}
onMounted(() => load(1))
onUnmounted(() => request?.abort())
</script>

<style scoped>
.money { display: grid; gap: 12px; grid-template-columns: repeat(3, minmax(0, 1fr)); padding: 16px; border-radius: 12px; background: var(--soft); }
.money strong { display: block; margin-top: 5px; font-size: 18px; overflow-wrap: anywhere; }
h3 { font-size: 14px; font-weight: 550; }
.rank, .records { margin-top: 10px; border-radius: 12px; border: 1px solid var(--line); font-size: 13px; font-variant-numeric: tabular-nums; overflow: auto; }
.rank { max-height: 182px; }
.rank > div { display: grid; align-items: center; gap: 10px; grid-template-columns: minmax(0,1fr) auto auto; padding: 10px; }
.rank > div + div, td { border-top: 1px solid var(--line); }
.records[aria-busy=true] { opacity: .6; }
table { width: 100%; text-align: right; white-space: nowrap; }
th, td { padding: 10px; }
th { color: var(--muted); font-weight: 500; font-size: 12px; background: var(--soft); }
th:nth-child(-n+3), td:nth-child(-n+3) { text-align: left; }
small { color: var(--muted); font-size: 12px; }
td small, td span { display: block; max-width: 170px; overflow: hidden; text-overflow: ellipsis; }
@media(max-width: 620px) {
  .money { grid-template-columns: 1fr; gap: 6px; }
  .money > div { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .money strong { font-size: 15px; margin-top: 0; }
}
</style>
