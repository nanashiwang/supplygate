<template>
  <section>
    <div class="workspace-section">
      <h2>{{ t(full ? 'supplyOps.user' : 'supplyOps.rank') }}</h2>
      <div class="workspace-tools">
        <span v-if="full" class="workspace-caption">{{ t('supplyOps.matches', { n: data.summary.providers }) }}</span>
        <button v-if="full && data.items.length" class="workspace-tool" @click="exportPage">
          <Download />{{ t('supplyOps.export') }}
        </button>
        <RouterLink v-if="!full" :to="{ path: '/admin/provider-usage', query: { start_date: data.start_date, end_date: data.end_date } }" class="workspace-tool">
          {{ t('supplyOps.more') }} <ArrowRight />
        </RouterLink>
      </div>
    </div>
    <div class="directory">
      <div v-if="!data.items.length" class="no-rows">
        <UsersRound :size="20" />
        <strong>{{ t(filtered ? 'supplyOps.noMatch' : 'supplyOps.empty') }}</strong>
        <p class="workspace-description">{{ t(filtered ? 'supplyOps.missing' : 'supplyOps.emptyNote') }}</p>
        <button v-if="filtered" class="btn btn-secondary btn-sm" @click="emit('clear')">{{ t('supplyOps.clear') }}</button>
        <RouterLink v-else-if="!auth.isSimpleMode" to="/admin/users" class="btn btn-secondary btn-sm">{{ t('supplyOps.invite') }} <ArrowRight /></RouterLink>
      </div>
      <table v-else>
        <thead>
          <tr>
            <th>{{ t('supplyOps.user') }}</th>
            <th>{{ t('supplyOps.inventory') }}</th>
            <th>{{ t('supplyOps.request') }} / Tokens</th>
            <th>{{ t('supplyOps.official') }}</th>
            <th>{{ t('supplyOps.charged') }}</th>
            <th>{{ t('supplyOps.estimated') }}</th>
            <th v-if="!auth.isSimpleMode">{{ data.statement_month }} · {{ t('supplyOps.bill') }}</th>
            <th>{{ t('supplyOps.action') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in data.items" :key="row.supplier_id">
            <td class="identity">
              <button type="button" class="block max-w-full truncate font-medium hover:underline"
                :title="providerName(row)" @click="emit('open', row)">{{ providerName(row) }}</button>
              <small class="truncate" :title="row.email">#{{ row.user_id }}<template v-if="row.email"> · {{ row.email }}</template></small>
            </td>
            <td :data-label="t('supplyOps.inventory')">
              <RouterLink :to="{ path: '/admin/suppliers', query: { supplier_id: row.supplier_id } }" class="hover:underline">
                {{ row.available }} / {{ row.accounts }}
                <small v-if="row.pending">{{ t('supplyOps.pending') }} {{ row.pending }}</small>
              </RouterLink>
            </td>
            <td :data-label="t('supplyOps.request') + ' / Tokens'">
              <span>{{ formatCount(row.requests) }}<small :title="formatCount(row.tokens)">{{ compact(row.tokens) }} tokens</small></span>
            </td>
            <td :data-label="t('supplyOps.official')">
              <strong :title="exactUSD(row.official)">{{ usd(row.official) }}</strong>
              <small v-if="row.pending_requests">{{ t('supplyOps.pendingPrice', { n: row.pending_requests }) }}</small>
            </td>
            <td :data-label="t('supplyOps.charged')" :title="exactUSD(row.charged)">{{ usd(row.charged) }}</td>
            <td :data-label="t('supplyOps.estimated')">
              <strong :title="exactUSD(row.supply)">{{ usd(row.supply) }}</strong>
            </td>
            <td v-if="!auth.isSimpleMode" :data-label="data.statement_month + ' · ' + t('supplyOps.bill')">
              <RouterLink :to="statementRoute(row, data.statement_month)" class="hover:underline">
                <span class="bill" :class="row.statement_status">{{ t('supplyOps.' + (row.statement_status || 'none')) }}</span>
                <small v-if="row.statement_status">{{ usd(row.statement_status === 'paid' ? row.paid : row.payable) }}</small>
              </RouterLink>
            </td>
            <td class="actions">
              <button class="btn btn-secondary btn-sm" @click="emit('open', row)">{{ t('supplyOps.dashboard') }}</button>
              <RouterLink v-if="!auth.isSimpleMode" :to="statementRoute(row, data.statement_month)" class="workspace-tool">
                {{ t('supplyOps.settle') }} <ArrowUpRight />
              </RouterLink>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <Pagination v-if="full && data.summary.providers > data.page_size" class="mt-3" :page="data.page" :total="data.summary.providers"
      :page-size="data.page_size" :show-page-size-selector="false" @update:page="emit('change', $event)" />
  </section>
</template>

<script setup lang="ts">
import { ArrowRight, ArrowUpRight, Download, UsersRound } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores'
import type { SupplyProvider, SupplyReport } from '@/api/admin/suppliers'
import { compact, formatCount } from '@/utils/supplierReport'
import { downloadUsageCSV, exactUSD, providerName, statementRoute, usd } from '@/utils/supplyOperations'
import Pagination from '@/components/common/Pagination.vue'

const props = defineProps<{ data: SupplyReport; full: boolean; filtered: boolean }>()
const emit = defineEmits<{ open: [row: SupplyProvider]; clear: []; change: [page: number] }>()
const auth = useAuthStore()
const { t } = useI18n()
function exportPage() {
  const { items, start_date, end_date, page } = props.data
  downloadUsageCSV(
    ['User ID', t('supplyOps.user'), 'Email', t('supplyOps.request'), 'Tokens', t('supplyOps.official') + ' (USD)', t('supplyOps.standard') + ' (USD)',
      t('supplyOps.charged') + ' (USD)', t('supplyOps.estimated') + ' (USD)', t('supplyOps.last')],
    items.map(p => [p.user_id, providerName(p), p.email, p.requests, p.tokens, p.official, p.standard, p.charged, p.supply, p.last_used || '']),
    'starpool-' + start_date + '-' + end_date + '-p' + page
  )
}
</script>

<style scoped>
.directory { overflow: auto; border: 1px solid var(--line); border-radius: 14px; }
.no-rows { padding: 36px 14px; text-align: center; display: grid; justify-items: center; gap: 8px; }
.no-rows svg { color: var(--muted); }
.no-rows .btn { margin-top: 6px; }
table { width: 100%; white-space: nowrap; font-size: 13px; font-variant-numeric: tabular-nums; }
th, td { padding: 13px 14px; text-align: right; }
th { font-weight: 500; background: var(--soft); color: var(--muted); font-size: 12px; }
td { border-top: 1px solid var(--line); }
tr:hover td { background: color-mix(in srgb, var(--soft) 56%, transparent); }
th:first-child, .identity { text-align: left; max-width: 244px; }
small { display: block; font-size: 12px; margin-top: 3px; color: var(--muted); }
.bill { font-size: 12px; color: var(--muted); display: inline-flex; align-items: center; gap: 5px; }
.bill::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: var(--line); }
.bill.draft::before { background: #8090bb; }
.bill.confirmed::before { background: #f59e0b; }
.bill.paid::before { background: #0cba82; }
.actions .workspace-tool { margin-left: 4px; }
@media(max-width: 1280px) {
  th, td { padding: 12px 8px; }
  .identity { max-width: 168px; }
}
@media(max-width: 900px) {
  .directory { border: 0; }
  table, tbody { display: grid; gap: 12px; }
  thead { display: none; }
  tr { padding: 14px; border: 1px solid var(--line); border-radius: 14px; display: grid; gap: 10px; }
  td { padding: 0; border: 0; display: flex; justify-content: space-between; align-items: center; gap: 6px; }
  td[data-label]::before { content: attr(data-label); color: var(--muted); font-size: 12px; }
  .identity { display: block; max-width: 100%; min-width: 0; border-bottom: 1px solid var(--line); padding-bottom: 10px; }
  .actions { justify-content: flex-end; }
  small { display: inline; margin-left: 5px; }
  .identity small { display: block; margin-left: 0; }
}
</style>
