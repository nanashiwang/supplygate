<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p class="workspace-description">
        支持在两个供给账号之间划转可提现余额，或对单个账号进行补差/奖励调账，变动会实时记入对应用户的「余额明细」。
      </p>
      <div class="workspace-tools">
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load(page)">
          <RefreshCw :class="{ 'animate-spin': loading }" />刷新
        </button>
        <button type="button" class="btn btn-primary btn-sm" @click="openCreate">
          <Plus />发起划转 / 调账
        </button>
      </div>
    </div>

    <div v-if="failed" class="workspace-panel workspace-tools" role="alert">
      加载划转记录失败
      <button type="button" class="btn btn-secondary btn-sm" @click="load(page)">重试</button>
    </div>
    <div v-else-if="loading" class="flex justify-center py-10">
      <LoadingSpinner />
    </div>
    <div v-else-if="!items.length" class="empty-box">
      <Scale :size="24" />
      <strong>暂无余额划转或调账记录</strong>
      <span class="workspace-description">点击右上角按钮可在账号间划转余额或登记调账。</span>
    </div>
    <template v-else>
      <div class="overflow-x-auto rounded-[14px] border border-[var(--line)] bg-[var(--panel)]">
        <table class="admin-fin-table w-full min-w-[780px] text-sm tabular-nums">
          <thead>
            <tr>
              <th class="text-left">时间</th>
              <th class="text-left">类型</th>
              <th class="text-left">目标用户</th>
              <th class="text-left">对方账号</th>
              <th class="text-right">变动金额</th>
              <th class="text-left">原因备注</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in items" :key="item.id">
              <td class="whitespace-nowrap">{{ formatShortDateTime(item.created_at) }}</td>
              <td>
                <span class="status-pill" :class="item.kind === 'transfer' ? 'gold' : 'blue'">
                  {{ item.kind === 'transfer' ? '余额划转' : '余额调账' }}
                </span>
              </td>
              <td>{{ profileLabel(item.supplier, item.supplier_id) }}</td>
              <td>
                <span v-if="item.counterparty_supplier_id">
                  {{ profileLabel(item.counterparty, item.counterparty_supplier_id) }}
                </span>
                <span v-else class="workspace-caption">—</span>
              </td>
              <td
                class="text-right font-semibold"
                :class="item.amount >= 0 ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'"
              >
                {{ formatSignedFinanceUSD(item.amount) }}
              </td>
              <td class="max-w-[280px] break-words">{{ item.note }}</td>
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

    <!-- Create Transfer / Adjustment Modal -->
    <BaseDialog v-if="createOpen" :show="true" title="发起余额划转 / 调账" width="narrow" @close="closeCreate">
      <form id="admin-balance-transfer-form" class="space-y-4 text-sm" @submit.prevent="submitCreate">
        <div class="segment-group" role="group" aria-label="操作类型">
          <button type="button" :aria-pressed="form.kind === 'transfer'" @click="form.kind = 'transfer'">
            账号间划转
          </button>
          <button type="button" :aria-pressed="form.kind === 'adjustment'" @click="form.kind = 'adjustment'">
            单账号调账
          </button>
        </div>

        <template v-if="form.kind === 'transfer'">
          <div>
            <span class="mb-1 block font-medium">转出用户</span>
            <button type="button" class="btn btn-secondary w-full justify-between" @click="pickRole = 'from'">
              <span class="truncate">{{ fromProvider ? providerName(fromProvider) + ' · #' + fromProvider.user_id : '选择转出供给用户' }}</span>
              <ChevronDown />
            </button>
          </div>
          <div>
            <span class="mb-1 block font-medium">转入用户</span>
            <button type="button" class="btn btn-secondary w-full justify-between" @click="pickRole = 'to'">
              <span class="truncate">{{ toProvider ? providerName(toProvider) + ' · #' + toProvider.user_id : '选择转入供给用户' }}</span>
              <ChevronDown />
            </button>
          </div>
          <label class="block">
            <span class="mb-1 block font-medium">划转金额（USD，正数）</span>
            <input v-model.number="form.amount" type="number" step="0.01" min="0.01" class="input" required />
          </label>
        </template>

        <template v-else>
          <div>
            <span class="mb-1 block font-medium">调账用户</span>
            <button type="button" class="btn btn-secondary w-full justify-between" @click="pickRole = 'single'">
              <span class="truncate">{{ singleProvider ? providerName(singleProvider) + ' · #' + singleProvider.user_id : '选择供给用户' }}</span>
              <ChevronDown />
            </button>
          </div>
          <label class="block">
            <span class="mb-1 block font-medium">调账金额（USD，正数增加 / 负数扣减）</span>
            <input v-model.number="form.amount" type="number" step="0.01" class="input" required />
          </label>
        </template>

        <label class="block">
          <span class="mb-1 block font-medium">原因备注（对用户可见）</span>
          <textarea
            v-model.trim="form.note"
            class="input"
            rows="3"
            maxlength="500"
            required
            placeholder="填写划转或调账原因，会显示在用户余额明细中"
          />
        </label>

        <p v-if="formError" role="alert" class="text-xs text-rose-600 dark:text-rose-400">{{ formError }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="closeCreate">取消</button>
        <button type="submit" form="admin-balance-transfer-form" class="btn btn-primary" :disabled="saving">
          {{ saving ? '处理中…' : '确认提交' }}
        </button>
      </template>
    </BaseDialog>

    <ProviderPicker v-if="pickRole" @pick="onPick" @close="pickRole = null" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ChevronDown, Plus, RefreshCw, Scale } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import ProviderPicker from '@/components/admin/supply/ProviderPicker.vue'
