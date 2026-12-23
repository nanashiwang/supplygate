<template>
  <AppLayout>
    <div class="workspace-report space-y-6">
      <div class="workspace-heading">
        <div>
          <h1>月度对账</h1>
          <p class="mt-1">按供给用户和自然月核对跑量、审核提现申请与办理余额划转。</p>
        </div>
        <RouterLink :to="reportLink(selected?.user_id, month)" class="btn btn-secondary btn-sm"><ChartColumn />核对跑量</RouterLink>
      </div>

      <div class="segment-group" role="tablist" aria-label="财务管理模块">
        <button type="button" role="tab" :aria-selected="activeTab === 'statements'" :aria-pressed="activeTab === 'statements'" @click="activeTab = 'statements'">
          结算单管理
        </button>
        <button type="button" role="tab" :aria-selected="activeTab === 'withdrawals'" :aria-pressed="activeTab === 'withdrawals'" @click="activeTab = 'withdrawals'">
          提现审核
          <span v-if="pendingWithdrawals > 0" class="tab-badge">{{ pendingWithdrawals }}</span>
        </button>
        <button type="button" role="tab" :aria-selected="activeTab === 'transfers'" :aria-pressed="activeTab === 'transfers'" @click="activeTab = 'transfers'">
          余额划转
        </button>
      </div>

      <AdminWithdrawalsPanel v-if="activeTab === 'withdrawals'" @update:pending="pendingWithdrawals = $event" />
      <AdminBalanceTransfersPanel v-else-if="activeTab === 'transfers'" />
      <template v-else>
      <div class="workspace-panel spectrum space-y-3">
        <div class="workspace-tools">
          <button class="btn btn-secondary select-provider" :disabled="resolving" @click="pick = true">
            <UserRound />
            <span v-if="selected" class="truncate">{{ providerName(selected) }} · #{{ selected.user_id }}</span>
            <span v-else-if="invalidProvider">请重新选择用户</span>
            <span v-else>{{ resolving ? '正在读取用户…' : '全部供给用户' }}</span>
            <ChevronDown />
          </button>
          <input v-model="month" class="input month" type="month" aria-label="结算月份" :max="today.slice(0, 7)" />
          <button class="workspace-tool" @click="reset"><RotateCcw />重置</button>
          <button class="btn btn-primary ml-auto" :disabled="!canGenerate" @click="open('generate')">
            <FilePlus2 />生成草稿
          </button>
        </div>
        <p v-if="invalidProvider" class="text-sm text-red-600" role="alert">无法确认对应的供给用户，请重新选择后再生成草稿。</p>
        <p v-else class="workspace-caption">
          <span v-if="selected">用户 #{{ selected.user_id }} · 供给方 #{{ selected.supplier_id }} · </span>
          {{ month || '全部月份' }}。选择一位用户和一个月份即可生成草稿，确认前请核对用量与调整金额。
        </p>
      </div>
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="segment-group" role="group" aria-label="账单状态">
          <button v-for="key in statuses" :key="key" :aria-pressed="key === status" @click="status = key">{{ key ? labels[key] : '全部' }}</button>
        </div>
        <span class="workspace-caption">共 {{ total }} 张账单 · 以下为本页小计（USD）</span>
      </div>
      <div v-if="failed" class="workspace-panel workspace-tools" role="alert">
        加载账单失败 <button class="btn btn-secondary" @click="load()">重试</button>
      </div>
      <div v-else-if="loading || resolving" class="flex justify-center py-10"><LoadingSpinner /></div>
      <template v-else-if="!invalidProvider">
        <div class="workspace-grid three">
          <MetricCard v-for="key in totals" :key="key" compact :label="labels[key]"
            :value="exactUSD(summary[key].amount)" :hint="summary[key].count + ' 张账单'" />
        </div>
        <div class="statements">
          <div v-if="!items.length" class="empty">
            <ReceiptText :size="24" />
            <strong>当前筛选下还没有账单</strong>
            <span class="workspace-description">{{ canGenerate ? '核对跑量后，可为所选用户生成当月草稿。' : '请选择用户和月份生成草稿，或调整筛选条件。' }}</span>
            <button v-if="!selected" class="btn btn-secondary btn-sm" @click="pick = true">选择供给用户 <ArrowRight /></button>
          </div>
          <article v-for="item in items" :key="item.id" class="statement">
            <header>
              <span class="status" :class="item.status">{{ labels[item.status] }}</span>
              <strong>{{ item.period_start.slice(0, 7) }}</strong>
              <span v-if="item.received_at" class="workspace-caption">用户已确认到账</span>
              <span v-else-if="item.status === 'confirmed' && item.payout_requested_at" class="workspace-caption">用户已申请收款</span>
              <span class="workspace-caption">#{{ item.id }}</span>
              <button type="button" class="workspace-tool ml-auto" @click="openAccounts(item)">账号明细</button>
              <RouterLink class="workspace-tool" :to="reportLink(item.supplier?.user_id, item.period_start.slice(0, 7))">核对跑量 <ArrowUpRight /></RouterLink>
            </header>
            <div class="row">
              <div class="min-w-0">
                <strong class="block truncate">{{ item.supplier?.company_name || '供给方 #' + item.supplier_id }}</strong>
                <span class="workspace-caption block truncate">{{ item.supplier?.user?.login_name || item.supplier?.user?.email || item.supplier?.contact_email }}</span>
              </div>
              <div>
                <span class="workspace-caption">请求 / Tokens</span>
                <div>{{ formatCount(item.request_count) }} / {{ compact(item.total_tokens) }}</div>
              </div>
              <div>
                <span class="workspace-caption">跑量金额</span>
                <div>{{ exactUSD(item.usage_amount) }}</div>
              </div>
              <div>
                <span class="workspace-caption">应付金额</span>
                <div class="font-semibold">{{ exactUSD(item.payable_amount) }}</div>
              </div>
              <div v-if="item.payment" class="actual">
                <span class="workspace-caption">已付 {{ reportTime(item.payment.paid_at, timeZone) }}</span>
                <div class="font-semibold">{{ exactUSD(item.payment.paid_amount) }}</div>
              </div>
              <div v-else class="workspace-tools justify-end">
                <button v-if="item.status === 'draft'" class="btn btn-sm btn-primary" @click="open('confirm', item)">确认账单</button>
                <button v-if="item.status === 'confirmed'" class="btn btn-sm btn-primary" @click="open('pay', item)">登记付款</button>
                <button v-if="item.status === 'draft' || item.status === 'confirmed'" class="btn btn-sm btn-secondary" @click="open('void', item)">作废</button>
              </div>
            </div>
            <div v-if="item.adjustment_amount || item.adjustment_reason" class="workspace-caption mt-2 break-words">
              调整 {{ exactUSD(item.adjustment_amount) }} · {{ item.adjustment_reason || '未填写原因' }}
            </div>
            <div v-if="item.payment?.payment_reference || item.payment?.payment_note" class="workspace-caption mt-2 break-all">
              付款记录 · {{ item.payment.payment_reference }} {{ item.payment.payment_note }}
            </div>
          </article>
        </div>
        <Pagination v-if="total > size" :page="page" :total="total" :page-size="size" :show-page-size-selector="false" @update:page="load" />
      </template>
      </template>
    </div>

    <FinanceAccountsModal
      v-if="accountsModal.show"
      :show="true"
      :statement-id="accountsModal.statementId"
      :statement-period="accountsModal.period"
      admin
      @close="accountsModal.show = false"
    />
    <ProviderPicker v-if="pick" @pick="choose" @close="pick = false" />
    <StatementAction v-if="action" :action="action" :statement="target" :provider="selected"
      :month="target?.period_start.slice(0, 7) || month" :current-month="today.slice(0, 7)" @close="action = undefined" @done="done" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowRight, ArrowUpRight, ChartColumn, ChevronDown, FilePlus2, ReceiptText, RotateCcw, UserRound } from '@lucide/vue'
