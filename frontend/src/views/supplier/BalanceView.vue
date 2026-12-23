<template>
  <AppLayout>
    <div class="workspace-report space-y-5">
      <div class="workspace-heading">
        <div>
          <h1>{{ t('finance.balance.title') }}</h1>
          <p class="mt-1 max-w-4xl">{{ t('finance.balance.subtitle') }}</p>
        </div>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="loadAll">
          <RefreshCw :class="{ 'animate-spin': loading }" />{{ t('finance.refresh') }}
        </button>
      </div>

      <div v-if="loading && !loaded" class="flex justify-center py-12">
        <LoadingSpinner />
      </div>
      <EmptyState
        v-else-if="failed"
        :title="t('workspace.loadFailed')"
        :action-text="t('workspace.retry')"
        @action="loadAll"
      />
      <template v-else>
        <!-- Withdrawable Balance Stat Card -->
        <div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          <div class="finance-stat-card">
            <div class="finance-stat-head">
              <span class="finance-stat-title">{{ t('finance.withdrawableBalance') }}</span>
              <RouterLink to="/supplier/withdrawals" class="finance-link">
                {{ t('finance.goWithdraw') }}
              </RouterLink>
            </div>
            <div class="finance-stat-value tabular-nums">
              {{ formatFinanceUSD(overview?.withdrawable_balance ?? 0) }}
            </div>
            <div class="finance-stat-foot">
              {{ t('finance.flooredToCent') }}
            </div>
          </div>
        </div>

        <!-- Balance Ledger Card -->
        <section class="finance-card">
          <header class="finance-card-head">
            <h2>{{ t('finance.balance.listTitle') }}</h2>
            <span class="workspace-caption tabular-nums">
              {{ t('finance.statements.totalRecords', { total: ledger?.total ?? 0 }) }}
            </span>
          </header>
          <div class="finance-card-body space-y-4">
            <!-- Toolbar -->
            <div class="workspace-tools">
              <select v-model="typeFilter" class="input w-40" :aria-label="t('finance.balance.colType')" @change="loadLedger(1)">
                <option value="">{{ t('finance.balance.allTypes') }}</option>
                <option value="settlement">{{ t('finance.balance.typeSettlement') }}</option>
                <option value="withdrawal">{{ t('finance.balance.typeWithdrawal') }}</option>
                <option value="transfer">{{ t('finance.balance.typeTransfer') }}</option>
              </select>
              <div class="workspace-tools w-full sm:w-auto">
                <input
                  v-model="startDate"
                  type="date"
                  class="input"
                  :aria-label="t('finance.balance.startDate')"
                  @change="onDateChange"
                />
                <span class="workspace-description">-</span>
                <input
                  v-model="endDate"
                  type="date"
                  class="input"
                  :aria-label="t('finance.balance.endDate')"
                  @change="onDateChange"
                />
              </div>
              <button type="button" class="btn btn-secondary btn-sm" @click="resetFilters">
                {{ t('finance.balance.reset') }}
              </button>
            </div>
            <p v-if="invalidRange" role="alert" class="text-xs text-rose-600 dark:text-rose-400">
              {{ t('bills.rangeError') }}
            </p>

            <!-- Period Reconciliation Summary Bar -->
            <div v-if="ledger" class="ledger-summary tabular-nums">
              <span class="ledger-summary-range">{{ rangeDescription }}</span>
              <span class="ledger-summary-item">
                {{ t('finance.balance.openingBalance') }}
                <b>{{ formatFinanceUSD(ledger.summary.opening_balance) }}</b>
              </span>
              <span class="ledger-summary-item">
                {{ t('finance.balance.settlementIn') }}
                <b>{{ formatSignedFinanceUSD(ledger.summary.settlement_total) }}</b>
              </span>
              <span v-if="Math.abs(ledger.summary.transfer_total) >= 0.00005" class="ledger-summary-item">
                {{ t('finance.balance.transferNet') }}
                <b>{{ formatSignedFinanceUSD(ledger.summary.transfer_total) }}</b>
              </span>
              <span class="ledger-summary-item">
                {{ t('finance.balance.withdrawalNet') }}
                <b>{{ formatSignedFinanceUSD(ledger.summary.withdrawal_total) }}</b>
              </span>
              <span class="ledger-summary-item">
                {{ t('finance.balance.closingBalance') }}
                <b>{{ formatFinanceUSD(ledger.summary.closing_balance) }}</b>
              </span>
            </div>

            <!-- Ledger Table -->
            <div class="overflow-x-auto">
              <table class="finance-table w-full min-w-[760px] text-sm tabular-nums">
                <thead>
                  <tr>
                    <th class="text-left">{{ t('finance.balance.colTime') }}</th>
                    <th class="text-left">{{ t('finance.balance.colType') }}</th>
                    <th class="text-right">{{ t('finance.balance.colDelta') }}</th>
                    <th class="text-right">{{ t('finance.balance.colBalanceAfter') }}</th>
                    <th class="text-left">{{ t('finance.balance.colRemark') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-if="!ledger?.items.length">
                    <td colspan="5" class="py-10 text-center text-sm text-gray-500 dark:text-dark-400">
                      {{ t('finance.balance.empty') }}
                    </td>
                  </tr>
                  <tr v-for="entry in ledger?.items" :key="entry.id">
                    <td class="whitespace-nowrap">{{ formatShortDateTime(entry.occurred_at) }}</td>
                    <td>
                      <span class="finance-tag" :class="typeTone(entry.type)">
                        {{ typeLabel(entry.type) }}
                      </span>
                    </td>
                    <td class="text-right font-medium" :class="deltaClass(entry.delta)">
                      {{ formatSignedFinanceUSD(entry.delta) }}
                    </td>
                    <td class="text-right">{{ formatFinanceUSD(entry.balance_after) }}</td>
                    <td>
                      <div class="break-words">{{ formatEntryTitle(entry) }}</div>
                      <div v-if="formatEntrySubtitle(entry)" class="workspace-caption mt-0.5 break-words">
                        {{ formatEntrySubtitle(entry) }}
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>

            <Pagination
              v-if="ledger && ledger.total > pageSize"
              :page="page"
              :total="ledger.total"
              :page-size="pageSize"
              :show-page-size-selector="false"
              @update:page="loadLedger"
            />
          </div>
        </section>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw } from '@lucide/vue'
import {
  formatFinanceUSD,
  formatShortDateTime,
  formatSignedFinanceUSD,
  supplierFinanceAPI,
  type LedgerEntryType,
  type SupplierBalanceLedgerEntry,
  type SupplierBalanceLedgerResponse,
  type SupplierFinanceOverview
} from '@/api/supplierFinance'
import AppLayout from '@/components/layout/AppLayout.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'

const { t } = useI18n()

const loading = ref(true)
const loaded = ref(false)
const failed = ref(false)
const overview = ref<SupplierFinanceOverview | null>(null)
const ledger = ref<SupplierBalanceLedgerResponse | null>(null)
const typeFilter = ref<LedgerEntryType | ''>('')
const startDate = ref('')
const endDate = ref('')
const page = ref(1)
const pageSize = 20

const invalidRange = computed(() => Boolean(startDate.value && endDate.value && startDate.value > endDate.value))

const rangeDescription = computed(() => {
  if (!ledger.value) return ''
  const s = ledger.value.summary.start_date
  const e = ledger.value.summary.end_date
  const today = overview.value?.updated_at?.slice(0, 10)
  if (!startDate.value && !endDate.value) {
    return t('finance.balance.rangeRecent', { start: s, days: 15 })
  }
  if (today && e === today) {
    const days = Math.round((Date.parse(e + 'T00:00:00Z') - Date.parse(s + 'T00:00:00Z')) / 86_400_000) + 1
    if (days > 0) return t('finance.balance.rangeRecent', { start: s, days })
  }
  return t('finance.balance.rangeLabel', { start: s, end: e })
})

function typeLabel(type: LedgerEntryType): string {
  switch (type) {
    case 'settlement': return t('finance.balance.typeSettlement')
    case 'withdrawal': return t('finance.balance.typeWithdrawal')
    case 'transfer': return t('finance.balance.typeTransfer')
    default: return type
  }
}

function typeTone(type: LedgerEntryType): string {
  switch (type) {
    case 'settlement': return 'green'
    case 'withdrawal': return 'orange'
    case 'transfer': return 'gold'
    default: return 'muted'
  }
}

function deltaClass(delta: number): string {
  if (delta > 0.00005) return 'text-emerald-600 dark:text-emerald-400'
  if (delta < -0.00005) return 'text-rose-600 dark:text-rose-400'
  return ''
}

function formatEntryTitle(entry: SupplierBalanceLedgerEntry): string {
  switch (entry.subtype) {
    case 'realtime':
      return t('finance.balance.entryRealtimeTitle', { date: entry.ref_date || '' })
    case 'statement_confirmed':
      return t('finance.balance.entryStatementTitle', { id: entry.ref_id, period: entry.ref_period || '' })
    case 'legacy_payment':
      return t('finance.balance.entryLegacyPayTitle', { id: entry.ref_id })
    case 'withdraw_request':
      return t('finance.balance.entryWithdrawReqTitle', { id: entry.ref_id })
    case 'withdraw_rejected':
      return t('finance.balance.entryWithdrawRejTitle', { id: entry.ref_id })
    case 'withdraw_cancelled':
      return t('finance.balance.entryWithdrawCanTitle', { id: entry.ref_id })
    case 'transfer_in':
      return entry.counterparty
        ? t('finance.balance.entryTransferInTitle', { cp: entry.counterparty })
        : t('finance.balance.entryTransferInFallback')
    case 'transfer_out':
      return entry.counterparty
        ? t('finance.balance.entryTransferOutTitle', { cp: entry.counterparty })
        : t('finance.balance.entryTransferOutFallback')
    case 'adjustment':
      return t('finance.balance.entryAdjustmentTitle')
    default:
      return entry.title
  }
}

function formatEntrySubtitle(entry: SupplierBalanceLedgerEntry): string {
  switch (entry.subtype) {
    case 'statement_confirmed':
      return t('finance.balance.entryStatementSub', {
        total: formatFinanceUSD(entry.ref_total ?? 0),
        preBooked: formatFinanceUSD(entry.ref_pre_booked ?? 0)
      })
    case 'withdraw_request':
      return entry.ref_status
        ? t('finance.balance.statusNow', { status: t('finance.withdrawals.status.' + entry.ref_status) })
        : ''
    case 'withdraw_cancelled':
      return t('finance.balance.entryWithdrawCanSub')
    default:
      return entry.subtitle || ''
  }
}

function onDateChange() {
  if (!invalidRange.value) void loadLedger(1)
}

function resetFilters() {
  typeFilter.value = ''
  startDate.value = ''
  endDate.value = ''
  void loadLedger(1)
}

async function loadLedger(nextPage = 1) {
  if (invalidRange.value) return
  loading.value = true
  page.value = nextPage
  try {
    ledger.value = await supplierFinanceAPI.ledger({
      type: typeFilter.value || undefined,
      start_date: startDate.value || undefined,
      end_date: endDate.value || undefined,
      page: nextPage,
      page_size: pageSize
    })
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

async function loadAll() {
  loading.value = true
  failed.value = false
  try {
    const [ov, res] = await Promise.all([
      supplierFinanceAPI.overview(),
      supplierFinanceAPI.ledger({
        type: typeFilter.value || undefined,
        start_date: startDate.value || undefined,
        end_date: endDate.value || undefined,
        page: page.value,
        page_size: pageSize
      })
    ])
    overview.value = ov
    ledger.value = res
    loaded.value = true
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadAll()
})
</script>

<style scoped>
.finance-card {
  border: 1px solid var(--line);
  border-radius: 14px;
  background: var(--panel);
  box-shadow: var(--elevation);
  overflow: hidden;
}
.finance-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 20px;
  border-bottom: 1px solid var(--line);
}
.finance-card-head h2 {
  font-size: 15px;
  font-weight: 600;
  line-height: 22px;
}
.finance-card-body {
  padding: 16px 20px;
}
.finance-stat-card {
  border: 1px solid var(--line);
  border-radius: 14px;
  background: var(--panel);
  box-shadow: var(--elevation);
  padding: 16px 20px;
}
.finance-stat-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.finance-stat-title {
  font-size: 14px;
  color: var(--muted);
}
.finance-stat-value {
  margin-top: 8px;
  font-size: 28px;
  font-weight: 600;
  line-height: 36px;
  letter-spacing: -0.02em;
}
.finance-stat-foot {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px solid var(--line);
  font-size: 12px;
  color: var(--muted);
}
.finance-link {
  font-size: 13px;
  font-weight: 500;
  color: var(--primary-600, #2563eb);
}
.finance-link:hover {
  text-decoration: underline;
}
:global(.dark) .finance-link {
  color: #60a5fa;
}
.ledger-summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px 18px;
  padding: 10px 14px;
  border-radius: 10px;
  background: var(--soft);
  font-size: 13px;
}
.ledger-summary-range {
  color: var(--muted);
}
.ledger-summary-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--muted);
}
.ledger-summary-item b {
  color: var(--ink);
  font-weight: 600;
}
.finance-table {
  border-collapse: collapse;
}
.finance-table th,
.finance-table td {
  padding: 11px 12px;
  border-bottom: 1px solid var(--line);
  vertical-align: middle;
}
.finance-table th {
  font-size: 12px;
  font-weight: 500;
  color: var(--muted);
  background: var(--soft);
  white-space: nowrap;
}
.finance-table tbody tr:last-child td {
  border-bottom: none;
}
.finance-table tbody tr:hover td {
  background: color-mix(in srgb, var(--soft) 55%, transparent);
}
.finance-tag {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 2px 9px;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
}
.finance-tag.green {
  color: #047857;
  background: #10b9811a;
}
.finance-tag.orange {
  color: #c2410c;
  background: #f973161a;
}
.finance-tag.gold {
  color: #a16207;
  background: #eab3081a;
}
.finance-tag.muted {
  color: var(--muted);
  background: var(--soft);
}
:global(.dark) .finance-tag.green {
  color: #6ee7b7;
}
:global(.dark) .finance-tag.orange {
  color: #fdba74;
}
:global(.dark) .finance-tag.gold {
  color: #fde047;
}
@media (max-width: 767px) {
  .finance-card-head,
  .finance-card-body {
    padding: 14px;
  }
  .finance-stat-value {
    font-size: 22px;
  }
}
</style>
