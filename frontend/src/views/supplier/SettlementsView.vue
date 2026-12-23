<template>
  <AppLayout>
    <div class="workspace-report statements space-y-5">
      <div class="print-only">
        <p>{{ app.siteName }} · {{ t('finance.statements.title') }} · {{ accountLabel(auth.user) }}</p>
        <div class="watermark" aria-hidden="true">{{ accountLabel(auth.user) }} · {{ t('bills.printLabel') }}</div>
      </div>

      <div class="workspace-heading">
        <div>
          <h1>{{ t('finance.statements.title') }}</h1>
          <p class="mt-1">{{ t('finance.statements.subtitle') }}</p>
        </div>
        <div class="workspace-tools no-print">
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            :disabled="!statements.length || loading || failed"
            @click="print"
          >
            <Printer />{{ t('finance.statements.print') }}
          </button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="loadAll">
            <RefreshCw :class="{ 'animate-spin': loading }" />{{ t('finance.refresh') }}
          </button>
        </div>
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
        <!-- Real-time Settlement Card -->
        <section class="finance-card">
          <header class="finance-card-head">
            <h2>{{ t('finance.statements.realtimeTitle') }}</h2>
            <span v-if="overview" class="workspace-caption tabular-nums">
              {{ t('finance.statements.lastUpdated', { time: formatShortDateTime(overview.updated_at) }) }}
            </span>
          </header>
          <div class="finance-card-body space-y-3">
            <p class="finance-lead">{{ t('finance.statements.realtimeLead') }}</p>
            <div class="overflow-x-auto">
              <table class="finance-table w-full min-w-[640px] text-sm tabular-nums">
                <thead>
                  <tr>
                    <th class="text-left">{{ t('finance.statements.colDate') }}</th>
                    <th class="text-right">{{ t('finance.statements.colCost') }}</th>
                    <th class="text-right">{{ t('finance.statements.colAccrued') }}</th>
                    <th class="text-left">{{ t('finance.statements.colStatus') }}</th>
                    <th class="text-left no-print">{{ t('finance.statements.colAction') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-if="!overview?.realtime_days.length">
                    <td colspan="5" class="py-8 text-center text-sm text-gray-500 dark:text-dark-400">
                      {{ t('finance.statements.realtimeEmpty') }}
                    </td>
                  </tr>
                  <tr v-for="day in overview?.realtime_days" :key="day.date">
                    <td class="font-medium">{{ day.date }}</td>
                    <td class="text-right">{{ formatFinanceUSD(day.official_cost) }}</td>
                    <td class="text-right font-semibold">{{ formatFinanceUSD(day.accrued_amount) }}</td>
                    <td>
                      <span class="finance-tag" :class="day.status === 'draft_pending' ? 'amber' : 'green'">
                        {{ t(day.status === 'draft_pending' ? 'finance.statements.statusDraftPending' : 'finance.statements.statusAccrued') }}
                      </span>
                    </td>
                    <td class="no-print">
                      <button
                        type="button"
                        class="finance-link-btn"
                        @click="openRealtimeAccounts(day.date)"
                      >
                        {{ t('finance.statements.accountDetails') }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </section>

        <!-- Withdrawable Balance Stat Card + Formula -->
        <section class="space-y-3">
          <div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
            <div class="finance-stat-card">
              <div class="finance-stat-head">
                <span class="finance-stat-title">{{ t('finance.withdrawableBalance') }}</span>
                <div class="no-print flex items-center gap-3">
                  <RouterLink to="/supplier/balance" class="finance-link">
                    {{ t('finance.viewBalanceDetails') }}
                  </RouterLink>
                  <RouterLink to="/supplier/withdrawals" class="finance-link">
                    {{ t('finance.goWithdraw') }}
                  </RouterLink>
                </div>
              </div>
              <div class="finance-stat-value tabular-nums">
                {{ formatFinanceUSD(overview?.withdrawable_balance ?? 0) }}
              </div>
              <div class="finance-stat-foot">
                {{ (overview?.withdrawable_balance ?? 0) > 0 ? t('finance.flooredToCent') : t('finance.noWithdrawableBalance') }}
              </div>
            </div>
          </div>
          <div class="space-y-2">
            <p class="finance-formula">{{ t('finance.statements.formulaLine1') }}</p>
            <p class="finance-formula">{{ t('finance.statements.formulaLine2') }}</p>
          </div>
        </section>

        <!-- Settlement Statements History Card -->
        <section class="finance-card">
          <header class="finance-card-head">
            <h2>{{ t('finance.statements.listTitle') }}</h2>
            <span class="workspace-caption tabular-nums">
              {{ t('finance.statements.totalRecords', { total }) }}
            </span>
          </header>
          <div class="finance-card-body space-y-4">
            <div class="overflow-x-auto">
              <table class="finance-table w-full min-w-[920px] text-sm tabular-nums">
                <thead>
                  <tr>
                    <th class="text-left">{{ t('finance.statements.colId') }}</th>
                    <th class="text-left">{{ t('finance.statements.colCreatedAt') }}</th>
                    <th class="text-left">{{ t('finance.statements.colPeriod') }}</th>
                    <th class="text-right">{{ t('finance.statements.colCost') }}</th>
                    <th class="text-right">{{ t('finance.statements.colEarned') }}</th>
                    <th class="text-right">{{ t('finance.statements.colAdjustment') }}</th>
                    <th class="text-right">{{ t('finance.statements.colSettledAmount') }}</th>
                    <th class="text-left">{{ t('finance.statements.colStatus') }}</th>
                    <th class="text-left no-print">{{ t('finance.statements.colAction') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-if="!statements.length">
                    <td colspan="9" class="py-10 text-center text-sm text-gray-500 dark:text-dark-400">
                      {{ t('finance.statements.empty') }}
                    </td>
                  </tr>
                  <tr v-for="st in statements" :key="st.id">
                    <td class="font-medium">#{{ st.id }}</td>
                    <td>{{ formatShortDateTime(st.created_at) }}</td>
                    <td>{{ formatStatementPeriod(st.period_start, st.period_end) }}</td>
                    <td class="text-right">{{ formatFinanceUSD(st.official_amount ?? st.usage_amount) }}</td>
                    <td class="text-right">{{ formatFinanceUSD(st.usage_amount) }}</td>
                    <td class="text-right">
                      <template v-if="Math.abs(st.adjustment_amount) >= 0.00005">
                        <span
                          :class="st.adjustment_amount > 0 ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'"
                          :title="st.adjustment_reason || undefined"
                        >
                          {{ formatSignedFinanceUSD(st.adjustment_amount) }}
                        </span>
                        <div v-if="st.adjustment_reason" class="workspace-caption max-w-[160px] truncate" :title="st.adjustment_reason">
                          {{ st.adjustment_reason }}
                        </div>
                      </template>
                      <span v-else class="workspace-caption">—</span>
                    </td>
                    <td class="text-right font-semibold">{{ formatFinanceUSD(st.payable_amount) }}</td>
                    <td>
                      <span class="finance-tag green">
                        {{ t(st.status === 'paid' ? 'finance.statements.statusPaid' : 'finance.statements.statusConfirmed') }}
                      </span>
                    </td>
                    <td class="no-print">
                      <button
                        type="button"
                        class="finance-link-btn"
                        @click="openStatementAccounts(st)"
                      >
                        {{ t('finance.statements.accountDetails') }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>

            <Pagination
              v-if="total > pageSize"
              class="no-print"
              :page="page"
              :total="total"
              :page-size="pageSize"
              :show-page-size-selector="false"
              @update:page="loadPage"
            />
          </div>
        </section>
      </template>

      <FinanceAccountsModal
        v-if="accountModal.show"
        :show="true"
        :date="accountModal.date"
        :statement-id="accountModal.statementId"
        :statement-period="accountModal.statementPeriod"
        @close="accountModal.show = false"
      />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Printer, RefreshCw } from '@lucide/vue'
import { useAppStore, useAuthStore } from '@/stores'
import { accountLabel } from '@/utils/loginName'
import { supplierAPI, type SupplierSettlementStatement } from '@/api/supplier'
import {
  formatFinanceUSD,
  formatShortDateTime,
  formatSignedFinanceUSD,
  formatStatementPeriod,
  supplierFinanceAPI,
  type SupplierFinanceOverview
} from '@/api/supplierFinance'
import AppLayout from '@/components/layout/AppLayout.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import FinanceAccountsModal from './components/FinanceAccountsModal.vue'

const { t } = useI18n()
const app = useAppStore()
const auth = useAuthStore()

const loading = ref(true)
const loaded = ref(false)
const failed = ref(false)
const overview = ref<SupplierFinanceOverview | null>(null)
const statements = ref<SupplierSettlementStatement[]>([])
const page = ref(1)
const pageSize = 20
const total = ref(0)

const accountModal = ref<{
  show: boolean
  date?: string
  statementId?: number
  statementPeriod?: string
}>({ show: false })

function openRealtimeAccounts(date: string) {
  accountModal.value = { show: true, date }
}

function openStatementAccounts(st: SupplierSettlementStatement) {
  accountModal.value = {
    show: true,
    statementId: st.id,
    statementPeriod: formatStatementPeriod(st.period_start, st.period_end)
  }
}

function print() {
  if (statements.value.length && !loading.value && !failed.value) window.print()
}

async function loadPage(nextPage = 1) {
  loading.value = true
  failed.value = false
  page.value = nextPage
  try {
    const res = await supplierAPI.listSettlementStatements(nextPage, pageSize)
    statements.value = res.items.filter(item => item.status === 'confirmed' || item.status === 'paid')
    total.value = res.total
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
      supplierAPI.listSettlementStatements(page.value, pageSize)
    ])
    overview.value = ov
    statements.value = res.items.filter(item => item.status === 'confirmed' || item.status === 'paid')
    total.value = res.total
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
.finance-lead {
  font-size: 13px;
  line-height: 1.7;
  color: var(--muted);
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
.finance-formula {
  font-size: 13px;
  line-height: 1.75;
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
.finance-link-btn {
  font-size: 13px;
  font-weight: 500;
  color: var(--primary-600, #2563eb);
  padding: 2px 6px;
  border-radius: 6px;
  transition: background 0.15s;
}
.finance-link-btn:hover {
  background: var(--soft);
}
:global(.dark) .finance-link,
:global(.dark) .finance-link-btn {
  color: #60a5fa;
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
.finance-tag.amber {
  color: #b45309;
  background: #f59e0b1a;
}
:global(.dark) .finance-tag.green {
  color: #6ee7b7;
}
:global(.dark) .finance-tag.amber {
  color: #fcd34d;
}
.print-only {
  display: none;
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
@media print {
  .print-only {
    display: block;
    font-size: 12px;
  }
  .watermark {
    position: fixed;
    top: 40%;
    left: 0;
    right: 0;
    text-align: center;
    transform: rotate(-25deg);
    font-size: 28px;
    color: #0002;
    pointer-events: none;
    z-index: 1;
  }
  .no-print,
  :global(.workspace:has(.statements) .sidebar),
  :global(.workspace:has(.statements) .workspace-topbar) {
    display: none !important;
  }
  :global(.workspace:has(.statements) .workspace-frame),
  :global(.workspace:has(.statements) .workspace-body) {
    margin: 0;
    padding: 0;
    box-shadow: none;
    color: #000;
    background: #fff;
  }
}
</style>
