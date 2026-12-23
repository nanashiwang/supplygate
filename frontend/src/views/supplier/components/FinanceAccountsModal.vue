<template>
  <BaseDialog :show="show" :title="title" width="wide" @close="emit('close')">
    <div v-if="loading" class="flex justify-center py-10">
      <LoadingSpinner />
    </div>
    <EmptyState
      v-else-if="failed"
      :title="t('workspace.loadFailed')"
      :action-text="t('workspace.retry')"
      @action="load"
    />
    <EmptyState
      v-else-if="!items.length"
      :icon="ReceiptText"
      :title="t('finance.accountsModal.empty')"
    />
    <div v-else class="overflow-x-auto">
      <table class="finance-table w-full text-sm tabular-nums">
        <thead>
          <tr>
            <th class="text-left">{{ t('finance.accountsModal.account') }}</th>
            <th class="text-left">{{ t('finance.accountsModal.platformMode') }}</th>
            <th class="text-right">{{ t('finance.accountsModal.requests') }}</th>
            <th class="text-right">{{ t('finance.accountsModal.officialCost') }}</th>
            <th class="text-right">{{ t('finance.accountsModal.rate') }}</th>
            <th class="text-right">{{ t('finance.accountsModal.settled') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in items" :key="item.account_id">
            <td>
              <div class="flex items-center gap-1.5 font-medium">
                <span class="truncate">{{ item.account_name || '#' + item.account_id }}</span>
                <span class="workspace-caption font-normal">#{{ item.account_id }}</span>
                <span v-if="item.withdrawn" class="finance-tag muted">{{ t('finance.accountsModal.withdrawnTag') }}</span>
              </div>
            </td>
            <td>
              <div class="text-xs">
                <span class="font-medium">{{ item.channel || item.platform || '—' }}</span>
                <span v-if="item.supply_mode" class="workspace-caption ml-1.5">
                  {{ item.supply_mode === 'subscription' ? t('finance.accountsModal.modeSubscription') : t('finance.accountsModal.modeApi') }}
                </span>
              </div>
            </td>
            <td class="text-right">
              <div>{{ formatCount(item.request_count) }}</div>
              <div class="workspace-caption">{{ compact(item.total_tokens) }} tok</div>
            </td>
            <td class="text-right">{{ formatFinanceUSD(item.official_cost) }}</td>
            <td class="text-right">
              {{ item.effective_rate != null ? Number((item.effective_rate * 100).toFixed(2)) + '%' : '—' }}
            </td>
            <td class="text-right font-semibold">{{ formatFinanceUSD(item.settled_amount) }}</td>
          </tr>
        </tbody>
        <tfoot>
          <tr class="font-semibold">
            <td colspan="2">{{ t('finance.accountsModal.total') }}</td>
            <td class="text-right">{{ formatCount(totals.requests) }}</td>
            <td class="text-right">{{ formatFinanceUSD(totals.official) }}</td>
            <td class="text-right">{{ totals.official > 0 ? Number(((totals.settled / totals.official) * 100).toFixed(2)) + '%' : '—' }}</td>
            <td class="text-right">{{ formatFinanceUSD(totals.settled) }}</td>
          </tr>
        </tfoot>
      </table>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ReceiptText } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import {
  formatFinanceUSD,
  supplierFinanceAPI,
  type SupplierPeriodAccountItem
} from '@/api/supplierFinance'
import { compact, formatCount } from '@/utils/supplierReport'

const props = defineProps<{
  show: boolean
  date?: string
  statementId?: number
  statementPeriod?: string
  admin?: boolean
}>()

const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()

const loading = ref(false)
const failed = ref(false)
const items = ref<SupplierPeriodAccountItem[]>([])

const title = computed(() => {
  if (props.statementId) {
    return t('finance.accountsModal.titleStatement', {
      id: props.statementId,
      period: props.statementPeriod || ''
    })
  }
  return t('finance.accountsModal.titleDate', { date: props.date || '' })
})

const totals = computed(() =>
  items.value.reduce(
    (acc, item) => {
      acc.requests += item.request_count
      acc.official += item.official_cost
      acc.settled += item.settled_amount
      return acc
    },
    { requests: 0, official: 0, settled: 0 }
  )
)

async function load() {
  if (!props.show) return
  loading.value = true
  failed.value = false
  try {
    if (props.statementId) {
      items.value = props.admin
        ? await supplierFinanceAPI.adminStatementAccounts(props.statementId)
        : await supplierFinanceAPI.statementAccounts(props.statementId)
    } else if (props.date) {
      items.value = await supplierFinanceAPI.realtimeAccounts(props.date)
    } else {
      items.value = []
    }
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

watch(() => [props.show, props.date, props.statementId], () => {
  if (props.show) void load()
}, { immediate: true })
</script>

<style scoped>
.finance-table {
  border-collapse: collapse;
}
.finance-table th,
.finance-table td {
  padding: 10px 12px;
  border-bottom: 1px solid var(--line);
  white-space: nowrap;
}
.finance-table th {
  font-size: 12px;
  font-weight: 500;
  color: var(--muted);
  background: var(--soft);
}
.finance-table tfoot td {
  border-top: 1px solid var(--line);
  border-bottom: none;
  background: var(--soft);
}
.finance-tag {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 1px 7px;
  font-size: 11px;
  font-weight: 500;
}
.finance-tag.muted {
  background: var(--soft);
  color: var(--muted);
}
</style>