import { useAppStore } from '@/stores'
import type { SupplyProvider } from '@/api/admin/suppliers'
import type { SupplierProfile } from '@/api/supplier'
import {
  formatShortDateTime,
  formatSignedFinanceUSD,
  supplierFinanceAPI,
  type BalanceTransferKind,
  type SupplierBalanceTransfer
} from '@/api/supplierFinance'
import { providerName } from '@/utils/supplyOperations'

const app = useAppStore()

const items = ref<SupplierBalanceTransfer[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const loading = ref(false)
const failed = ref(false)

const createOpen = ref(false)
const saving = ref(false)
const formError = ref('')
const pickRole = ref<'from' | 'to' | 'single' | null>(null)
const fromProvider = ref<SupplyProvider | null>(null)
const toProvider = ref<SupplyProvider | null>(null)
const singleProvider = ref<SupplyProvider | null>(null)

const form = ref<{
  kind: BalanceTransferKind
  amount: number | undefined
  note: string
}>({
  kind: 'transfer',
  amount: undefined,
  note: ''
})

function profileLabel(profile: SupplierProfile | null | undefined, id: number): string {
  return (
    profile?.user?.login_name ||
    profile?.user?.username ||
    profile?.company_name ||
    '供给方 #' + id
  )
}

function openCreate() {
  createOpen.value = true
  formError.value = ''
  form.value = { kind: 'transfer', amount: undefined, note: '' }
  fromProvider.value = null
  toProvider.value = null
  singleProvider.value = null
}

function closeCreate() {
  if (!saving.value) createOpen.value = false
}

function onPick(row: SupplyProvider) {
  if (pickRole.value === 'from') fromProvider.value = row
  else if (pickRole.value === 'to') toProvider.value = row
  else if (pickRole.value === 'single') singleProvider.value = row
  pickRole.value = null
}

async function submitCreate() {
  if (saving.value) return
  formError.value = ''
  const amt = Number(form.value.amount)
  if (!Number.isFinite(amt) || amt === 0) {
    formError.value = '请输入有效的非零金额'
    return
  }
  if (form.value.kind === 'transfer') {
    if (!fromProvider.value || !toProvider.value) {
      formError.value = '请选择转出和转入用户'
      return
    }
    if (fromProvider.value.supplier_id === toProvider.value.supplier_id) {
      formError.value = '转出和转入不能是同一个用户'
      return
    }
    if (amt <= 0) {
      formError.value = '划转金额必须大于 0'
      return
    }
  } else if (!singleProvider.value) {
    formError.value = '请选择调账用户'
    return
  }

  saving.value = true
  try {
    await supplierFinanceAPI.adminCreateBalanceTransfer({
      kind: form.value.kind,
      from_supplier_id: fromProvider.value?.supplier_id,
      to_supplier_id: toProvider.value?.supplier_id,
      supplier_id: singleProvider.value?.supplier_id,
      amount: amt,
      note: form.value.note
    })
    app.showSuccess(form.value.kind === 'transfer' ? '余额划转已完成' : '余额调账已入账')
    createOpen.value = false
    await load(1)
  } catch (err: unknown) {
    const e = err as { response?: { data?: { message?: string } }; message?: string }
    formError.value = e?.response?.data?.message || e?.message || '操作失败，请核对余额与参数'
  } finally {
    saving.value = false
  }
}

async function load(next = 1) {
  loading.value = true
  failed.value = false
  page.value = next
  try {
    const res = await supplierFinanceAPI.adminListBalanceTransfers({ page: next, page_size: pageSize })
    items.value = res.items
    total.value = res.total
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
}
.status-pill.gold {
  color: #a16207;
  background: #eab3081a;
}
.status-pill.blue {
  color: #1d4ed8;
  background: #3b82f61a;
}
:global(.dark) .status-pill.gold {
  color: #fde047;
}
:global(.dark) .status-pill.blue {
  color: #93c5fd;
}
</style>
