<template>
  <AppLayout>
    <div class="space-y-5">
      <WorkspaceHeading :title="t('workspace.pool')" :description="t('pool.description')">
        <button class="workspace-icon" :aria-label="t('common.refresh')" :disabled="loading" @click="refresh">
          <RefreshCw :class="{ 'animate-spin': loading }" />
        </button>
        <RouterLink to="/supplier/usage" class="btn btn-secondary btn-sm">
          <ChartColumn :size="15" />{{ t('pool.offlineBill') }}
        </RouterLink>
        <RouterLink to="/supplier/supply" class="btn btn-primary btn-sm">
          <Plus :size="15" />{{ t('pool.goSupply') }}
        </RouterLink>
      </WorkspaceHeading>

      <p v-if="submissionPaused" class="workspace-box text-sm">
        {{ t('supply.paused') }} <RouterLink class="underline" to="/tickets">{{ t('workspace.tickets') }}</RouterLink>
      </p>
      <LoadStatus v-if="load.failed" />
      <PersonalOAuthLinks :key="auth.user?.id" ref="connections" :paused="submissionPaused" @reverify="reverify" />

      <div class="space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="tabs">
            <button
              v-for="tab in tabs"
              :key="tab.id"
              class="tab"
              :class="{ 'tab-active': scope === tab.id }"
              :aria-pressed="scope === tab.id"
              @click="scope = tab.id"
            >
              <span>{{ tab.label }}</span>
              <span v-if="tab.count !== null" class="tab-count tabular-nums">{{ tab.count }}</span>
            </button>
          </div>

          <div v-if="summary" class="flex flex-wrap items-center gap-1.5 text-xs">
            <button
              v-for="pill in runtimeStatusPills"
              :key="pill.id"
              type="button"
              class="status-pill"
              :class="[pill.tone, { active: status === pill.id }]"
              @click="toggleStatusPill(pill.id)"
            >
              <span>{{ pill.label }}</span>
              <strong class="tabular-nums">{{ pill.count }}</strong>
            </button>
          </div>
        </div>

        <div class="workspace-tools">
          <label class="workspace-search">
            <Search />
            <input
              v-model="search"
              type="search"
              class="input"
              :aria-label="t('pool.search')"
              :placeholder="t('pool.searchPlaceholder')"
              maxlength="120"
            />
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

        <div class="workspace-caption flex flex-wrap items-center justify-between gap-2" aria-live="polite">
          <span>{{ loading ? t('common.loading') : t('pool.count', { total }) }}</span>
          <span v-if="load.data">{{ load.data.timezone }} · USD</span>
        </div>

        <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
        <EmptyState v-else-if="failed" :title="t('workspace.loadFailed')" :action-text="t('workspace.retry')" @action="refresh" />
        <EmptyState v-else-if="!accounts.length" :icon="Database" :title="emptyTitle" />

        <div v-else class="account-table">
          <table class="w-full text-left text-sm">
            <thead>
              <tr>
                <th scope="col">{{ t('pool.name') }}</th>
                <th scope="col">{{ t('pool.vendorModelCol') }}</th>
                <th scope="col">{{ t('pool.status') }}</th>
                <th scope="col">{{ t('pool.price') }}</th>
                <th scope="col">{{ t('pool.usageCol') }}</th>
                <th scope="col">{{ t('pool.runtime') }}</th>
                <th scope="col">{{ t('pool.actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="account in accounts" :key="account.id">
                <td class="account-name">
                  <div class="font-medium">{{ account.name }} <span class="workspace-caption">#{{ account.id }}</span></div>
                  <div v-if="account.notes" class="mt-1 text-xs text-gray-600 dark:text-dark-300">
                    {{ t('pool.notesPrefix') }}：{{ account.notes }}
                  </div>
                  <div v-if="account.supplier_tested_at" class="workspace-caption mt-1">
                    {{ t('pool.passed') }} · {{ formatDateTime(account.supplier_tested_at) }}
                    <div v-if="account.supplier_tested_models?.length && (!account.supply_mode || (account.supported_models?.length ?? 0) > 1)">
                      {{ t('supply.checkedModel') }} · {{ account.supplier_tested_models[0] }}
                    </div>
                  </div>
                  <div v-if="account.created_at" class="workspace-caption mt-0.5">
                    {{ t('pool.submittedAt') }} {{ formatDateTime(account.created_at) }}
                  </div>
                  <div v-if="account.reject_reason" class="mt-1 text-xs text-red-600">{{ account.reject_reason }}</div>
                  <div v-for="info in runtimeInfos(account)" :key="info.label" class="mt-1 text-xs" :class="runtimeInfoClass(info.tone)">{{ info.label }}</div>
                </td>

                <td>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <PlatformIcon :platform="account.platform" />
                    <span class="font-medium">{{ account.supply_channel || platformName(account.platform) }}</span>
                    <span class="mode-tag">
                      {{ account.supply_mode ? t('market.' + account.supply_mode) : account.connection_kind ? t('supply.' + account.connection_kind) : account.type }}
                    </span>
                  </div>
                  <div v-if="account.supported_models?.length" class="mt-1.5 flex flex-wrap items-center gap-1">
                    <span
                      v-for="m in visibleModels(account)"
                      :key="m"
                      class="model-chip"
                    >{{ m }}</span>
                    <button
                      v-if="account.supported_models.length > 2"
                      type="button"
                      class="text-xs text-primary-600 hover:underline dark:text-primary-400"
                      @click="toggleModels(account.id)"
                    >
                      {{ expandedModels.has(account.id)
                        ? t('pool.collapseModels')
                        : t('pool.moreModels', { n: account.supported_models.length - 2 }) }}
                    </button>
                  </div>
                  <div v-if="account.supply_base_url && isAzureResourceUrl(account.supply_base_url)" class="workspace-caption mt-1 break-all font-mono text-[11px]">
                    {{ formatAzureEndpointHost(account.supply_base_url) }}
                  </div>
                  <div v-if="account.type === 'apikey'" class="workspace-caption mt-1 font-mono text-[11px]">
                    {{ proxyCaption(account) }}
                  </div>
                  <div v-if="account.expires_at" class="workspace-caption mt-1">
                    {{ t('supply.validUntil') }} {{ formatDateTime(new Date(account.expires_at * 1000).toISOString()) }}
                  </div>
                </td>

                <td>
                  <span class="workspace-chip border-transparent" :class="poolStatusClass(account)">{{ poolStatusLabel(account) }}</span>
                </td>

                <td>
                  <div v-if="account.supply_mode" class="space-y-1 text-xs tabular-nums">
                    <p v-for="model in visibleModels(account)" :key="model" class="break-all">
                      <span class="font-mono text-[11px] text-gray-500 dark:text-dark-400">{{ model }}</span>
                      · <strong>{{ currentRate(account, model) }}</strong>
                    </p>
                  </div>
                  <SupplierRates v-else :rules="pricing" :platform="account.platform" :models="account.supported_models ?? []" />
                </td>

                <td class="tabular-nums">
                  <template v-if="usageFor(account.id)">
                    <div class="font-medium">{{ priceUSD(usageFor(account.id)!.official_cost) }}</div>
                    <div class="text-xs text-emerald-700 dark:text-emerald-400">
                      {{ t('market.settled') }} {{ priceUSD(usageFor(account.id)!.settled_amount) }}
                    </div>
                    <div class="workspace-caption">{{ formatCount(usageFor(account.id)!.requests) }} {{ t('report.requestsLabel') }}</div>
                  </template>
                  <span v-else class="workspace-caption">—</span>
                </td>

                <td class="account-runtime">
                  <span v-if="quotePaused(account)" class="workspace-caption">{{ t('market.unavailable') }}</span>
                  <SupplierAccountRuntimeStatus v-else :account="account" />
                </td>

                <td class="account-actions">
                  <div class="inline-flex flex-wrap items-center justify-end gap-2">
                    <RouterLink
                      :to="{ path: '/supplier/usage', query: { search: '#' + account.id } }"
                      class="text-xs text-primary-600 hover:underline dark:text-primary-400"
                    >
                      {{ t('pool.viewBill') }}
                    </RouterLink>
                    <button
                      v-if="canReauthorize(account)"
                      class="btn btn-secondary btn-sm"
                      :disabled="submissionPaused"
                      @click="startEdit(account)"
                    >
                      {{ t('pool.reauthorize') }}
                    </button>
                    <button class="text-xs text-rose-600 hover:underline dark:text-rose-400" @click="withdrawTarget = account">
                      {{ t('supply.withdraw') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
          <Pagination v-if="total > pageSize" v-model:page="page" :total="total" :page-size="pageSize" :show-page-size-selector="false" />
        </div>
      </div>

      <QuotedSupplyDialog
        v-if="quoted && market && editingAccount" :account="editingAccount" :quote="quoted" :market="market"
        @close="closeModal" @submitted="onSubmitted"
      />
      <SupplyConnectionDialog
        v-if="showCreate"
        :account="editingAccount"
        :initial-platform="load.platform"
        :requested-provider="requestedProvider"
        :reverify-id="reverifyId"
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
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { refDebounced } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { ChartColumn, Database, Plus, RefreshCw, Search } from '@lucide/vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadStatus from './components/LoadStatus.vue'
import { formatPercent, priceUSD, supplyCatalogAPI, type SupplyMode, type SupplyMarket, type SupplyOffer } from '@/api/supplyCatalog'
import QuotedSupplyDialog from './components/QuotedSupplyDialog.vue'
import { useWorkloadStore, platformName } from '@/stores/workload'
import AppLayout from '@/components/layout/AppLayout.vue'
import SupplyConnectionDialog from './components/SupplyConnectionDialog.vue'
import SupplierRates from './components/SupplierRates.vue'
import PersonalOAuthLinks from './components/PersonalOAuthLinks.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import SupplierAccountRuntimeStatus from './components/SupplierAccountRuntimeStatus.vue'
import { supplierAPI } from '@/api'
import type { SupplierAccountsSummary, SupplyOAuthPlatform } from '@/api/supplier'
import { useAppStore, useAuthStore } from '@/stores'
import type { Account, ChannelModelPricing } from '@/types'
import { formatCount } from '@/utils/supplierReport'
import { getSupplierAccountRuntimeInfos, type SupplierRuntimeTone } from '@/utils/supplierAccountRuntime'
import { formatProxyMetaSummary, readAccountProxyMeta } from '@/utils/supplyProxy'
import { formatAzureEndpointHost, isAzureResourceUrl } from '@/utils/supplyAzure'

const accounts = ref<Account[]>([])
const summary = ref<SupplierAccountsSummary | null>(null)
const expandedModels = ref<Set<number>>(new Set())
const showCreate = ref(false)
const editingAccount = ref<Account | null>(null)
const withdrawTarget = ref<Account | null>(null)
const withdrawing = ref(false)
const market = ref<SupplyMarket>()
const quoted = ref<SupplyOffer>()

function offerFor(account: Account, model: string) {
  return market.value?.offers.find(q => q.mode === account.supply_mode && q.channel === account.supply_channel &&
    q.model === model && q.platform === account.platform && (q.auth === 'project') === (account.type === 'oauth'))
}
function quotePaused(account: Account) {
  return !!market.value && !!account.supply_mode && account.approval_status === 'approved' &&
    !account.supported_models?.some(model => offerFor(account, model))
}
function currentRate(account: Account, model: string) {
  if (!market.value) return '—'
  const q = offerFor(account, model)
  return q ? formatPercent(q.discount) : t('market.status')
}
function usageFor(accountId: number) {
  return summary.value?.by_account?.[String(accountId)]
}
function visibleModels(account: Account) {
  const models = account.supported_models ?? []
  if (expandedModels.value.has(account.id) || models.length <= 2) return models
  return models.slice(0, 2)
}
function toggleModels(accountId: number) {
  const next = new Set(expandedModels.value)
  if (next.has(accountId)) next.delete(accountId)
  else next.add(accountId)
  expandedModels.value = next
}

const requestedProvider = ref<SupplyOAuthPlatform>()
const reverifyId = ref<number>()
const pricing = ref<ChannelModelPricing[] | null>(null)
const appStore = useAppStore()

function canReauthorize(account: Account): boolean {
  return (account.type === 'apikey' || (account.type === 'oauth' && account.supply_mode === 'subscription')) &&
    account.approval_status === 'approved' && !quotePaused(account)
}

function poolStatusLabel(account: Account): string {
  if (quotePaused(account)) return t('market.status')
  if (account.approval_status === 'approved') {
    return account.schedulable ? t('pool.dispatchPool') : t('pool.candidatePool')
  }
  return approvalLabel(account.approval_status)
}

function poolStatusClass(account: Account): string {
  if (quotePaused(account)) return approvalClass('pending')
  if (account.approval_status === 'approved') {
    return account.schedulable
      ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
      : 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'
  }
  return approvalClass(account.approval_status)
}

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

function proxyCaption(account: Account): string {
  const meta = readAccountProxyMeta(account.extra)
  if (meta) return `${t('supplyProxy.badgeCustom')} · ${formatProxyMetaSummary(meta)}`
  return t('supplyProxy.badgeSystem')
}

const { t } = useI18n()
const load = useWorkloadStore()
const auth = useAuthStore()
const connections = ref<InstanceType<typeof PersonalOAuthLinks>>()
const submissionPaused = computed(() => !!auth.user?.supplier_status && !auth.user.has_supplier_access && auth.user.supplier_status !== 'approved')
const scope = ref('pool')
const tabs = computed(() => [
  { id: 'pool', label: t('pool.inPool'), count: summary.value ? summary.value.in_pool : null },
  { id: 'dispatch', label: t('pool.dispatchPool'), count: summary.value ? summary.value.dispatch : null },
  { id: 'candidate', label: t('pool.candidatePool'), count: summary.value ? summary.value.candidate : null },
  { id: '', label: t('pool.all'), count: summary.value ? summary.value.total : null }
])
const runtimeStatusPills = computed(() => !summary.value ? [] : [
  { id: 'available', label: t('pool.available'), count: summary.value.available, tone: 'green' },
  { id: 'limited', label: t('pool.limited'), count: summary.value.limited, tone: 'amber' },
  { id: 'invalid', label: t('pool.invalid'), count: summary.value.invalid, tone: 'red' },
  { id: 'paused', label: t('pool.paused'), count: summary.value.paused, tone: 'gray' }
])
const accountTypes = computed(() => [
  { id: 'subscription', name: t('market.subscription') },
  { id: 'api', name: t('market.api') }
])
const statuses = ['available', 'limited', 'invalid', 'paused'] as const
const page = ref(1)
const pageSize = 20
const total = ref(0)
const loading = ref(false)
const failed = ref(false)
const type = ref<SupplyMode | ''>('')
const status = ref('')
const sort = ref('')
const search = ref('')
const query = refDebounced(search, 250)
const emptyTitle = computed(() => (status.value || type.value || query.value.trim()) ? t('workspace.noMatch') : t('pool.empty'))

function toggleStatusPill(id: string) {
  status.value = status.value === id ? '' : id
}

let pending: AbortController | undefined
async function loadAccounts() {
  pending?.abort()
  const request = new AbortController()
  pending = request
  loading.value = true
  failed.value = false
  try {
    const summaryReq = typeof supplierAPI.accountsSummary === 'function'
      ? supplierAPI.accountsSummary({ platform: load.platform, supply_mode: type.value }, request.signal).catch(() => null)
      : Promise.resolve(null)
    const [data, rules, catalog, accSummary] = await Promise.all([
      supplierAPI.listAccounts(page.value, pageSize, {
        platform: load.platform, scope: scope.value, supply_mode: type.value,
        status: status.value, sort: sort.value, search: query.value.trim()
      }, request.signal),
      supplierAPI.defaultPricing().catch(() => null),
      supplyCatalogAPI.market().catch(() => undefined),
      summaryReq
    ])
    if (request.signal.aborted) return
    total.value = data.total
    if (page.value > Math.max(data.pages, 1)) {
      page.value = Math.max(data.pages, 1)
      return
    }
    accounts.value = data.items
    pricing.value = rules
    market.value = catalog
    summary.value = accSummary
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

watch(scope, () => { status.value = '' }, { flush: 'sync' })
watch([scope, query, status, type, sort, () => load.platform], () => { page.value = 1 }, { flush: 'sync' })
watch([page, scope, query, status, type, sort, () => load.platform], loadAccounts, { immediate: true })
onBeforeUnmount(() => pending?.abort())

function reverify(platform: SupplyOAuthPlatform, linkId: number) {
  reverifyId.value = linkId
  requestedProvider.value = platform
  editingAccount.value = null
  showCreate.value = true
}

function startEdit(account: Account) {
  if (account.supply_mode) {
    const quote = account.supported_models?.map(model => offerFor(account, model)).find(q => !!q)
    if (!quote) return appStore.showError(t('market.unavailable'))
    editingAccount.value = account
    quoted.value = quote
    return
  }
  editingAccount.value = account
  showCreate.value = true
}

function formatDateTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function onLinked() {
  closeModal()
  void connections.value?.refresh()
}

function onSubmitted(platform: Account['platform']) {
  closeModal()
  load.platform = platform
  scope.value = 'pool'
  search.value = type.value = status.value = sort.value = ''
  page.value = 1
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
  quoted.value = undefined
  showCreate.value = false
  requestedProvider.value = undefined
  reverifyId.value = undefined
  editingAccount.value = null
}
</script>

<style scoped>
.tab-count {
  margin-left: 6px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: 99px;
  font-size: 11px;
  background: var(--soft);
  color: var(--muted);
}
.tab-active .tab-count {
  background: rgb(59 130 246 / 14%);
  color: var(--ink);
}
.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border-radius: 99px;
  border: 1px solid var(--line);
  background: var(--panel);
  padding: 3px 10px;
  color: var(--muted);
  transition: border-color .15s ease, background-color .15s ease;
}
.status-pill:hover { color: var(--ink); }
.status-pill.active {
  border-color: currentColor;
  font-weight: 600;
}
.status-pill.green.active { color: #059669; background: rgb(16 185 129 / 10%); }
.status-pill.amber.active { color: #d97706; background: rgb(245 158 11 / 10%); }
.status-pill.red.active { color: #e11d48; background: rgb(244 63 94 / 10%); }
.status-pill.gray.active { color: var(--ink); background: var(--soft); }
.mode-tag {
  border-radius: 6px;
  background: var(--soft);
  padding: 1px 6px;
  font-size: 11px;
  color: var(--muted);
}
.model-chip {
  display: inline-block;
  border-radius: 6px;
  background: var(--soft);
  padding: 1px 6px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11px;
  color: var(--ink);
}
.account-table { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; background: var(--panel); }
th, td { padding: 13px 14px; overflow-wrap: anywhere; vertical-align: top; }
th { color: var(--muted); font-size: 12px; font-weight: 500; background: var(--canvas); white-space: nowrap; }
th:last-child, .account-actions { text-align: right; }
tbody tr { border-top: 1px solid var(--line); }
tbody tr:hover { background: var(--canvas); }
.account-name { width: 22%; }
.account-runtime { width: 17%; }
.account-actions .btn { white-space: nowrap; }
@media (max-width: 1199px) {
  .account-table { border: none; border-radius: 0; background: transparent; }
  table, tbody { display: grid; gap: 12px; }
  thead { position: absolute; clip-path: inset(50%); width: 1px; height: 1px; overflow: hidden; }
  tbody tr { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); padding: 16px; gap: 14px 10px; border: 1px solid var(--line); border-radius: 12px; background: var(--panel); }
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