import MetricCard from '@/components/workspace/MetricCard.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import ProviderPicker from '@/components/admin/supply/ProviderPicker.vue'
import StatementAction from '@/components/admin/supply/StatementAction.vue'
import AdminWithdrawalsPanel from '@/components/admin/supply/AdminWithdrawalsPanel.vue'
import AdminBalanceTransfersPanel from '@/components/admin/supply/AdminBalanceTransfersPanel.vue'
import FinanceAccountsModal from '@/views/supplier/components/FinanceAccountsModal.vue'
import { formatStatementPeriod, supplierFinanceAPI } from '@/api/supplierFinance'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import { suppliersAPI, type SupplyProvider } from '@/api/admin/suppliers'
import type { SupplierSettlementStatement, SupplierSettlementStatus } from '@/api/supplier'
import { useAppStore } from '@/stores'
import { compact, formatCount, offsetDay } from '@/utils/supplierReport'
import { exactUSD, providerName, reportTime } from '@/utils/supplyOperations'

type Action = 'generate' | 'confirm' | 'pay' | 'void'
type Status = SupplierSettlementStatus | ''
const app = useAppStore()
const route = useRoute()
const totals = ['draft', 'confirmed', 'paid'] as const
const statuses: Status[] = ['', ...totals, 'voided']
const labels = { draft: '待确认', confirmed: '待付款', paid: '已付款', voided: '已作废' }
const month = ref(/^\d{4}-(0[1-9]|1[0-2])$/.test(String(route.query.period_month)) ? String(route.query.period_month) : '')
const status = ref<Status>(statuses.find(s => s === route.query.status) || '')
const activeTab = ref<'statements' | 'withdrawals' | 'transfers'>(
  route.query.tab === 'withdrawals' || route.query.tab === 'transfers' ? route.query.tab : 'statements'
)
const pendingWithdrawals = ref(0)
const accountsModal = ref<{ show: boolean; statementId?: number; period?: string }>({ show: false })
function openAccounts(item: SupplierSettlementStatement) {
  accountsModal.value = {
    show: true,
    statementId: item.id,
    period: formatStatementPeriod(item.period_start, item.period_end)
  }
}
const selected = ref<SupplyProvider>()
const resolving = ref(true)
const invalidProvider = ref(false)
const pick = ref(false)
const timeZone = ref('Asia/Shanghai')
const today = ref(new Intl.DateTimeFormat('sv-SE', { timeZone: timeZone.value }).format(new Date()))
const items = ref<SupplierSettlementStatement[]>([])
const total = ref(0)
const page = ref(1)
const size = 15
const loading = ref(false)
const failed = ref(false)
const action = ref<Action>()
const target = ref<SupplierSettlementStatement>()
let sequence = 0
let statusToast = ''

