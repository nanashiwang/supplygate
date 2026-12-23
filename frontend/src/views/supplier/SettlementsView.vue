<template>
  <AppLayout>
    <div class="workspace-report statements space-y-6">
      <div class="print-only">
        <p>{{ app.siteName }} · {{ t('bills.summary') }} · {{ accountLabel(auth.user) }}</p>
        <div class="watermark" aria-hidden="true">{{ accountLabel(auth.user) }} · {{ t('bills.printLabel') }}</div>
      </div>
      <WorkspaceHeading :title="t('workspace.bills')" :description="t('payout.subtitle')" />
      <div class="no-print">
        <div class="workspace-tools">
          <div class="segment-group" role="group" :aria-label="t('bills.status')">
            <button v-for="item in filters" :key="item" :aria-pressed="status === item" @click="status = item">
              {{ t(item ? 'bills.' + item : 'common.all') }}
            </button>
          </div>
          <div class="workspace-tools w-full sm:w-auto">
            <input v-model="start" type="date" class="input" :aria-label="t('report.start')">
            <span class="workspace-description">{{ t('report.to') }}</span>
            <input v-model="end" type="date" class="input" :aria-label="t('report.end')">
          </div>
          <label class="workspace-search">
            <Search />
            <input v-model.trim="query" type="search" class="input" :aria-label="t('bills.search')" :placeholder="t('bills.search')">
          </label>
          <button v-if="hasFilters" class="workspace-tool" @click="reset">{{ t('bills.reset') }}</button>
          <button class="btn btn-secondary ml-auto" :disabled="!filtered.length || loading || failed" @click="print">
            <FileDown />{{ t('bills.print') }}
          </button>
        </div>
        <p v-if="invalidRange" role="alert" class="mt-2 text-sm text-red-600">{{ t('bills.rangeError') }}</p>
        <p v-else class="workspace-caption mt-2">{{ t('bills.printHint') }}</p>
      </div>
      <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
      <EmptyState v-else-if="failed" :title="t('workspace.loadFailed')" :action-text="t('workspace.retry')" @action="loadStatements" />
      <EmptyState v-else-if="!filtered.length" :icon="ReceiptText" :title="t(hasFilters ? 'workspace.noMatch' : 'bills.empty')" />
      <template v-else>
        <div class="workspace-grid three">
          <MetricCard compact :label="t('bills.confirmed')" :value="formatAmount(summary.confirmed)" />
          <MetricCard compact :label="t('bills.paid')" :value="formatAmount(summary.paid)" />
          <MetricCard compact :label="t('bills.count')" :value="filtered.length" />
        </div>
        <div class="statement-list">
          <article v-for="statement in filtered" :key="statement.id" class="statement">
            <div class="flex items-center justify-between gap-2">
              <h2 class="text-base font-semibold">
                {{ statement.period_start.slice(0, 7) }} <span class="workspace-caption font-normal">#{{ statement.id }}</span>
              </h2>
              <span class="workspace-chip">
                <i class="workspace-dot" :class="statement.status === 'paid' ? 'bg-emerald-500' : 'bg-amber-500'" />
                {{ t('bills.' + statement.status) }}
              </span>
            </div>
            <div class="workspace-caption mt-1">
              {{ t('monitor.requestSummary', { count: formatCount(statement.request_count), tokens: formatCount(statement.total_tokens) }) }}
            </div>
            <dl class="my-4 grid grid-cols-2 gap-4 text-sm tabular-nums sm:grid-cols-4">
              <div><dt>{{ t('bills.usage') }}</dt><dd>{{ formatAmount(statement.usage_amount) }}</dd></div>
              <div><dt>{{ t('bills.adjustment') }}</dt><dd>{{ formatAmount(statement.adjustment_amount) }}</dd></div>
              <div><dt>{{ t('bills.amount') }}</dt><dd class="font-semibold">{{ formatAmount(statement.payable_amount) }}</dd></div>
              <div><dt>{{ t('bills.received') }}</dt><dd class="font-semibold">{{ formatAmount(statement.payment?.paid_amount ?? 0) }}</dd></div>
            </dl>
            <div class="workspace-caption space-y-1 border-t pt-3">
              <p v-if="statement.adjustment_reason">{{ t('bills.note') }} · {{ statement.adjustment_reason }}</p>
              <template v-if="statement.payment">
                <p>{{ t('bills.payment') }} · {{ formatDateTime(statement.payment.paid_at) }}</p>
                <p v-if="statement.payment.payment_reference">{{ t('bills.reference') }} · {{ statement.payment.payment_reference }}</p>
                <p v-if="statement.payment.payment_note">{{ statement.payment.payment_note }}</p>
              </template>
              <p v-else>{{ t(statement.payout_requested_at ? 'payout.requested' : 'bills.waiting') }}</p>
              <p v-if="statement.received_at">{{ t('payout.received') }} · {{ formatDateTime(statement.received_at) }}</p>
            </div>
            <div class="no-print mt-3 flex justify-end">
              <button v-if="statement.status === 'confirmed' && !statement.payout_requested_at && statement.payable_amount > 0"
                class="btn btn-primary btn-sm" @click="open(statement)">{{ t('payout.request') }}</button>
              <button v-else-if="statement.status === 'paid' && statement.payment && !statement.received_at"
                class="btn btn-secondary btn-sm" @click="open(statement)">{{ t('payout.acknowledge') }}</button>
            </div>
          </article>
        </div>
      </template>
      <BaseDialog v-if="target" :show="true" :title="t(requesting ? 'payout.request' : 'payout.acknowledge')" width="narrow" @close="close">
        <form id="payout-form" class="space-y-4 text-sm" autocomplete="off" @submit.prevent="submit">
          <div class="flex items-center justify-between rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
            <span>{{ target.period_start.slice(0, 7) }} · #{{ target.id }}</span>
            <strong>{{ priceUSD(target.payment?.paid_amount ?? target.payable_amount) }}</strong>
          </div>
          <fieldset v-if="requesting" class="space-y-3" :disabled="saving">
            <label class="block">{{ t('payout.method') }}
              <select v-model="payout.method" class="input mt-1">
                <option value="contact">{{ t('payout.contact') }}</option>
                <option value="paypal">PayPal</option><option value="wise">Wise</option>
              </select>
            </label>
            <label class="block">{{ t('payout.recipient') }}
              <input v-model.trim="payout.recipient" class="input mt-1" maxlength="80" required>
            </label>
            <label class="block">{{ t('payout.email') }}
              <input v-model.trim="payout.email" type="email" class="input mt-1" maxlength="254" required>
            </label>
            <p class="workspace-caption leading-5">{{ t('payout.note') }}</p>
            <label class="flex items-center gap-2"><input v-model="reviewed" type="checkbox" class="rounded" required>{{ t('payout.review') }}</label>
          </fieldset>
          <p v-else>{{ t('payout.paid') }}</p>
          <p v-if="error" role="alert" class="text-rose-600">{{ error }}</p>
        </form>
        <template #footer>
          <button class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" form="payout-form" type="submit" :disabled="saving || (requesting && !reviewed)">
            {{ t(requesting ? 'payout.request' : 'payout.acknowledge') }}
          </button>
        </template>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { accountLabel } from '@/utils/loginName'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { FileDown, ReceiptText, Search } from '@lucide/vue'
