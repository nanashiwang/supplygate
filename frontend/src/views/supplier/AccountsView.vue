<template>
  <AppLayout>
    <div class="space-y-6">
      <WorkspaceHeading :title="t(tasks ? 'workspace.tasks' : 'workspace.pool')" :description="t(tasks ? 'pool.taskNote' : 'pool.description')">
        <template v-if="tasks" #note>
          <p class="workspace-caption mt-1 flex items-center gap-1"><Info :size="14" />{{ t('pool.taskHint') }}</p>
        </template>
        <button class="workspace-icon" :aria-label="t('common.refresh')" :disabled="loading" @click="refresh">
          <RefreshCw :class="{ 'animate-spin': loading }" />
        </button>
        <RouterLink :to="tasks ? '/supplier/accounts' : '/supplier/tasks'" class="btn btn-secondary">
          <Database v-if="tasks" /><ListChecks v-else />
          {{ t(tasks ? 'workspace.pool' : 'workspace.tasks') }}
        </RouterLink>
        <button class="btn btn-primary" :disabled="submissionPaused" @click="startCreate">
          <PlatformIcon v-if="load.platform" :platform="load.platform" /><Plus v-else />{{ t('pool.add') }}
        </button>
      </WorkspaceHeading>

      <p v-if="submissionPaused" class="workspace-box text-sm">
        {{ t('supply.paused') }} <RouterLink class="underline" to="/tickets">{{ t('workspace.tickets') }}</RouterLink>
      </p>
      <div v-if="!tasks" class="workspace-grid five">
        <MetricCard compact :label="t('pool.total')" :value="current ? formatCount(current.accounts) : '—'" :unit="t('monitor.count')" />
        <MetricCard compact :label="t('pool.running')" :value="current ? formatCount(current.available) : '—'" :unit="t('monitor.count')" />
        <MetricCard compact :label="t('pool.limitedInvalid')" :value="current ? current.limited + ' / ' + current.invalid : '—'"
          :hint="current ? t('monitor.other', { count: current.accounts - current.available - current.limited - current.invalid }) : ''" />
        <MetricCard compact :label="t('pool.today')" :value="current ? formatAmount(current.today_amount) : '—'" :hint="t('monitor.amountHint')" />
        <MetricCard compact :label="t('pool.yesterday')" :value="current ? formatAmount(current.yesterday_amount) : '—'" :hint="t('pool.yesterdayHint')" />
      </div>
      <LoadStatus v-if="load.failed" />
      <PersonalOAuthLinks :key="auth.user?.id" ref="connections" :paused="submissionPaused" />

      <div>
        <div class="tabs">
          <button v-for="tab in tabs" :key="tab.id" class="tab" :class="{ 'tab-active': scope === tab.id }"
            :aria-pressed="scope === tab.id" @click="scope = tab.id">
            {{ tab.label }}
          </button>
        </div>
        <div class="workspace-tools mt-4">
          <label class="workspace-search">
            <Search />
            <input v-model="search" type="search" class="input" :aria-label="t('pool.search')" :placeholder="t('pool.search')" maxlength="120">
          </label>
          <select v-model="status" class="input" :aria-label="t('pool.allStatuses')">
            <option value="">{{ t('pool.allStatuses') }}</option>
            <option v-for="item in statuses" :key="item" :value="item">{{ t('pool.' + item) }}</option>
          </select>
          <select v-model="type" class="input" :aria-label="t('pool.allTypes')">
            <option value="">{{ t('pool.allTypes') }}</option>
            <option v-for="item in accountTypes" :key="item.id" :value="item.id">{{ item.name }}</option>
          </select>
          <select v-model="sort" class="input" :aria-label="t('pool.sort')">
            <option value="">{{ t('pool.newest') }}</option>
            <option value="oldest">{{ t('pool.oldest') }}</option>
            <option value="name">{{ t('pool.sortName') }}</option>
          </select>
        </div>
        <div class="workspace-caption my-3 text-right" aria-live="polite">
          {{ loading ? t('common.loading') : t(tasks ? 'pool.taskCount' : 'pool.count', { total }) }}
          <span v-if="load.data"> · {{ load.data.timezone }}</span>
        </div>
        <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
        <EmptyState v-else-if="failed" :title="t('workspace.loadFailed')" :action-text="t('workspace.retry')" @action="refresh" />
        <EmptyState v-else-if="!accounts.length" :icon="tasks ? ListChecks : Database" :title="emptyTitle" />
        <div v-else class="account-table">
          <table class="w-full text-left text-sm">
            <thead>
              <tr>
                <th v-for="key in ['name','platform','status','price','runtime','actions']" :key="key" scope="col">{{ t('pool.' + key) }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="account in accounts" :key="account.id">
                <td class="account-name">
                  <div class="font-medium">{{ account.name }} <span class="workspace-caption">#{{ account.id }}</span></div>
                  <div v-if="account.supported_models?.length" class="workspace-caption mt-1">
                    {{ t('pool.models') }} · {{ account.supported_models.join(', ') }}
                  </div>
                  <div v-if="account.supplier_tested_at" class="workspace-caption mt-1">
                    {{ t('pool.passed') }} · {{ formatDateTime(account.supplier_tested_at) }}
                  </div>
                  <div v-if="account.reject_reason" class="mt-1 text-xs text-red-600">{{ account.reject_reason }}</div>
                  <div v-if="account.supplier_edit_request_status === 'pending'" class="mt-1 text-xs text-amber-600">
                    {{ t('pool.editPending') }}
                  </div>
                  <div v-for="info in runtimeInfos(account)" :key="info.label" class="mt-1 text-xs" :class="runtimeInfoClass(info.tone)">{{ info.label }}</div>
                </td>
                <td>
                  <div class="flex items-center gap-1.5">
                    <PlatformIcon :platform="account.platform" />{{ platformName(account.platform) }}
                  </div>
                  <div class="workspace-caption mt-1">{{ account.connection_kind === 'oauth' ? t('supply.legacyOAuth') : account.connection_kind ? t('supply.' + account.connection_kind) : account.type }}</div>
                  <div v-if="account.expires_at" class="workspace-caption mt-1">{{ t('supply.validUntil') }} {{ formatDateTime(new Date(account.expires_at * 1000).toISOString()) }}</div>
                </td>
                <td>
                  <span class="workspace-chip border-transparent" :class="approvalClass(account.approval_status)">{{ approvalLabel(account.approval_status) }}</span>
                </td>
                <td>
                  <span class="workspace-chip border-transparent" :class="pricingClass(pricingState(account.id))">
                    {{ t('pool.' + pricingState(account.id)) }}
                  </span>
                  <div v-if="effectiveRevision(account.id)" class="workspace-caption mt-1">
                    {{ formatPricingSummary(effectiveRevision(account.id)) }}
                  </div>
                  <div v-if="scheduledRevision(account.id)" class="mt-1 text-xs text-amber-600">
                    {{ t('pool.scheduled') }} · {{ formatDateTime(scheduledRevision(account.id)?.effective_at) }}
                  </div>
                  <div v-if="latestRevision(account.id)?.revision_kind" class="workspace-caption mt-1">
                    {{ t(latestRevision(account.id)?.revision_kind === 'change' ? 'pool.updatedPrice' : 'pool.initialPrice') }}
                  </div>
                </td>
                <td class="account-runtime"><SupplierAccountRuntimeStatus :account="account" /></td>
                <td class="account-actions">
                  <span v-if="account.connection_kind === 'oauth' && account.approval_status !== 'approved'" class="workspace-caption">{{ t('supply.legacyOAuth') }}</span>
                  <button v-else-if="account.approval_status === 'returned'" class="btn btn-secondary btn-sm" :disabled="submissionPaused" @click="startEdit(account)">{{ t('pool.edit') }}</button>
                  <button v-else-if="account.approval_status === 'approved'" class="btn btn-secondary btn-sm" :disabled="submissionPaused" @click="openPricingChange(account)">{{ t('pool.changePrice') }}</button>
                  <button v-else-if="account.supplier_edit_request_status !== 'pending'" class="btn btn-secondary btn-sm" :disabled="submissionPaused" @click="requestEdit(account)">{{ t('pool.requestEdit') }}</button>
                  <span v-else class="workspace-caption">{{ t('pool.editPending') }}</span>
                  <button class="ml-2 text-xs text-rose-600 hover:underline dark:text-rose-400" @click="withdrawTarget = account">{{ t('supply.withdraw') }}</button>
                </td>
              </tr>
            </tbody>
          </table>
          <Pagination v-if="total > pageSize" v-model:page="page" :total="total" :page-size="pageSize" :show-page-size-selector="false" />
        </div>
      </div>

      <SupplyConnectionDialog
        v-if="showCreate"
        :account="editingAccount"
        :initial-platform="load.platform"
        :requested-provider="requestedProvider"
        :pricing="editingAccount ? latestRevision(editingAccount.id)?.pricing : undefined"
        @close="closeModal"
        @submitted="onSubmitted"
        @linked="onLinked"
      />
      <BaseDialog v-if="withdrawTarget" :show="true" :title="t('supply.withdraw')" width="narrow" @close="!withdrawing && (withdrawTarget = null)">
        <p class="break-words font-medium">{{ withdrawTarget.name }}</p>
        <p class="mt-2 text-sm leading-6 text-gray-500 dark:text-dark-300">{{ t(withdrawTarget.connection_kind === 'oauth' ? 'supply.oauthWithdrawHint' : 'supply.withdrawHint') }}</p>
        <a v-if="withdrawTarget.connection_kind === 'oauth'" class="mt-2 inline-block text-sm underline" href="https://myaccount.google.com/connections" target="_blank" rel="noopener noreferrer">{{ t('supply.manageGoogle') }} ↗</a>
        <template #footer>
          <div class="flex justify-end gap-2">
            <button class="btn btn-secondary" :disabled="withdrawing" @click="withdrawTarget = null">{{ t('common.cancel') }}</button>
            <button class="btn btn-danger" :disabled="withdrawing" @click="withdraw">{{ t('supply.confirmWithdraw') }}</button>
          </div>
        </template>
      </BaseDialog>

      <BaseDialog :show="showPricingDialog" :title="t('supplierQuote.change')" width="extra-wide" @close="closePricingDialog">
        <div class="space-y-4">
          <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('supplierQuote.changeHint') }}</p>
          <SupplierPricingEditor v-model="pricingRows" />
          <textarea v-model="pricingSubmitNote" class="input min-h-[80px]" :aria-label="t('supplierQuote.changeReason')" :placeholder="t('supplierQuote.changeReason')" />
          <div class="flex justify-end gap-2">
            <button class="btn btn-secondary" @click="closePricingDialog">{{ t('common.cancel') }}</button>
            <button class="btn btn-primary" :disabled="pricingSubmitting" @click="submitPricingChange">
              {{ pricingSubmitting ? t('common.submitting') : t('supplierQuote.review') }}
            </button>
          </div>
        </div>
      </BaseDialog>

      <BaseDialog :show="showEditRequestDialog" :title="t('supplierQuote.request')" @close="closeEditRequestDialog">
        <div class="space-y-4">
          <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('supplierQuote.requestHint') }}</p>
          <div v-if="editRequestAccount" class="rounded-lg bg-gray-50 px-3 py-2 text-sm text-gray-700 dark:bg-dark-900/40 dark:text-dark-300">
            #{{ editRequestAccount.id }} {{ editRequestAccount.name }}
          </div>
          <textarea
            v-model="editRequestReason"
            class="input min-h-[120px]"
            :aria-label="t('supplierQuote.requestReason')" :placeholder="t('supplierQuote.requestReason')"
          />
        </div>
        <template #footer>
          <div class="flex justify-end gap-2">
            <button class="btn btn-secondary" :disabled="editRequestSubmitting" @click="closeEditRequestDialog">{{ t('common.cancel') }}</button>
            <button class="btn btn-primary" :disabled="editRequestSubmitting || !editRequestReason.trim()" @click="submitEditRequest">
              {{ editRequestSubmitting ? t('common.submitting') : t('supplierQuote.sendRequest') }}
            </button>
          </div>
        </template>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { refDebounced } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { Database, Info, ListChecks, Plus, RefreshCw, Search } from '@lucide/vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import MetricCard from '@/components/workspace/MetricCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadStatus from './components/LoadStatus.vue'