const summary = computed(() => {
  const sums = { draft: { count: 0, amount: 0 }, confirmed: { count: 0, amount: 0 }, paid: { count: 0, amount: 0 } }
  for (const item of items.value) {
    if (item.status === 'voided') continue
    sums[item.status].count++
    sums[item.status].amount += item.status === 'paid' ? item.payment?.paid_amount ?? 0 : item.payable_amount
  }
  return sums
})
const canGenerate = computed(() => Boolean(selected.value && month.value && month.value <= today.value.slice(0, 7) &&
  !invalidProvider.value && !resolving.value && !loading.value && !failed.value &&
  !items.value.some(i => i.status === 'confirmed' || i.status === 'paid')))

function reportLink(userID?: number, period?: string) {
  const query: Record<string, string | number> = {}
  if (userID) query.user_id = userID
  if (period && period <= today.value.slice(0, 7)) {
    query.start_date = period + '-01'
    const next = new Date(query.start_date + 'T00:00:00Z')
    next.setUTCMonth(next.getUTCMonth() + 1)
    const last = offsetDay(next.toISOString().slice(0, 10), -1)
    query.end_date = last < today.value ? last : today.value
  }
  return { path: '/admin/provider-usage', query }
}
async function load(next = 1) {
  if (resolving.value || invalidProvider.value) return
  const id = ++sequence
  loading.value = true
  failed.value = false
  page.value = next
  try {
    const result = await suppliersAPI.listSettlementStatements({
      page: next, page_size: size, status: status.value, supplier_id: selected.value?.supplier_id, period_month: month.value
    })
    if (sequence !== id) return
    items.value = result.items
    total.value = result.total
  } catch {
    if (sequence === id) failed.value = true
  } finally {
    if (sequence === id) loading.value = false
  }
}
function choose(row: SupplyProvider) {
  selected.value = row
  invalidProvider.value = false
  pick.value = false
  if (!month.value) month.value = today.value.slice(0, 7)
}
function reset() {
  if (resolving.value) return
  invalidProvider.value = false
  selected.value = undefined
  month.value = ''
  status.value = ''
}
function open(kind: Action, bill?: SupplierSettlementStatement) {
  target.value = bill
  action.value = kind
}
function done() {
  const kind = action.value
  if (!kind) return
  action.value = undefined
  if (statusToast) app.hideToast(statusToast)
  statusToast = app.showSuccess(({ generate: '草稿已更新', confirm: '账单已确认', pay: '付款已登记', void: '账单已作废' })[kind])
  if (kind === 'generate' && status.value) status.value = ''
  else void load()
}

