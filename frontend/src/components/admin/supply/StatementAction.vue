<template>
  <BaseDialog :show="true" :title="title" @close="cancel">
    <form id="statement-form" class="space-y-4" @submit.prevent="submit">
      <div class="summary">
        <strong>{{ name }}</strong>
        <p class="workspace-description break-all">{{ account }} · {{ month }}</p>
        <p v-if="statement" class="mt-3 text-sm">账单 #{{ statement.id }} · {{ formatCount(statement.request_count) }} 次请求 · {{ formatCount(statement.total_tokens) }} tokens</p>
        <p v-if="statement" class="mt-2 text-sm">跑量 {{ exactUSD(statement.usage_amount) }} · 应付 {{ exactUSD(statement.payable_amount) }}</p>
      </div>
      <template v-if="action === 'generate'">
        <label v-if="hasPending" class="warning mt-2 flex items-start gap-2">
          <input v-model="reprice" type="checkbox" class="mt-1" />
          <span>我已核对当前报价。仅补算该用户本月待核价的请求。新接入的请求必须匹配模式、渠道和模型，旧账号沿用原计价规则。已计价的记录保持原金额。</span>
        </label>
        <p class="workspace-description">按当月实际调用和当时的结算价计算。若已有草稿，会按最新数据重新计算。已确认或已付款的账单不会被覆盖。</p>
      </template>
      <template v-if="action === 'confirm' && statement">
        <label class="block">调整金额（USD）
          <input v-model.number="adjustment" class="input mt-1" type="number" step="any" required>
        </label>
        <label class="block">调整原因
          <textarea v-model.trim="reason" class="input mt-1" rows="2" placeholder="有调整时请写明原因" :required="!!adjustment" />
        </label>
        <div class="flex items-center justify-between gap-3 font-semibold">
          确认后应付 <strong>{{ exactUSD(statement.usage_amount + Number(adjustment || 0)) }}</strong>
        </div>
        <p class="workspace-description">确认后将锁定账单并向用户展示。请先核对本月跑量，必要时重新生成草稿。</p>
      </template>
      <template v-if="action === 'pay' && statement">
        <div v-if="statement.payout_requested_at" class="summary space-y-2">
          <template v-if="payout">
            <strong>{{ payout.method === 'contact' ? '通过邮箱协商' : payout.method === 'paypal' ? 'PayPal' : 'Wise' }}</strong>
            <p>{{ payout.recipient }} · {{ payout.email }}</p>
            <p class="workspace-caption">请核对收款人和金额，完成线下付款后再登记。登记后将清除收款信息。</p>
          </template>
          <button v-else type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="showPayout">核对用户收款信息</button>
        </div>
        <label class="block">实付金额（USD）
          <input v-model.number="amount" :readonly="!!statement.payout_requested_at" class="input mt-1" type="number" required min="0" step="any">
        </label>
        <label class="block">付款时间（本地时间）
          <input v-model="paidTime" class="input mt-1" type="datetime-local" required>
        </label>
        <label class="block">付款流水号
          <input v-model.trim="reference" class="input mt-1" maxlength="128">
        </label>
        <label class="block">付款备注
          <textarea v-model.trim="note" class="input mt-1" rows="2" />
        </label>
        <p v-if="amount !== statement.payable_amount" class="warning">实付与应付不同。登记后整张账单将标记为已付款，请核对差额。</p>
        <p class="workspace-description">仅登记已完成的线下付款。系统不会转账，登记后的账单不能再作废。</p>
      </template>
      <p v-if="action === 'void'" class="warning">作废后保留历史记录。需要再次结算时，请重新生成当月草稿。</p>
      <p v-if="month === currentMonth && (action === 'confirm' || action === 'generate')" class="warning">当前月份还未结束，后续调用不会自动计入这份账单。</p>
      <p v-if="failure" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ failure }}</p>
    </form>
    <template #footer>
      <div class="flex justify-end gap-2">
        <button class="btn btn-secondary" :disabled="busy" @click="cancel">取消</button>
        <button class="btn btn-primary" :disabled="busy || needsPayout" form="statement-form" type="submit">{{ busy ? '处理中…' : title }}</button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { suppliersAPI, type SupplyProvider } from '@/api/admin/suppliers'