import { formatAmount, formatCount } from '@/utils/supplierReport'
import { useWorkloadStore, platformName } from '@/stores/workload'
import AppLayout from '@/components/layout/AppLayout.vue'
import SupplyConnectionDialog from './components/SupplyConnectionDialog.vue'
import PersonalOAuthLinks from './components/PersonalOAuthLinks.vue'
import { useRouter, useRoute } from 'vue-router'
import SupplierPricingEditor from '@/components/account/SupplierPricingEditor.vue'
import { settlementPricing, perTokenToMTok, type SupplierPricingRow } from '@/utils/supplierPricing'
import BaseDialog from '@/components/common/BaseDialog.vue'
import SupplierAccountRuntimeStatus from './components/SupplierAccountRuntimeStatus.vue'
import { supplierAPI } from '@/api'
import { useAppStore, useAuthStore } from '@/stores'
import type { Account, ChannelModelPricing } from '@/types'
import type { SupplierAccountPricingRevision, SupplyOAuthPlatform } from '@/api/supplier'
import { getSupplierAccountRuntimeInfos, type SupplierRuntimeTone } from '@/utils/supplierAccountRuntime'

const accounts = ref<Account[]>([])
const showCreate = ref(false)
const editingAccount = ref<Account | null>(null)
const withdrawTarget = ref<Account | null>(null)
const withdrawing = ref(false)
const router = useRouter()
const route = useRoute()
const requestedProvider = ref<SupplyOAuthPlatform>()
const revisionsByAccount = ref<Record<number, SupplierAccountPricingRevision[]>>({})
const showPricingDialog = ref(false)
const pricingAccount = ref<Account | null>(null)
const pricingRows = ref<SupplierPricingRow[]>([])
const pricingSubmitNote = ref('')
const pricingSubmitting = ref(false)
const showEditRequestDialog = ref(false)
const editRequestAccount = ref<Account | null>(null)
const editRequestReason = ref('')
const editRequestSubmitting = ref(false)
const appStore = useAppStore()

