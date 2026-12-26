<template>
  <AppLayout>
    <div class="workspace-report space-y-5">
      <div class="workspace-heading">
        <div>
          <h1>{{ t('finance.withdrawals.title') }}</h1>
          <p class="mt-1 max-w-4xl">{{ t('finance.withdrawals.subtitle') }}</p>
        </div>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="loadAll">
          <RefreshCw :class="{ 'animate-spin': loading }" />{{ t('finance.refresh') }}
        </button>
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
        <!-- Withdrawable Balance Stat Card -->
        <div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          <div class="finance-stat-card">
            <div class="finance-stat-head">
              <span class="finance-stat-title">{{ t('finance.withdrawableBalance') }}</span>
              <div class="flex items-center gap-3">
                <RouterLink to="/supplier/balance" class="finance-link">
                  {{ t('finance.viewBalanceDetails') }}
                </RouterLink>
                <RouterLink to="/supplier/settlements" class="finance-link">
                  {{ t('finance.viewStatements') }}
                </RouterLink>
              </div>
            </div>
            <div class="finance-stat-value tabular-nums">
              {{ formatFinanceUSD(overview?.withdrawable_balance ?? 0) }}
            </div>
            <div class="finance-stat-foot">
              <template v-if="overview?.has_pending_withdrawal">
                {{ t('finance.withdrawals.pendingNotice', { amount: formatFinanceUSD(overview.pending_withdrawal_usd) }) }}
              </template>
              <template v-else-if="withdrawable <= 0">
                {{ t('finance.noWithdrawableBalance') }}
              </template>
              <template v-else-if="withdrawable < minAmount">
                {{ t('finance.withdrawals.belowMinFoot', { min: formatFinanceUSD(minAmount) }) }}
              </template>
              <template v-else>
                {{ t('finance.flooredToCent') }}
              </template>
            </div>
          </div>
        </div>

        <!-- Apply Withdrawal Card -->
        <section class="finance-card">
          <header class="finance-card-head">
            <h2>{{ t('finance.withdrawals.applyTitle') }}</h2>
            <button type="button" class="finance-link-btn flex items-center gap-1" @click="openPasswordModal">
              <Lock :size="14" />
              {{ t(overview?.has_payout_password ? 'finance.withdrawals.changePassword' : 'finance.withdrawals.setPassword') }}
            </button>
          </header>
          <div class="finance-card-body">
            <div class="rule-tip">
              <Info :size="16" class="rule-tip-icon" />
              <div>
                <div>{{ t('finance.withdrawals.ruleAnytime') }}</div>
                <div>{{ t('finance.withdrawals.ruleMin', { min: formatFinanceUSD(minAmount) }) }}</div>
              </div>
            </div>

            <div v-if="overview && !overview.has_payout_password" class="notice-banner amber mb-4">
              <span>{{ t('finance.withdrawals.passwordNotSetTip') }}</span>
              <button type="button" class="btn btn-secondary btn-sm ml-auto shrink-0" @click="openPasswordModal">
                {{ t('finance.withdrawals.setPassword') }}
              </button>
            </div>

            <div v-if="overview?.has_pending_withdrawal" class="notice-banner amber mb-4">
              <span>{{ t('finance.withdrawals.pendingNotice', { amount: formatFinanceUSD(overview.pending_withdrawal_usd) }) }}</span>
            </div>
            <div v-else-if="overview && withdrawable < minAmount" class="notice-banner amber mb-4">
              <span>{{ t('finance.withdrawals.belowMinNotice', { balance: formatFinanceUSD(withdrawable), min: formatFinanceUSD(minAmount) }) }}</span>
            </div>

            <form class="max-w-[560px] space-y-4 text-sm" autocomplete="off" @submit.prevent="openConfirmModal">
              <div>
                <label class="mb-1.5 block font-medium">{{ t('finance.withdrawals.amountLabel') }}</label>
                <div class="flex items-center gap-2">
                  <div class="amount-input-wrap">
                    <span class="amount-prefix">$</span>
                    <input
                      v-model.trim="form.amount"
                      type="text"
                      inputmode="decimal"
                      class="input amount-input tabular-nums"
                      :placeholder="t('finance.withdrawals.amountPlaceholder')"
                      :disabled="formBlocked"
                    />
                  </div>
                  <button
                    v-if="!formBlocked && withdrawable >= minAmount"
                    type="button"
                    class="workspace-tool"
                    @click="fillMaxAmount"
                  >
                    {{ t('finance.allAmount') }}
                  </button>
                </div>
                <p v-if="amountError" role="alert" class="mt-1.5 text-xs text-rose-600 dark:text-rose-400">
                  {{ amountError }}
                </p>
              </div>

              <div>
                <label class="mb-1.5 block font-medium">{{ t('finance.withdrawals.methodLabel') }}</label>
                <div class="payee-methods" role="radiogroup" :aria-label="t('finance.withdrawals.methodLabel')">
                  <button
                    v-for="item in PAYEE_METHODS"
                    :key="item.value"
                    type="button"
                    role="radio"
                    :aria-checked="form.payee_method === item.value"
                    class="method-pill"
                    :class="{ active: form.payee_method === item.value }"
                    :disabled="formBlocked"
                    @click="selectMethod(item.value)"
                  >
                    {{ t('finance.withdrawals.methods.' + item.value) }}
                  </button>
                </div>
              </div>

              <div>
                <label class="mb-1.5 block font-medium">
                  {{ t(isExchangeMethod ? 'finance.withdrawals.uidLabel' : 'finance.withdrawals.walletAddressLabel') }}
                </label>
                <input
                  v-model.trim="form.payee_account"
                  type="text"
                  class="input font-mono text-xs"
                  maxlength="256"
                  :placeholder="t(isExchangeMethod ? 'finance.withdrawals.uidPlaceholder' : 'finance.withdrawals.walletAddressPlaceholder', { method: methodLabel(form.payee_method) })"
                  :disabled="formBlocked"
                />
              </div>

              <div v-if="isExchangeMethod">
                <label class="mb-1.5 block font-medium">{{ t('finance.withdrawals.nicknameLabel') }}</label>
                <input
                  v-model.trim="form.payee_nickname"
                  type="text"
                  class="input"
                  maxlength="60"
                  :placeholder="t('finance.withdrawals.nicknamePlaceholder')"
                  :disabled="formBlocked"
                />
              </div>

              <p v-if="formError" role="alert" class="text-xs text-rose-600 dark:text-rose-400">{{ formError }}</p>

              <div class="pt-1">
                <button
                  type="submit"
                  class="btn btn-primary"
                  :disabled="formBlocked || !canOpenConfirm"
                >
                  {{ t('finance.withdrawals.submitBtn') }}
                </button>
              </div>
            </form>
          </div>
        </section>

        <!-- Withdrawal History Card -->
        <section class="finance-card">
          <header class="finance-card-head">
            <h2>{{ t('finance.withdrawals.recordsTitle') }}</h2>
            <span class="workspace-caption tabular-nums">
              {{ t('finance.statements.totalRecords', { total }) }}
            </span>
          </header>
          <div class="finance-card-body space-y-4">
            <div class="overflow-x-auto">
              <table class="finance-table w-full min-w-[780px] text-sm tabular-nums">
                <thead>
                  <tr>
                    <th class="text-right">{{ t('finance.withdrawals.colAmount') }}</th>
                    <th class="text-left">{{ t('finance.withdrawals.colPayee') }}</th>
                    <th class="text-left">{{ t('finance.withdrawals.colStatus') }}</th>
                    <th class="text-left">{{ t('finance.withdrawals.colProofOrReason') }}</th>
                    <th class="text-left">{{ t('finance.withdrawals.colTime') }}</th>
                    <th class="text-left">{{ t('finance.withdrawals.colAction') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-if="!records.length">
                    <td colspan="6" class="py-10 text-center text-sm text-gray-500 dark:text-dark-400">
                      {{ t('finance.withdrawals.recordsEmpty') }}
                    </td>
                  </tr>
                  <tr v-for="item in records" :key="item.id">
                    <td class="text-right font-semibold">{{ formatFinanceUSD(item.amount) }}</td>
                    <td class="max-w-[260px] break-all">
                      <span class="font-medium">{{ methodLabel(item.payee_method) }}</span>
                      <span class="ml-1.5 font-mono text-xs">{{ item.payee_account }}</span>
                      <span v-if="item.payee_nickname" class="workspace-caption ml-1.5">
                        {{ t('finance.withdrawals.nicknamePrefix') }} {{ item.payee_nickname }}
                      </span>
                    </td>
                    <td>
                      <span class="finance-tag" :class="statusTone(item.status)">
                        {{ t('finance.withdrawals.status.' + item.status) }}
                      </span>
                    </td>
                    <td class="max-w-[240px] break-all">
                      <span v-if="item.status === 'rejected' && item.reject_reason" class="text-rose-600 dark:text-rose-400">
                        {{ item.reject_reason }}
                      </span>
                      <span v-else-if="item.transfer_proof">{{ item.transfer_proof }}</span>
                      <span v-else class="workspace-caption">—</span>
                    </td>
                    <td>
                      <div>{{ formatShortDateTime(item.created_at) }}</div>
                      <div v-if="item.paid_at" class="workspace-caption">
                        {{ t('finance.withdrawals.paidAtPrefix', { time: formatShortDateTime(item.paid_at) }) }}
                      </div>
                      <div v-else-if="item.cancelled_at" class="workspace-caption">
                        {{ t('finance.withdrawals.cancelledAtPrefix', { time: formatShortDateTime(item.cancelled_at) }) }}
                      </div>
                      <div v-else-if="item.status === 'rejected' && item.reviewed_at" class="workspace-caption">
                        {{ t('finance.withdrawals.rejectedAtPrefix', { time: formatShortDateTime(item.reviewed_at) }) }}
                      </div>
                    </td>
                    <td>
                      <button
                        v-if="item.status === 'pending'"
                        type="button"
                        class="finance-link-btn danger"
                        @click="cancelTarget = item"
                      >
                        {{ t('finance.withdrawals.cancelBtn') }}
                      </button>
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
              @update:page="loadRecords"
            />
          </div>
        </section>
      </template>

      <!-- Confirm Withdrawal Modal (Double-entry address/UID + Payout Password) -->
      <BaseDialog
        v-if="confirmModal.show"
        :show="true"
        :title="t('finance.withdrawals.confirmModal.title')"
        width="narrow"
        @close="closeConfirmModal"
      >
        <form id="confirm-withdrawal-form" class="space-y-4 text-sm" autocomplete="off" @submit.prevent="submitWithdrawal">
          <p class="workspace-description">{{ t('finance.withdrawals.confirmModal.desc') }}</p>
          <div class="space-y-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
            <div class="flex items-center justify-between gap-2">
              <span class="workspace-caption">{{ t('finance.withdrawals.confirmModal.amount') }}</span>
              <strong class="text-base tabular-nums">{{ formatFinanceUSD(parsedAmount) }}</strong>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="workspace-caption">{{ t('finance.withdrawals.confirmModal.method') }}</span>
              <span>{{ methodLabel(form.payee_method) }}</span>
            </div>
            <div v-if="isExchangeMethod && form.payee_nickname" class="flex items-center justify-between gap-2">
              <span class="workspace-caption">{{ t('finance.withdrawals.nicknamePrefix') }}</span>
              <span>{{ form.payee_nickname }}</span>
            </div>
          </div>

          <label class="block">
            <span class="mb-1 block font-medium">
              {{ t(isExchangeMethod ? 'finance.withdrawals.confirmModal.reenterUid' : 'finance.withdrawals.confirmModal.reenterAddress') }}
            </span>
            <input
              v-model.trim="confirmModal.confirmAccount"
              type="text"
              class="input font-mono text-xs"
              required
              autocomplete="off"
            />
          </label>

          <label class="block">
            <span class="mb-1 block font-medium">{{ t('finance.withdrawals.confirmModal.passwordLabel') }}</span>
            <input
              v-model="confirmModal.password"
              type="password"
              class="input"
              required
              autocomplete="new-password"
              :placeholder="t('finance.withdrawals.confirmModal.passwordPlaceholder')"
            />
          </label>

          <p v-if="confirmModal.error" role="alert" class="text-xs text-rose-600 dark:text-rose-400">
            {{ confirmModal.error }}
          </p>
        </form>
        <template #footer>
          <button type="button" class="btn btn-secondary" :disabled="confirmModal.saving" @click="closeConfirmModal">
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            form="confirm-withdrawal-form"
            class="btn btn-primary"
            :disabled="confirmModal.saving"
          >
            {{ t('finance.withdrawals.confirmModal.confirmBtn') }}
          </button>
        </template>
      </BaseDialog>

      <!-- Set / Change Payout Password Modal -->
      <BaseDialog
        v-if="passwordModal.show"
        :show="true"
        :title="t(overview?.has_payout_password ? 'finance.withdrawals.passwordModal.changeTitle' : 'finance.withdrawals.passwordModal.setTitle')"
        width="narrow"
        @close="closePasswordModal"
      >
        <form id="payout-password-form" class="space-y-4 text-sm" autocomplete="off" @submit.prevent="savePassword">
          <label class="block">
            <span class="mb-1 block font-medium">
              {{ t(overview?.has_payout_password ? 'finance.withdrawals.passwordModal.currentLabel' : 'finance.withdrawals.passwordModal.loginPasswordLabel') }}
            </span>
            <input
              v-model="passwordModal.current"
              type="password"
              class="input"
              required
              autocomplete="current-password"
              :placeholder="t(overview?.has_payout_password ? 'finance.withdrawals.passwordModal.currentPlaceholder' : 'finance.withdrawals.passwordModal.loginPasswordPlaceholder')"
            />
          </label>

          <label class="block">
            <span class="mb-1 block font-medium">{{ t('finance.withdrawals.passwordModal.newLabel') }}</span>
            <input
              v-model="passwordModal.next"
              type="password"
              class="input"
              minlength="6"
              maxlength="32"
              required
              autocomplete="new-password"
              :placeholder="t('finance.withdrawals.passwordModal.newPlaceholder')"
            />
          </label>

          <label class="block">
            <span class="mb-1 block font-medium">{{ t('finance.withdrawals.passwordModal.confirmLabel') }}</span>
            <input
              v-model="passwordModal.confirm"
              type="password"
              class="input"
              minlength="6"
              maxlength="32"
              required
              autocomplete="new-password"
              :placeholder="t('finance.withdrawals.passwordModal.confirmPlaceholder')"
            />
          </label>

          <p v-if="passwordModal.error" role="alert" class="text-xs text-rose-600 dark:text-rose-400">
            {{ passwordModal.error }}
          </p>
        </form>
        <template #footer>
          <button type="button" class="btn btn-secondary" :disabled="passwordModal.saving" @click="closePasswordModal">
            {{ t('common.cancel') }}
          </button>
          <button type="submit" form="payout-password-form" class="btn btn-primary" :disabled="passwordModal.saving">
            {{ t('common.save') }}
          </button>
        </template>
      </BaseDialog>

      <!-- Cancel Withdrawal Confirmation Modal -->
      <BaseDialog
        v-if="cancelTarget"
        :show="true"
        :title="t('finance.withdrawals.cancelBtn')"
        width="narrow"
        @close="cancelTarget = null"
      >
        <p class="text-sm leading-6">
          {{ t('finance.withdrawals.cancelConfirm', { id: cancelTarget.id, amount: formatFinanceUSD(cancelTarget.amount) }) }}
        </p>
        <p v-if="cancelError" role="alert" class="mt-3 text-xs text-rose-600 dark:text-rose-400">{{ cancelError }}</p>
        <template #footer>
          <button type="button" class="btn btn-secondary" :disabled="cancelling" @click="cancelTarget = null">
            {{ t('common.cancel') }}
          </button>
          <button type="button" class="btn btn-primary" :disabled="cancelling" @click="confirmCancel">
            {{ t('finance.withdrawals.cancelBtn') }}
          </button>
        </template>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Info, Lock, RefreshCw } from '@lucide/vue'
import { useAppStore } from '@/stores'
import {
  formatFinanceUSD,
  formatShortDateTime,
  PAYEE_METHODS,
  supplierFinanceAPI,
  type PayeeMethod,
  type SupplierFinanceOverview,
  type SupplierWithdrawal,
  type WithdrawalStatus
} from '@/api/supplierFinance'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'

const { t } = useI18n()
const app = useAppStore()

const loading = ref(true)
const loaded = ref(false)
const failed = ref(false)
const overview = ref<SupplierFinanceOverview | null>(null)
const records = ref<SupplierWithdrawal[]>([])
const page = ref(1)
const pageSize = 20
const total = ref(0)

const form = ref<{
  amount: string
  payee_method: PayeeMethod
  payee_account: string
  payee_nickname: string
}>({
  amount: '',
  payee_method: 'usdt_trc20',
  payee_account: '',
  payee_nickname: ''
})
const formError = ref('')

const confirmModal = ref({
  show: false,
  confirmAccount: '',
  password: '',
  saving: false,
  error: ''
})

const passwordModal = ref({
  show: false,
  current: '',
  next: '',
  confirm: '',
  saving: false,
  error: ''
})

const cancelTarget = ref<SupplierWithdrawal | null>(null)
const cancelling = ref(false)
const cancelError = ref('')

const minAmount = computed(() => overview.value?.min_withdrawal_usd ?? 10)
const withdrawable = computed(() => overview.value?.withdrawable_balance ?? 0)
const isExchangeMethod = computed(() =>
  form.value.payee_method === 'binance_uid' || form.value.payee_method === 'okx_uid'
)
const formBlocked = computed(() =>
  Boolean(overview.value?.has_pending_withdrawal || withdrawable.value < minAmount.value)
)

const parsedAmount = computed(() => {
  if (!form.value.amount) return NaN
  if (!/^\d+(\.\d{1,2})?$/.test(form.value.amount)) return NaN
  return Number(form.value.amount)
})

const amountError = computed(() => {
  if (!form.value.amount) return ''
  const v = parsedAmount.value
  if (!Number.isFinite(v) || v <= 0) return t('finance.withdrawals.errors.invalidAmount')
  if (v > withdrawable.value + 1e-9) return t('finance.withdrawals.errors.insufficient')
  if (v < minAmount.value) return t('finance.withdrawals.errors.belowMin', { min: formatFinanceUSD(minAmount.value) })
  return ''
})

const canOpenConfirm = computed(() =>
  Number.isFinite(parsedAmount.value) &&
  !amountError.value &&
  form.value.payee_account.length > 0
)

function methodLabel(method: PayeeMethod): string {
  return t('finance.withdrawals.methods.' + method)
}

function statusTone(status: WithdrawalStatus): string {
  switch (status) {
    case 'paid': return 'green'
    case 'pending': return 'amber'
    case 'rejected': return 'rose'
    default: return 'muted'
  }
}

function selectMethod(method: PayeeMethod) {
  form.value.payee_method = method
  formError.value = ''
}

function fillMaxAmount() {
  if (withdrawable.value > 0) {
    form.value.amount = withdrawable.value.toFixed(2)
  }
}

function extractErrorMessage(err: unknown, fallback: string): string {
  const e = err as { message?: string; response?: { data?: { message?: string } } }
  return e?.response?.data?.message || e?.message || fallback
}

function isValidPayeeAccount(method: PayeeMethod, account: string): boolean {
  if (method === 'usdt_trc20') return /^T[1-9A-HJ-NP-Za-km-z]{33}$/.test(account)
  if (method === 'usdt_bep20' || method === 'usdt_erc20') return /^0x[0-9a-fA-F]{40}$/.test(account)
  return /^[0-9A-Za-z_-]{4,40}$/.test(account)
}

function openConfirmModal() {
  formError.value = ''
  if (amountError.value) {
    formError.value = amountError.value
    return
  }
  if (!isValidPayeeAccount(form.value.payee_method, form.value.payee_account)) {
    formError.value = t('finance.withdrawals.errors.invalidAddress')
    return
  }
  if (overview.value && !overview.value.has_payout_password) {
    openPasswordModal()
    return
  }
  confirmModal.value = {
    show: true,
    confirmAccount: '',
    password: '',
    saving: false,
    error: ''
  }
}

function closeConfirmModal() {
  if (confirmModal.value.saving) return
  confirmModal.value.show = false
}

async function submitWithdrawal() {
  if (confirmModal.value.saving) return
  confirmModal.value.error = ''
  if (confirmModal.value.confirmAccount !== form.value.payee_account) {
    confirmModal.value.error = t('finance.withdrawals.confirmModal.mismatch')
    return
  }
  confirmModal.value.saving = true
  try {
    await supplierFinanceAPI.createWithdrawal({
      amount: parsedAmount.value,
      payee_method: form.value.payee_method,
      payee_account: form.value.payee_account,
      confirm_payee_account: confirmModal.value.confirmAccount,
      payee_nickname: isExchangeMethod.value ? form.value.payee_nickname : '',
      payout_password: confirmModal.value.password
    })
    app.showSuccess(t('finance.withdrawals.submittedSuccess'))
    confirmModal.value.show = false
    form.value.amount = ''
    form.value.payee_account = ''
    form.value.payee_nickname = ''
    await loadAll()
  } catch (err) {
    confirmModal.value.error = extractErrorMessage(err, t('payout.failed'))
  } finally {
    confirmModal.value.saving = false
  }
}

function openPasswordModal() {
  passwordModal.value = {
    show: true,
    current: '',
    next: '',
    confirm: '',
    saving: false,
    error: ''
  }
}

function closePasswordModal() {
  if (passwordModal.value.saving) return
  passwordModal.value.show = false
}

async function savePassword() {
  if (passwordModal.value.saving) return
  passwordModal.value.error = ''
  if (passwordModal.value.next.length < 6 || passwordModal.value.next.length > 32) {
    passwordModal.value.error = t('finance.withdrawals.passwordModal.lengthError')
    return
  }
  if (passwordModal.value.next !== passwordModal.value.confirm) {
    passwordModal.value.error = t('finance.withdrawals.passwordModal.mismatch')
    return
  }
  passwordModal.value.saving = true
  try {
    await supplierFinanceAPI.setPayoutPassword({
      current_password: passwordModal.value.current,
      new_password: passwordModal.value.next,
      confirm_password: passwordModal.value.confirm
    })
    app.showSuccess(t('finance.withdrawals.passwordModal.saved'))
    passwordModal.value.show = false
    if (overview.value) overview.value.has_payout_password = true
  } catch (err) {
    passwordModal.value.error = extractErrorMessage(err, t('payout.failed'))
  } finally {
    passwordModal.value.saving = false
  }
}

async function confirmCancel() {
  if (!cancelTarget.value || cancelling.value) return
  cancelling.value = true
  cancelError.value = ''
  try {
    await supplierFinanceAPI.cancelWithdrawal(cancelTarget.value.id)
    app.showSuccess(t('finance.withdrawals.cancelledSuccess'))
    cancelTarget.value = null
    await loadAll()
  } catch (err) {
    cancelError.value = extractErrorMessage(err, t('payout.failed'))
  } finally {
    cancelling.value = false
  }
}

async function loadRecords(nextPage = 1) {
  loading.value = true
  page.value = nextPage
  try {
    const res = await supplierFinanceAPI.listWithdrawals(nextPage, pageSize)
    records.value = res.items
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
      supplierFinanceAPI.listWithdrawals(page.value, pageSize)
    ])
    overview.value = ov
    records.value = res.items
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
.rule-tip {
  max-width: 560px;
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-bottom: 16px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--muted);
}
.rule-tip-icon {
  flex: none;
  margin-top: 4px;
  color: var(--primary-600, #2563eb);
}
.notice-banner {
  max-width: 560px;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 14px;
  border-radius: 10px;
  font-size: 13px;
  line-height: 1.5;
}
.notice-banner.amber {
  background: #f59e0b14;
  border: 1px solid #f59e0b40;
  color: #b45309;
}
:global(.dark) .notice-banner.amber {
  color: #fcd34d;
}
.amount-input-wrap {
  position: relative;
  width: 220px;
}
.amount-prefix {
  position: absolute;
  left: 11px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--muted);
  font-weight: 500;
  pointer-events: none;
}
.amount-input {
  padding-left: 26px;
}
.payee-methods {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.method-pill {
  padding: 6px 12px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--panel);
  font-size: 13px;
  font-weight: 500;
  transition: all 0.15s;
}
.method-pill:hover:not(:disabled) {
  background: var(--soft);
}
.method-pill.active {
  border-color: var(--primary-600, #2563eb);
  color: var(--primary-600, #2563eb);
  background: color-mix(in srgb, var(--primary-600, #2563eb) 10%, transparent);
}
:global(.dark) .method-pill.active {
  border-color: #60a5fa;
  color: #93c5fd;
  background: rgba(96, 165, 250, 0.14);
}
.method-pill:disabled {
  opacity: 0.55;
  cursor: not-allowed;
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
.finance-link-btn.danger {
  color: #dc2626;
}
:global(.dark) .finance-link,
:global(.dark) .finance-link-btn {
  color: #60a5fa;
}
:global(.dark) .finance-link-btn.danger {
  color: #f87171;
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
.finance-tag.rose {
  color: #be123c;
  background: #f43f5e1a;
}
.finance-tag.muted {
  color: var(--muted);
  background: var(--soft);
}
:global(.dark) .finance-tag.green {
  color: #6ee7b7;
}
:global(.dark) .finance-tag.amber {
  color: #fcd34d;
}
:global(.dark) .finance-tag.rose {
  color: #fda4af;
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
</style>