import { useAppStore, useAuthStore } from '@/stores'
import { formatAmount, formatCount } from '@/utils/supplierReport'
import { formatDateTime } from '@/utils/format'
import { supplierAPI, type SupplierSettlementStatement } from '@/api/supplier'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { priceUSD, supplyCatalogAPI, type SupplyPayout } from '@/api/supplyCatalog'
import AppLayout from '@/components/layout/AppLayout.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import MetricCard from '@/components/workspace/MetricCard.vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'

const { t } = useI18n()
const app = useAppStore()
const auth = useAuthStore()
const loading = ref(true)
const failed = ref(false)
const statements = ref<SupplierSettlementStatement[]>([])
const filters = ['', 'confirmed', 'paid'] as const
const status = ref<typeof filters[number]>('')
const start = ref('')
const end = ref('')
const query = ref('')
const hasFilters = computed(() => Boolean(status.value || start.value || end.value || query.value))
const invalidRange = computed(() => end.value && start.value > end.value)
function reset() {
  status.value = start.value = end.value = query.value = ''
}
const filtered = computed(() => statements.value.filter(item => {
  if (invalidRange.value || (status.value && status.value !== item.status)) return false
  // Bill periods use an exclusive end. Include each period touched by the selected days.
  if (start.value && item.period_end.slice(0, 10) <= start.value) return false
  if (end.value && item.period_start.slice(0, 10) > end.value) return false
  const fields = [item.period_start.slice(0, 7), '#' + item.id, item.payment?.payment_reference]
  return !query.value || fields.some(value => value?.toLowerCase().includes(query.value.toLowerCase()))
}))
const summary = computed(() => filtered.value.reduce((sum, item) => {
  if (item.status === 'confirmed') sum.confirmed += item.payable_amount
  if (item.status === 'paid') sum.paid += item.payment?.paid_amount ?? 0
  return sum
}, { confirmed: 0, paid: 0 }))
const target = ref<SupplierSettlementStatement>()
const requesting = computed(() => target.value?.status === 'confirmed')
const saving = ref(false)
const error = ref('')
const reviewed = ref(false)
const payout = ref<SupplyPayout>({ method: 'contact', recipient: '', email: '' })
watch(payout, () => { reviewed.value = false }, { deep: true })
function close() {
  if (saving.value) return
  target.value = undefined
  payout.value = { method: 'contact', recipient: '', email: '' }
  reviewed.value = false
  error.value = ''
}
function open(statement: SupplierSettlementStatement) {
  close()
  target.value = statement
}
async function submit() {
  if (saving.value || !target.value || (requesting.value && !reviewed.value)) return
  saving.value = true
  error.value = ''
  try {
    if (requesting.value) await supplyCatalogAPI.requestPayout(target.value.id, payout.value)
    else await supplyCatalogAPI.acknowledge(target.value.id)
    app.showSuccess(t(requesting.value ? 'payout.saved' : 'payout.received'))
    saving.value = false
    close()
    await loadStatements()
  } catch {
    error.value = t('payout.failed')
  } finally { saving.value = false }
}
function print() {
  if (filtered.value.length && !loading.value && !failed.value) window.print()
}
async function loadStatements() {
  loading.value = true
  failed.value = false
  try {
    const first = await supplierAPI.listSettlementStatements(1, 100)
    const items = first.items.slice()
    for (let page = 2; page <= first.pages; page++) {
      const data = await supplierAPI.listSettlementStatements(page, 100)
      items.push(...data.items)
    }
    statements.value = items.filter(item => item.status === 'confirmed' || item.status === 'paid')
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(loadStatements)
</script>

<style scoped>
.statement-list { display: grid; gap: 12px; }
.statement { border: 1px solid var(--line); padding: 20px 24px; border-radius: 14px; overflow-wrap: anywhere; }
.statement dt { color: var(--muted); font-size: 12px; margin-bottom: 4px; }
.print-only { display: none; }
@media (max-width: 639px) { .statement { padding: 14px; } }
@media print {
  .print-only { display: block; font-size: 12px; }
  .watermark { position: fixed; top: 40%; left: 0; right: 0; text-align: center; transform: rotate(-25deg); font-size: 28px; color: #0002; pointer-events: none; z-index: 1; }
  .no-print, :global(.workspace:has(.statements) .sidebar), :global(.workspace:has(.statements) .workspace-topbar) { display: none !important; }
  :global(.workspace:has(.statements) .workspace-frame), :global(.workspace:has(.statements) .workspace-body) {
    margin: 0; padding: 0; box-shadow: none; color: #000; background: #fff;
  }
  .statements { --panel: #fff; --line: #ddd; --muted: #555; --ink: #111; padding: 0; }
  .workspace-grid { grid-template-columns: repeat(3, 1fr); }
  .statement-list { display: block; }
  .statement { break-inside: avoid; padding: 12px; margin-bottom: 10px; }
  .statement dl { grid-template-columns: repeat(4, 1fr); }
  .statement dd { color: #111; }
}
</style>