function approvalLabel(status?: string): string {
  return status && ['approved', 'pending', 'returned', 'rejected'].includes(status) ? t('pool.' + status) : '—'
}

function approvalClass(status?: string): string {
  if (status === 'approved') return 'bg-green-100 text-green-700 dark:bg-green-900/30 dark:text-green-300'
  if (status === 'rejected') return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  if (status === 'returned') return 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'
  return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
}

function runtimeInfos(account: Account) {
  return getSupplierAccountRuntimeInfos(account)
}

function runtimeInfoClass(tone: SupplierRuntimeTone): string {
  if (tone === 'success') return 'text-green-600 dark:text-green-400'
  if (tone === 'danger') return 'text-red-600 dark:text-red-400'
  if (tone === 'warning') return 'text-amber-600 dark:text-amber-400'
  return 'text-gray-500 dark:text-dark-400'
}

const props = defineProps<{ tasks?: boolean; connect?: boolean }>()
const { t } = useI18n()
const load = useWorkloadStore()
const auth = useAuthStore()
const connections = ref<InstanceType<typeof PersonalOAuthLinks>>()
const submissionPaused = computed(() => !!auth.user?.supplier_status && !auth.user.has_supplier_access && auth.user.supplier_status !== 'approved')
const current = computed(() => load.current)
const scope = ref(props.tasks ? 'review' : 'pool')
const tabs = computed(() => props.tasks ? [
  { id: 'review', label: t('pool.review') },
  { id: 'edit', label: t('pool.edits') }
] : [
  { id: 'pool', label: t('pool.inPool') },
  { id: '', label: t('pool.all') }
])
const accountTypes = computed(() => [
  { id: 'oauth', name: t('supply.legacyOAuth') },
  { id: 'service_account', name: t('supply.service_account') },
  { id: 'api', name: t('supply.api') }
])
const statuses = computed(() => {
  const pool = ['available', 'limited', 'invalid', 'paused']
  const review = ['pending', 'returned', 'rejected']
  if (scope.value === 'pool') return pool
  if (scope.value === 'review') return review
  return ['approved', ...review, ...pool]
})
const page = ref(1)
const pageSize = 20
const total = ref(0)
const loading = ref(false)
const failed = ref(false)
const type = ref('')
const status = ref('')
const sort = ref('')
const search = ref('')
const query = refDebounced(search, 250)
const emptyTitle = computed(() => {
  if (status.value || type.value || query.value.trim()) return t('workspace.noMatch')
  if (!props.tasks) return t('pool.empty')
  return t(scope.value === 'review' ? 'pool.noTasks' : 'pool.noEdits')
})
let pending: AbortController | undefined
async function loadAccounts() {
  pending?.abort()
  const request = new AbortController()
  pending = request
  loading.value = true
  failed.value = false
  try {
    const data = await supplierAPI.listAccounts(page.value, pageSize, {
      platform: load.platform, scope: scope.value, type: type.value,
      status: status.value, sort: sort.value, search: query.value.trim()
    }, request.signal)
    if (request.signal.aborted) return
    total.value = data.total
    if (page.value > Math.max(data.pages, 1)) {
      page.value = Math.max(data.pages, 1)
      return
    }
    accounts.value = data.items
    revisionsByAccount.value = Object.fromEntries(data.items.map(item => [item.id, item.pricing_revisions ?? []]))
  } catch {
    if (!request.signal.aborted) {
      failed.value = true
      total.value = 0
    }
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}

function refresh() {
  void connections.value?.refresh()
  void loadAccounts()
  if (auth.user) void load.refresh(auth.user.id)
}

watch(() => props.tasks, tasks => {
  scope.value = tasks ? 'review' : 'pool'
  type.value = ''
  sort.value = ''
  search.value = ''
})
watch(scope, () => { status.value = '' }, { flush: 'sync' })
watch([scope, query, status, type, sort, () => load.platform], () => { page.value = 1 }, { flush: 'sync' })
watch([page, scope, query, status, type, sort, () => load.platform], loadAccounts, { immediate: true })
watch(() => props.connect, connect => {
  if (!connect) return
  const platform = route.query.oauth
  requestedProvider.value = platform === 'openai' || platform === 'anthropic' || platform === 'gemini' ? platform : undefined
  if (!submissionPaused.value) startCreate()
  void router.replace('/supplier/tasks')
}, { immediate: true })
onBeforeUnmount(() => pending?.abort())

function startCreate() {
  editingAccount.value = null
  showCreate.value = true
}

function startEdit(account: Account) {
  editingAccount.value = account
  showCreate.value = true
}

function requestEdit(account: Account) {
  editRequestAccount.value = account
  editRequestReason.value = ''
  showEditRequestDialog.value = true
}

function closeEditRequestDialog() {
  if (editRequestSubmitting.value) return
  showEditRequestDialog.value = false
  editRequestAccount.value = null
  editRequestReason.value = ''
}

async function submitEditRequest() {
  if (!editRequestAccount.value || !editRequestReason.value.trim()) return
  editRequestSubmitting.value = true
  try {
    await supplierAPI.requestAccountEdit(editRequestAccount.value.id, editRequestReason.value.trim())
    appStore.showSuccess(t('supplierQuote.requested'))
    editRequestSubmitting.value = false
    closeEditRequestDialog()
    await loadAccounts()
  } catch (error: any) {
    appStore.showError(error.response?.data?.message || error.response?.data?.detail || error.message || t('supplierQuote.requestFailed'))
  } finally {
    editRequestSubmitting.value = false
  }
}

function latestRevision(accountId: number) {
  return revisionsByAccount.value[accountId]?.[0]
}

function effectiveRevision(accountId: number) {
  return revisionsByAccount.value[accountId]?.find(revision => isRevisionActive(revision))
}

function scheduledRevision(accountId: number) {
  return revisionsByAccount.value[accountId]?.find(revision => isRevisionScheduled(revision))
}

function pricingState(accountId: number) {
  const revisions = revisionsByAccount.value[accountId] || []
  if (revisions.some(revision => revision.status === 'pending')) return 'pending'
  if (revisions.some(revision => isRevisionActive(revision))) return 'effective'
  if (revisions.some(revision => isRevisionScheduled(revision))) return 'scheduled'
  if (revisions.some(revision => revision.status === 'rejected')) return 'rejected'
  return 'none'
}

function pricingClass(status?: string): string {
  if (status === 'effective' || status === 'scheduled') return 'bg-green-100 text-green-700 dark:bg-green-900/30 dark:text-green-300'
  if (status === 'rejected') return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  if (status === 'pending') return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  return 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-dark-300'
}

function formatPricingSummary(revision?: SupplierAccountPricingRevision) {
  if (!revision?.pricing?.length) return '-'
  return revision.pricing.map(item => {
    const models = Array.isArray(item.models) ? item.models : []
    const model = models.length ? models.join('/') : '-'
    return `${model}: $${perTokenToMTok(item.input_price) ?? 0}/$${perTokenToMTok(item.output_price) ?? 0}`
  }).join('，')
}

function formatDateTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function isRevisionActive(revision?: SupplierAccountPricingRevision) {
  if (!revision?.effective_at || revision.status !== 'approved') return false
  return new Date(revision.effective_at).getTime() <= Date.now()
}

function isRevisionScheduled(revision?: SupplierAccountPricingRevision) {
  if (!revision?.effective_at || revision.status !== 'approved') return false
  return new Date(revision.effective_at).getTime() > Date.now()
}

function openPricingChange(account: Account) {
  pricingAccount.value = account
  const effective = effectiveRevision(account.id)
  const byModel = new Map<string, ChannelModelPricing>()
  effective?.pricing?.forEach(item => {
    const models = Array.isArray(item.models) ? item.models : []
    models.forEach(model => byModel.set(model, item))
  })
  pricingRows.value = (account.supported_models || []).map(model => {
    const pricing = byModel.get(model)
    return {
      model,
      input_mtok: perTokenToMTok(pricing?.input_price),
      output_mtok: perTokenToMTok(pricing?.output_price),
      cache_write_mtok: perTokenToMTok(pricing?.cache_write_price),
      cache_read_mtok: perTokenToMTok(pricing?.cache_read_price),
      image_output_mtok: perTokenToMTok(pricing?.image_output_price)
    }
  })
  pricingSubmitNote.value = ''
  showPricingDialog.value = true
}

function closePricingDialog() {
  showPricingDialog.value = false
  pricingAccount.value = null
  pricingRows.value = []
}

async function submitPricingChange() {
  if (!pricingAccount.value) return
  pricingSubmitting.value = true
  try {
    await supplierAPI.submitPricingChange(pricingAccount.value.id, {
      settlement_pricing: settlementPricing(pricingRows.value, pricingAccount.value.platform, t),
      submit_note: pricingSubmitNote.value.trim()
    })
    appStore.showSuccess(t('supplierQuote.changed'))
    pricingSubmitting.value = false
    closePricingDialog()
    await loadAccounts()
  } catch (error: any) {
    appStore.showError(error.message || error.response?.data?.message || error.response?.data?.detail || t('supplierQuote.changeFailed'))
  } finally {
    pricingSubmitting.value = false
  }
}

function onLinked() {
  closeModal()
  void connections.value?.refresh()
}

function onSubmitted(platform: Account['platform']) {
  closeModal()
  load.platform = platform
  scope.value = 'review'
  search.value = type.value = status.value = sort.value = ''
  page.value = 1
  if (!props.tasks) void router.push('/supplier/tasks')
  refresh()
}

async function withdraw() {
  if (!withdrawTarget.value || withdrawing.value) return
  withdrawing.value = true
  try {
    await supplierAPI.withdrawAccount(withdrawTarget.value.id)
    appStore.showSuccess(t('supply.withdrawn'))
    withdrawTarget.value = null
    refresh()
  } catch {
    appStore.showError(t('supply.withdrawFailed'))
  } finally {
    withdrawing.value = false
  }
}

function closeModal() {
  showCreate.value = false
  requestedProvider.value = undefined
  editingAccount.value = null
}
</script>

<style scoped>
.account-table { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
th, td { padding: 14px; overflow-wrap: anywhere; }
th { color: var(--muted); font-size: 12px; font-weight: 500; background: var(--canvas); }
th:last-child, .account-actions { text-align: right; }
tbody tr { border-top: 1px solid var(--line); }
tbody tr:hover { background: var(--canvas); }
.account-name { width: 25%; }
.account-runtime { width: 20%; }
.account-actions .btn { white-space: nowrap; }
@media (max-width: 1199px) {
  .account-table { border: none; border-radius: 0; }
  table, tbody { display: grid; gap: 12px; }
  thead { position: absolute; clip-path: inset(50%); width: 1px; height: 1px; overflow: hidden; }
  tbody tr { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); padding: 16px; gap: 16px 8px; border: 1px solid var(--line); border-radius: 12px; }
  td { padding: 0; }
  .account-name { grid-column: 1 / -1; width: auto; }
  .account-runtime { grid-column: span 2; width: auto; }
  .account-actions { align-self: center; }
  .account-actions .btn { white-space: normal; }
}
@media (max-width: 479px) {
  tbody tr { grid-template-columns: 1fr 1fr; }
  .account-runtime, .account-actions { grid-column: 1 / -1; text-align: left; }
}
</style>
