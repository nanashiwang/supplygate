<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="segment-group" role="group" aria-label="提现状态">
        <button
          v-for="item in statuses"
          :key="item.value"
          type="button"
          :aria-pressed="status === item.value"
          @click="selectStatus(item.value)"
        >
          {{ item.label }}
        </button>
      </div>
      <div class="workspace-tools">
        <span class="workspace-caption">共 {{ total }} 笔提现</span>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load(page)">
          <RefreshCw :class="{ 'animate-spin': loading }" />刷新
        </button>
      </div>
    </div>

    <div v-if="failed" class="workspace-panel workspace-tools" role="alert">
      加载提现列表失败
      <button type="button" class="btn btn-secondary btn-sm" @click="load(page)">重试</button>
    </div>
    <div v-else-if="loading" class="flex justify-center py-10">
      <LoadingSpinner />
    </div>
    <div v-else-if="!items.length" class="empty-box">
      <ArrowLeftRight :size="24" />
      <strong>当前筛选下还没有提现申请</strong>
      <span class="workspace-description">用户在「财务 → 提现」提交申请后会出现在这里。</span>
    </div>
    <template v-else>
      <div class="overflow-x-auto rounded-[14px] border border-[var(--line)] bg-[var(--panel)]">
        <table class="admin-fin-table w-full min-w-[920px] text-sm tabular-nums">
          <thead>
            <tr>
              <th class="text-left">编号 / 用户</th>
              <th class="text-right">提现金额</th>
              <th class="text-left">收款信息</th>
              <th class="text-left">状态</th>
              <th class="text-left">转账凭证 / 驳回原因</th>
              <th class="text-left">时间</th>
              <th class="text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in items" :key="item.id">
              <td>
                <div class="font-medium">
                  #{{ item.id }} · {{ supplierDisplay(item) }}
                </div>
                <div class="workspace-caption">供给方 #{{ item.supplier_id }}</div>
              </td>
              <td class="text-right font-semibold">{{ formatFinanceUSD(item.amount) }}</td>
              <td class="max-w-[260px] break-all">
                <div class="font-medium">{{ methodText(item.payee_method) }}</div>
                <div class="flex items-center gap-1.5 font-mono text-xs">
                  <span class="break-all">{{ item.payee_account }}</span>
                  <button
                    type="button"
                    class="workspace-tool h-6 px-1.5"
                    title="复制收款地址"
                    @click="copyText(item.payee_account)"
                  >
                    <Copy :size="12" />
                  </button>
                </div>
                <div v-if="item.payee_nickname" class="workspace-caption">昵称：{{ item.payee_nickname }}</div>
              </td>
              <td>
                <span class="status-pill" :class="item.status">{{ statusText(item.status) }}</span>
              </td>
              <td class="max-w-[220px] break-all">
                <span v-if="item.status === 'rejected' && item.reject_reason" class="text-rose-600 dark:text-rose-400">
                  {{ item.reject_reason }}
                </span>
                <template v-else-if="item.transfer_proof">
                  <div>{{ item.transfer_proof }}</div>
                  <div v-if="item.admin_note" class="workspace-caption">{{ item.admin_note }}</div>
                </template>
                <span v-else class="workspace-caption">—</span>
              </td>
              <td>
                <div>{{ formatShortDateTime(item.created_at) }}</div>
                <div v-if="item.paid_at" class="workspace-caption">到账 {{ formatShortDateTime(item.paid_at) }}</div>
                <div v-else-if="item.cancelled_at" class="workspace-caption">撤销 {{ formatShortDateTime(item.cancelled_at) }}</div>
                <div v-else-if="item.status === 'rejected' && item.reviewed_at" class="workspace-caption">
                  驳回 {{ formatShortDateTime(item.reviewed_at) }}
                </div>
              </td>
              <td class="text-right">
                <div v-if="item.status === 'pending'" class="inline-flex items-center gap-2">
                  <button type="button" class="btn btn-primary btn-sm" @click="openPay(item)">确认打款</button>
                  <button type="button" class="btn btn-secondary btn-sm" @click="openReject(item)">驳回</button>
                </div>
                <span v-else class="workspace-caption">—</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <Pagination
        v-if="total > pageSize"
        :page="page"
        :total="total"
        :page-size="pageSize"
        :show-page-size-selector="false"
        @update:page="load"
      />
    </template>

    <!-- Mark Paid Modal -->
    <BaseDialog v-if="payTarget" :show="true" title="登记线下打款" width="narrow" @close="closePay">
      <form id="admin-withdrawal-pay-form" class="space-y-4 text-sm" @submit.prevent="submitPay">
        <div class="space-y-1 rounded-lg bg-[var(--soft)] p-3">
          <div class="flex items-center justify-between gap-2">
            <span>提现 #{{ payTarget.id }} · {{ supplierDisplay(payTarget) }}</span>
            <strong class="text-base tabular-nums">{{ formatFinanceUSD(payTarget.amount) }}</strong>
          </div>
          <div class="workspace-caption break-all">
            {{ methodText(payTarget.payee_method) }} · {{ payTarget.payee_account }}
            <span v-if="payTarget.payee_nickname">（昵称 {{ payTarget.payee_nickname }}）</span>
          </div>
        </div>
        <label class="block">
          <span class="mb-1 block font-medium">转账凭证 / 交易哈希</span>
          <input v-model.trim="payForm.proof" class="input" maxlength="256" required placeholder="填写 TxID、转账单号或收款回执" />
        </label>
        <label class="block">
          <span class="mb-1 block font-medium">到账时间</span>
          <input v-model="payForm.paidTime" type="datetime-local" class="input" required />
        </label>
        <label class="block">
          <span class="mb-1 block font-medium">备注（选填）</span>
          <textarea v-model.trim="payForm.note" class="input" rows="2" maxlength="500" />
        </label>
        <p class="workspace-caption">请确认已完成线下转账后再登记，系统本身不会发起转账。</p>
        <p v-if="actionError" role="alert" class="text-xs text-rose-600 dark:text-rose-400">{{ actionError }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="closePay">取消</button>
        <button type="submit" form="admin-withdrawal-pay-form" class="btn btn-primary" :disabled="saving">
          {{ saving ? '提交中…' : '确认已打款' }}
        </button>
      </template>
    </BaseDialog>

    <!-- Reject Modal -->
    <BaseDialog v-if="rejectTarget" :show="true" title="驳回提现申请" width="narrow" @close="closeReject">
      <form id="admin-withdrawal-reject-form" class="space-y-4 text-sm" @submit.prevent="submitReject">
        <div class="rounded-lg bg-[var(--soft)] p-3">
          提现 #{{ rejectTarget.id }} · {{ supplierDisplay(rejectTarget) }} ·
          <strong class="tabular-nums">{{ formatFinanceUSD(rejectTarget.amount) }}</strong>
        </div>
        <label class="block">
          <span class="mb-1 block font-medium">驳回原因</span>
          <textarea
            v-model.trim="rejectReason"
            class="input"
            rows="3"
            maxlength="500"
            required
            placeholder="请写明驳回原因，该原因会展示在用户提现记录中"
          />
        </label>
        <p class="workspace-caption">驳回后金额将自动退回用户的可提现余额，且不占用当日提现次数。</p>
        <p v-if="actionError" role="alert" class="text-xs text-rose-600 dark:text-rose-400">{{ actionError }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="closeReject">取消</button>
        <button type="submit" form="admin-withdrawal-reject-form" class="btn btn-primary" :disabled="saving">
          {{ saving ? '处理中…' : '确认驳回' }}
        </button>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ArrowLeftRight, Copy, RefreshCw } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import { useAppStore } from '@/stores'
import {
  formatFinanceUSD,
  formatShortDateTime,
  supplierFinanceAPI,
  type PayeeMethod,
  type SupplierWithdrawal,
  type WithdrawalStatus
} from '@/api/supplierFinance'

const emit = defineEmits<{ 'update:pending': [count: number] }>()
const app = useAppStore()

const statuses: ReadonlyArray<{ value: WithdrawalStatus | ''; label: string }> = [
  { value: '', label: '全部' },
  { value: 'pending', label: '待审核' },
  { value: 'paid', label: '已到账' },
  { value: 'rejected', label: '已驳回' },
  { value: 'cancelled', label: '已撤销' }
]

const status = ref<WithdrawalStatus | ''>('')
const items = ref<SupplierWithdrawal[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const loading = ref(false)
const failed = ref(false)

const payTarget = ref<SupplierWithdrawal | null>(null)
const rejectTarget = ref<SupplierWithdrawal | null>(null)
const rejectReason = ref('')
const saving = ref(false)
const actionError = ref('')

function localDateTimeNow(): string {
  const now = new Date()
  return new Date(now.getTime() - now.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}

const payForm = ref({
  proof: '',
  paidTime: localDateTimeNow(),
  note: ''
})

function supplierDisplay(item: SupplierWithdrawal): string {
  return (
    item.supplier?.user?.login_name ||
    item.supplier?.user?.username ||
    item.supplier?.company_name ||
    '供给方 #' + item.supplier_id
  )
}

function methodText(method: PayeeMethod): string {
  const map: Record<PayeeMethod, string> = {
    usdt_trc20: 'USDT · TRC20',
    usdt_bep20: 'USDT · BEP20',
    usdt_erc20: 'USDT · ERC20',
    binance_uid: '币安 UID',
    okx_uid: '欧易 UID'
  }
  return map[method] || method
}

function statusText(st: WithdrawalStatus): string {
  const map: Record<WithdrawalStatus, string> = {
    pending: '待审核',
    paid: '已到账',
    rejected: '已驳回',
    cancelled: '已撤销'
  }
  return map[st] || st
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    app.showSuccess('已复制收款地址')
  } catch {
    // ignore clipboard errors
  }
}

function selectStatus(next: WithdrawalStatus | '') {
  status.value = next
  void load(1)
}

function openPay(item: SupplierWithdrawal) {
  payTarget.value = item
  payForm.value = { proof: '', paidTime: localDateTimeNow(), note: '' }
  actionError.value = ''
}

function closePay() {
  if (!saving.value) payTarget.value = null
}

function openReject(item: SupplierWithdrawal) {
  rejectTarget.value = item
  rejectReason.value = ''
  actionError.value = ''
}

function closeReject() {
  if (!saving.value) rejectTarget.value = null
}

async function submitPay() {
  if (!payTarget.value || saving.value) return
  saving.value = true
  actionError.value = ''
  try {
    await supplierFinanceAPI.adminMarkWithdrawalPaid(payTarget.value.id, {
      transfer_proof: payForm.value.proof,
      paid_at: new Date(payForm.value.paidTime).toISOString(),
      admin_note: payForm.value.note
    })
    app.showSuccess('已登记打款')
    payTarget.value = null
    await load(page.value)
  } catch (err: unknown) {
    const e = err as { response?: { data?: { message?: string } }; message?: string }
    actionError.value = e?.response?.data?.message || e?.message || '操作失败，请刷新重试'
  } finally {
    saving.value = false
  }
}

async function submitReject() {
  if (!rejectTarget.value || saving.value) return
  saving.value = true
  actionError.value = ''
  try {
    await supplierFinanceAPI.adminRejectWithdrawal(rejectTarget.value.id, rejectReason.value)
    app.showSuccess('已驳回提现，金额已退回用户余额')
    rejectTarget.value = null
    await load(page.value)
  } catch (err: unknown) {
    const e = err as { response?: { data?: { message?: string } }; message?: string }
    actionError.value = e?.response?.data?.message || e?.message || '操作失败，请刷新重试'
  } finally {
    saving.value = false
  }
}

async function load(next = 1) {
  loading.value = true
  failed.value = false
  page.value = next
  try {
    const res = await supplierFinanceAPI.adminListWithdrawals({
      page: next,
      page_size: pageSize,
      status: status.value || undefined
    })
    items.value = res.items
    total.value = res.total
    emit('update:pending', res.pending_count ?? 0)
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void load(1)
})
</script>

<style scoped>
.empty-box {
  border: 1px solid var(--line);
  border-radius: 14px;
  padding: 44px 16px;
  display: grid;
  gap: 10px;
  justify-items: center;
  text-align: center;
}
.admin-fin-table {
  border-collapse: collapse;
}
.admin-fin-table th,
.admin-fin-table td {
  padding: 11px 14px;
  border-bottom: 1px solid var(--line);
  vertical-align: middle;
}
.admin-fin-table th {
  font-size: 12px;
  font-weight: 500;
  color: var(--muted);
  background: var(--soft);
  white-space: nowrap;
}
.admin-fin-table tbody tr:last-child td {
  border-bottom: none;
}
.status-pill {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 2px 9px;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  background: var(--soft);
  color: var(--muted);
}
.status-pill.pending {
  color: #b45309;
  background: #f59e0b1a;
}
.status-pill.paid {
  color: #047857;
  background: #10b9811a;
}
.status-pill.rejected {
  color: #be123c;
  background: #f43f5e1a;
}
:global(.dark) .status-pill.pending {
  color: #fcd34d;
}
:global(.dark) .status-pill.paid {
  color: #6ee7b7;
}
:global(.dark) .status-pill.rejected {
  color: #fda4af;
}
</style>