watch([status, month, selected, invalidProvider, resolving], () => load())
onMounted(async () => {
  const userID = Number(route.query.user_id)
  const supplierID = Number(route.query.supplier_id)
  const requested = route.query.user_id != null || route.query.supplier_id != null
  try {
    const result = await suppliersAPI.report({ preset: 'today', page_size: 1, user_id: userID > 0 ? userID : undefined })
    today.value = result.end_date
    timeZone.value = result.timezone
    if (requested) {
      const provider = result.items[0]
      if (provider && provider.user_id === userID && provider.supplier_id === supplierID) selected.value = provider
      else invalidProvider.value = true
    }
  } catch {
    invalidProvider.value = requested
  } finally {
    resolving.value = false
  }
  supplierFinanceAPI.adminListWithdrawals({ page: 1, page_size: 1, status: 'pending' })
    .then(res => { pendingWithdrawals.value = res.pending_count ?? res.total ?? 0 })
    .catch(() => {})
})
</script>

<style scoped>
.select-provider { max-width: 100%; }
.tab-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  margin-left: 6px;
  border-radius: 9999px;
  font-size: 11px;
  font-weight: 600;
  color: #fff;
  background: #ef4444;
}
.month { width: 170px; min-width: 0; }
.statements { display: grid; gap: 12px; font-variant-numeric: tabular-nums; font-size: 14px; }
.statement, .empty { border: 1px solid var(--line); border-radius: 14px; padding: 16px 20px; }
.statement header { display: flex; align-items: center; gap: 9px; border-bottom: 1px solid var(--line); padding-bottom: 10px; margin-bottom: 14px; }
.status { background: var(--soft); border-radius: 99px; padding: 4px 9px; font-size: 12px; }
.status.confirmed { color: #b15e09; background: #f59e0b17; }
.status.paid { color: #048757; background: #10b98117; }
:global(.dark) .status.confirmed { color: #ffc473; }
:global(.dark) .status.paid { color: #78e4c4; }
.row { display: grid; grid-template-columns: minmax(0,1.2fr) 1fr 1fr 1fr auto; align-items: center; gap: 14px; overflow-wrap: anywhere; }
.actual { text-align: right; }
.empty { padding: 44px 14px; display: grid; gap: 10px; justify-items: center; text-align: center; }
@media(max-width: 1200px) {
  .row { grid-template-columns: repeat(2, minmax(0,1fr)); }
  .row > :last-child { grid-column: 1/-1; }
}
@media(max-width: 640px) {
  .statement { padding: 14px; }
  .statement header { gap: 5px; flex-wrap: wrap; }
  .segment-group button { padding-inline: 9px; font-size: 13px; }
  .select-provider { width: 100%; justify-content: space-between; }
}
</style>