import type { SupplierSettlementStatement } from '@/api/supplier'
import { supplyCatalogAPI, type SupplyPayout } from '@/api/supplyCatalog'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { formatCount } from '@/utils/supplierReport'
import { exactUSD, providerName } from '@/utils/supplyOperations'

const props = defineProps<{
  action: 'generate' | 'confirm' | 'pay' | 'void'
  statement?: SupplierSettlementStatement
  provider?: SupplyProvider
  month: string
  currentMonth: string
}>()
const emit = defineEmits<{ close: []; done: [] }>()
const title = computed(() => ({ generate: '生成草稿', confirm: '确认账单', pay: '登记付款', void: '作废账单' })[props.action])
const name = computed(() => props.statement?.supplier?.company_name ||
  (props.provider ? providerName(props.provider) : '#' + props.statement?.supplier_id))
const account = computed(() => props.statement?.supplier?.user?.login_name || props.provider?.login_name ||
  props.statement?.supplier?.user?.email || props.statement?.supplier?.contact_email || props.provider?.email)
const adjustment = ref(props.statement?.adjustment_amount ?? 0)
const reason = ref(props.statement?.adjustment_reason || '')
const amount = ref(props.statement?.payable_amount ?? 0)
const now = new Date()
const paidTime = ref(new Date(now.getTime() - now.getTimezoneOffset() * 60_000).toISOString().slice(0, 16))
const reference = ref('')
const note = ref('')
const busy = ref(false)
const hasPending = ref(false)
const reprice = ref(false)
const failure = ref('')

const payout = ref<SupplyPayout>()
const needsPayout = computed(() => props.action === 'pay' && !!props.statement?.payout_requested_at && !payout.value)
async function showPayout() {
  if (!props.statement || busy.value) return
  busy.value = true
  failure.value = ''
  try {
    payout.value = await supplyCatalogAPI.payoutDetails(props.statement.id)
  } catch {
    failure.value = '未能读取收款信息，请刷新后核对账单状态。'
  } finally { busy.value = false }
}
function cancel() {
  if (!busy.value) emit('close')
}
async function submit() {
  if (busy.value || needsPayout.value) return
  failure.value = ''
  busy.value = true
  const { statement, action, month, provider } = props
  try {
    if (action === 'generate' && provider && month) {
      await suppliersAPI.generateSettlementStatement({ supplier_id: provider.supplier_id, period_month: month, ...(hasPending.value && reprice.value ? { reprice_pending: true } : {}) })
    } else if (action === 'confirm' && statement) {
      if (!Number.isFinite(adjustment.value) || (adjustment.value !== 0 && !reason.value)) {
        failure.value = '请核对调整金额并填写原因。'
        return
      }
      await suppliersAPI.confirmSettlementStatement(statement.id, {
        adjustment_amount: adjustment.value, adjustment_reason: reason.value
      })
    } else if (action === 'pay' && statement) {
      if (!Number.isFinite(amount.value) || amount.value < 0 || !Number.isFinite(Date.parse(paidTime.value))) {
        failure.value = '请核对实付金额和时间。'
        return
      }
      await suppliersAPI.markSettlementStatementPaid(statement.id, {
        paid_amount: amount.value, paid_at: new Date(paidTime.value).toISOString(),
        payment_reference: reference.value, payment_note: note.value
      })
    } else if (action === 'void' && statement) {
      await suppliersAPI.voidSettlementStatement(statement.id)
    } else {
      failure.value = '缺少结算对象，请重新选择。'
      return
    }
    emit('done')
  } catch (error: unknown) {
    const result = error as { reason?: string; response?: { data?: { reason?: string } } }
    const code = result?.reason ?? result?.response?.data?.reason
    if (action === 'generate' && code === 'SUPPLIER_PRICING_PENDING') {
      hasPending.value = true
      reprice.value = false
      failure.value = '本期存在待核算用量。请先核对渠道、模型和已发布报价，再确认补算。'
      return
    }
    failure.value = '未能确认操作结果，请刷新页面核对账单状态后再操作。'
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
form { font-size: 14px; }
.summary { background: var(--soft); padding: 14px; border-radius: 12px; overflow-wrap: anywhere; }
.warning { color: #a44c08; font-size: 13px; line-height: 1.6; }
:global(.dark) .warning { color: #f4be66; }
</style>
