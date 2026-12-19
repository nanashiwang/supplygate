<template>
  <AppLayout>
    <div class="workspace-report statements space-y-6">
      <div class="print-only">
        <p>{{ app.siteName }} · {{ t('bills.summary') }} · {{ auth.user?.email }}</p>
        <div class="watermark" aria-hidden="true">{{ auth.user?.email }} · {{ t('bills.printLabel') }}</div>
      </div>
      <WorkspaceHeading :title="t('workspace.bills')" :description="t('bills.description')" />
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
              <p v-else>{{ t('bills.waiting') }}</p>
            </div>
          </article>
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { FileDown, ReceiptText, Search } from '@lucide/vue'
import { useAppStore, useAuthStore } from '@/stores'
import { formatAmount, formatCount } from '@/utils/supplierReport'
import { formatDateTime } from '@/utils/format'
import { supplierAPI, type SupplierSettlementStatement } from '@/api/supplier'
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
