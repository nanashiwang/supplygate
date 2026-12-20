<template>
  <BaseDialog :show="true" :title="t(accountId ? 'supplierQuote.resubmitTitle' : 'pool.add')" :width="step === 1 ? 'wide' : 'extra-wide'" @close="close">
    <form id="supply-connection" class="space-y-5" autocomplete="off" @submit.prevent="proceed">
      <div class="steps" aria-live="polite">
        <span :class="{ current: step === 1 }"><i>1</i>{{ t('supply.connection') }}</span>
        <span class="h-px flex-1 bg-gray-200 dark:bg-dark-600" />
        <span :class="{ current: step === 2 }"><i>2</i>{{ t(privateMode ? 'supply.privateStatus' : 'supply.models') }}</span>
      </div>
      <fieldset v-if="step === 1" class="min-w-0 space-y-4" :disabled="saving">
        <div class="grid grid-cols-2 gap-2">
          <button v-for="item in kinds" :key="item.id" type="button" class="choice" :aria-pressed="kind === item.id" @click="changeKind(item.id)">
            <span class="flex items-center gap-2 text-sm font-semibold">
              <component :is="item.icon" :size="16" />{{ t('supply.' + item.id) }}
              <span v-if="item.id === 'oauth'" class="choice-tag">OAuth</span>
              <Check v-if="kind === item.id" :size="15" class="ml-auto" />
            </span>
            <span class="workspace-caption mt-1.5 block leading-5">{{ t(item.id === 'oauth' && discovery === 'loaded' && !providers.length ? 'supply.oauthDisabled' : 'supply.' + item.id + 'Hint') }}</span>
          </button>
        </div>
        <div v-if="isOAuth && !accountId" class="grid grid-cols-3 gap-2" role="group" :aria-label="t('supply.platform')">
          <button v-for="id in supportedPlatforms" :key="id" type="button" class="provider-choice"
            :data-provider="id" :aria-pressed="oauthPlatform === id" @click="chooseProvider(id)">
            <span class="flex flex-wrap items-center gap-1.5 text-sm font-medium">
              <PlatformIcon :platform="id" size="sm" />{{ platformName(id) }}
            </span>
            <span class="workspace-caption mt-1 block" :class="{ 'text-emerald-600': available(id) }">{{ providerLabel(id) }}</span>
          </button>
        </div>
        <div v-if="isOAuth && !canAuthorize" class="notice">
          <ShieldCheck :size="17" class="mt-0.5 shrink-0" />
          <div role="status">
            <p class="mb-1 font-semibold">{{ platformName(oauthPlatform) }} · {{ t('supply.oauth') }}</p>
            <p>{{ t(oauthStatusText, { platform: platformName(oauthPlatform) }) }}</p>
            <p v-if="privateMode" class="mt-1">{{ t(oauthPlatform === 'anthropic' ? 'supply.claudeShort' : 'supply.openaiShort') }}</p>
            <button v-if="oauthStatus === 'failed'" type="button" class="mt-2 underline" @click="loadProviders">{{ t('supply.oauthRetry') }}</button>
          </div>
        </div>
        <div v-else-if="privateMode" class="oauth-panel">
          <div class="flex items-center gap-2 text-sm font-semibold">
            <PlatformIcon :platform="oauthPlatform" /> {{ t('supply.linkMode.' + selectedMode) }}
          </div>
          <p class="workspace-caption mt-2 leading-5">{{ t('supply.linkExplain.' + selectedMode, { platform: platformName(oauthPlatform) }) }}</p>
          <label class="notice mt-4 cursor-pointer">
            <input v-model="oauthConsent" type="checkbox" required class="mt-0.5 shrink-0 accent-gray-900" />
            <span>{{ t(selectedMode === 'identity' ? 'supply.identityConsent' : 'supply.privateConsent') }}</span>
          </label>
        </div>
        <template v-else>
          <div class="grid grid-cols-[minmax(0,1fr)_100px] gap-3">
            <label>
              <span class="input-label">{{ t('supply.name') }}</span>
              <input v-model.trim="name" class="input" required maxlength="80" :placeholder="t('supply.nameHint')" />
            </label>
            <label>
              <span class="input-label">{{ t('supply.limit') }}</span>
              <input v-model.number="concurrency" class="input" type="number" required min="1" max="100" />
            </label>
          </div>
          <template v-if="isOAuth">
            <div class="oauth-panel">
              <div class="flex flex-wrap items-center gap-2 text-sm font-semibold">
                <PlatformIcon platform="gemini" /> Google · Gemini API
                <button v-if="grant" type="button" class="ml-auto text-xs font-normal underline" @click="discardGrant">
                  {{ t('supply.oauthChange') }}
                </button>
              </div>
              <label class="mt-3 block">
                <span class="input-label">{{ t('supply.oauthProject') }}</span>
                <input v-model.trim="project" :readonly="!!grant" class="input" required maxlength="30"
                  placeholder="my-gemini-project" autocomplete="off" spellcheck="false" />
              </label>
              <p v-if="!grant" class="workspace-caption mt-1">{{ t('supply.oauthProjectHint') }}</p>
              <p v-else class="mt-2 flex items-center gap-1.5 text-sm text-emerald-700 dark:text-emerald-300">
                <Check :size="16" />{{ t('supply.oauthReady') }}
              </p>
            </div>
            <div v-if="!grant" class="notice">
              <ShieldCheck :size="16" class="mt-0.5 shrink-0" />
              <div>
                <p>{{ t('supply.oauthExplain') }}</p>
                <label class="mt-2 flex cursor-pointer items-start gap-2 font-medium">
                  <input v-model="oauthConsent" type="checkbox" required class="mt-0.5 shrink-0 accent-gray-900" />
                  <span>{{ t('supply.oauthConsent') }}</span>
                </label>
              </div>
            </div>
          </template>
          <template v-else>
            <label class="block">
              <span class="input-label">{{ t('supply.platform') }}</span>
              <select v-model="apiPlatform" class="input">
                <option v-for="item in supportedPlatforms" :key="item" :value="item">{{ platformName(item) }}</option>
              </select>
            </label>
            <label class="block">
              <span class="input-label">{{ t('supply.endpoint') }}</span>
              <select v-model="baseUrl" class="input" required :disabled="!choices.length">
                <option v-for="item in choices" :key="item.base_url" :value="item.base_url">
                  {{ item.base_url }}{{ item.official ? ' · ' + t('supply.official') : '' }}
                </option>
              </select>
              <span class="workspace-caption mt-1 block">{{ t('supply.endpointHint') }}</span>
            </label>
            <label class="block">
              <span class="input-label">{{ t('supply.secret') }}</span>
              <input v-model.trim="secret" type="password" class="input" required autocomplete="new-password" minlength="8" maxlength="1024"
                :placeholder="t('supply.secretHint')" :disabled="!secure" spellcheck="false" />
            </label>
            <div :class="['notice', { warning: !secure }]">
              <ShieldCheck :size="16" class="mt-0.5 shrink-0" />
              <span>{{ t(secure ? 'supply.privacy' : 'supply.https') }}</span>
            </div>
          </template>
        </template>
      </fieldset>

      <fieldset v-else class="min-w-0 space-y-4" :disabled="saving">
        <div class="flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-sm">
          <PlatformIcon :platform="platform" /><b class="break-all">{{ name }}</b>
          <span class="workspace-caption break-all">{{ grant ? grant.project_id : baseUrl }}</span>
          <span v-if="grant" class="inline-flex items-center gap-1 text-xs font-medium text-emerald-700 dark:text-emerald-300" role="status">
            <Check :size="15" />{{ t('supply.oauthReady') }}
          </span>
        </div>
        <div>
          <label for="supply-model" class="input-label">{{ t('supplierQuote.supported') }}</label>
          <div class="flex gap-2">
            <input id="supply-model" v-model.trim="model" list="supply-models" class="input min-w-0 flex-1" :placeholder="t('supply.modelHint')"
              maxlength="128" @keydown.enter.prevent="addModel" />
            <datalist id="supply-models">
              <option v-for="id in availableModels" :key="id" :value="id" />
            </datalist>
            <button type="button" class="btn btn-secondary" :disabled="!model || rows.length >= 10" @click="addModel"><Plus />{{ t('supply.addModel') }}</button>
          </div>
          <div class="mt-2 flex flex-wrap gap-1.5">
            <button v-for="item in rows" :key="item.model" type="button" class="workspace-chip" :aria-label="t('supplierQuote.remove', { model: item.model })"
              @click="rows = rows.filter(row => row.model !== item.model)">
              <span class="break-all">{{ item.model }}</span><X :size="13" />
            </button>
          </div>
          <p v-if="!rows.length" class="workspace-caption">{{ t('supply.modelHelp') }}</p>
        </div>
        <section v-if="rows.length" class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h3 class="text-sm font-medium">{{ t('supplierQuote.heading') }} <span class="workspace-caption">USD / 1M tokens</span></h3>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="prefilling" @click="prefill">
              {{ t(prefilling ? 'common.loading' : 'supplierQuote.prefill') }}
            </button>
          </div>
          <SupplierPricingEditor v-model="rows" />
        </section>
        <label class="flex flex-wrap items-center gap-3 text-sm">
          {{ t('supply.expiry') }}
          <input v-model="expiry" class="input max-w-full sm:w-auto" type="datetime-local" />
        </label>
        <p v-if="grant" class="workspace-caption">{{ t('supply.oauthDeadline', { time: grantDeadline }) }}</p>
        <label class="notice cursor-pointer">
          <input v-model="authorized" required type="checkbox" class="mt-0.5 shrink-0 accent-gray-900" />
          <span>{{ t('supply.consent') }}</span>
        </label>
      </fieldset>
      <div v-if="error" role="alert" class="text-sm text-rose-600 dark:text-rose-400">{{ error }}</div>
    </form>
    <template #footer>
      <div class="flex items-center justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="step === 1 ? close() : back()">{{ t(step === 1 ? 'common.cancel' : 'supply.back') }}</button>
        <button v-if="isOAuth && !canAuthorize && oauthStatus !== 'loading'" type="button" class="btn btn-primary" @click="changeKind('api')">
          {{ t('supply.useApi') }}<ArrowRight />
        </button>
        <button v-else type="submit" form="supply-connection" class="btn btn-primary" :disabled="!canContinue">
          {{ t(actionLabel) }}<ArrowRight v-if="!saving" />
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRight, Check, Cloud, KeyRound, Plus, ShieldCheck, X } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import SupplierPricingEditor from '@/components/account/SupplierPricingEditor.vue'
import { supplierAPI, type SupplierAccountInput, type SupplyEndpoint, type SupplyKind, type SupplyOAuthGrant, type SupplyOAuthPlatform, type SupplyOAuthProvider } from '@/api/supplier'
import { useAppStore } from '@/stores'
import { beginSupplyOAuth, supplyCallbackURL, takeSupplyOAuthReturn } from '@/utils/supplyOAuth'
import { platformName } from '@/stores/workload'
import type { Account, AccountPlatform, ChannelModelPricing } from '@/types'
import { perTokenToMTok, settlementPricing, type SupplierPricingRow } from '@/utils/supplierPricing'

const props = defineProps<{
  account: Account | null
  initialPlatform: AccountPlatform | ''
  requestedProvider?: SupplyOAuthPlatform
  pricing?: ChannelModelPricing[]
}>()
const emit = defineEmits<{ close: []; submitted: [platform: AccountPlatform]; linked: [] }>()
const { t } = useI18n()
const app = useAppStore()
const kinds = [{ id: 'oauth', icon: Cloud }, { id: 'api', icon: KeyRound }] as const
const supportedPlatforms: SupplyOAuthPlatform[] = ['openai', 'anthropic', 'gemini']
const initial = props.account?.platform || props.initialPlatform || 'openai'
const secure = window.isSecureContext
const callback = takeSupplyOAuthReturn()
const draft = callback && callback.status !== 'invalid' ? callback.draft : undefined
const accountId = props.account?.id ?? draft?.accountId
const autoChoose = !callback && !props.account && !props.requestedProvider
const kind = ref<SupplyKind>(callback || props.requestedProvider || props.account?.type === 'oauth' || autoChoose ? 'oauth' : 'api')
let selectedManually = false
const isOAuth = computed(() => kind.value === 'oauth')
const preferred = props.requestedProvider ?? supportedPlatforms.find(id => id === initial) ?? 'openai'
const apiPlatform = ref<SupplyOAuthPlatform>(preferred)
const oauthPlatform = ref<SupplyOAuthPlatform>(draft?.platform ?? (accountId || draft ? 'gemini' : preferred))
const privateMode = computed(() => isOAuth.value && oauthPlatform.value !== 'gemini')
const platform = computed<AccountPlatform>(() => isOAuth.value ? oauthPlatform.value : apiPlatform.value)
const name = ref(draft?.name ?? props.account?.name ?? '')
const concurrency = ref(draft?.concurrency ?? props.account?.concurrency ?? 1)
const endpoints = ref<SupplyEndpoint[]>([])
const choices = computed(() => endpoints.value.filter(item => item.platform === apiPlatform.value))
const baseUrl = ref('')
const secret = ref('')
const project = ref(draft?.project ?? '')
const grant = ref<SupplyOAuthGrant>()
const grantDeadline = computed(() => grant.value ? new Date(grant.value.expires_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '')
const oauthConsent = ref(false)
const providers = ref<SupplyOAuthProvider[]>([])
const discovery = ref<'loading' | 'loaded' | 'failed'>('loading')
const provider = (id: SupplyOAuthPlatform) => providers.value.find(p => p.platform === id)
const available = (id: SupplyOAuthPlatform) => secure && provider(id)?.redirect_uri === supplyCallbackURL(id)
const selectedMode = computed(() => provider(oauthPlatform.value)?.mode ?? 'identity')
const oauthStatus = computed(() => {
  if (discovery.value !== 'loaded') return discovery.value
  if (!provider(oauthPlatform.value)) return 'disabled'
  return available(oauthPlatform.value) ? 'ready' : 'wrongOrigin'
})
function providerLabel(id: SupplyOAuthPlatform) {
  if (discovery.value === 'loading') return t('common.loading')
  if (discovery.value === 'failed') return t('supply.unknown')
  if (!available(id)) return t(provider(id) ? 'supply.siteMismatch' : 'supply.off')
  return id === 'gemini' ? t('supply.geminiProject') : t('supply.linkMode.' + (provider(id)?.mode ?? 'identity'))
}
const canAuthorize = computed(() => secure && oauthStatus.value === 'ready')
const oauthStatusText = computed(() => !secure ? 'supply.https' : ({
  loading: 'supply.oauthLoading', ready: 'supply.oauthReady', wrongOrigin: 'supply.oauthOrigin',
  disabled: 'supply.oauthUnavailable', failed: 'supply.oauthNetwork'
})[oauthStatus.value])
const model = ref('')
const models = ref<string[]>([])
const rows = ref<SupplierPricingRow[]>(draft?.rows ?? (props.account?.supported_models ?? []).map(id =>
  quote(id, props.pricing?.find(entry => entry.models.includes(id)))
))
const availableModels = computed(() => models.value.filter(id => !rows.value.some(row => row.model === id)))
const expiry = ref(draft?.expiry ?? '')
const authorized = ref(false)
const step = ref(1)
const error = ref('')
const saving = ref(false)
const prefilling = ref(false)
const canContinue = computed(() => {
  if (saving.value || prefilling.value || !secure) return false
  if (step.value === 2 && (!rows.value.length || !authorized.value)) return false
  if (!isOAuth.value) return !!baseUrl.value
  return canAuthorize.value && (!!grant.value || (oauthConsent.value && step.value === 1))
})
const actionLabel = computed(() => {
  if (saving.value) return step.value === 1 ? 'supply.oauthLoading' : 'supplierQuote.testing'
  if (step.value === 2) return 'supply.submit'
  if (privateMode.value) {
    if (oauthPlatform.value === 'openai') return 'supply.continueOpenAI'
    return selectedMode.value === 'identity' ? 'supply.continueClaudeIdentity' : 'supply.continueClaude'
  }
  return isOAuth.value && !grant.value ? 'supply.oauthStart' : 'supply.next'
})
let expiredTimer: ReturnType<typeof setTimeout> | undefined
let unmounted = false

watch(choices, options => { baseUrl.value = options[0]?.base_url ?? '' })
watch([baseUrl, kind], () => {
  secret.value = ''
  authorized.value = false
})
watch(project, () => { oauthConsent.value = false })
watch(platform, () => {
  rows.value = []
  models.value = []
  model.value = ''
})

function discardGrant() {
  clearTimeout(expiredTimer)
  if (grant.value) void supplierAPI.cancelOAuth(grant.value.grant_id).catch(() => {})
  grant.value = undefined
  oauthConsent.value = false
  authorized.value = false
}

function changeKind(next: SupplyKind) {
  if (saving.value) return
  selectedManually = true
  if (next === kind.value) return
  discardGrant()
  error.value = ''
  if (next === 'api' && isOAuth.value) apiPlatform.value = oauthPlatform.value
  kind.value = next
}

function chooseProvider(id: SupplyOAuthPlatform) {
  if (saving.value || accountId) return
  selectedManually = true
  if (id === oauthPlatform.value) return
  discardGrant()
  project.value = ''
  error.value = ''
  oauthPlatform.value = id
}

async function loadProviders() {
  discovery.value = 'loading'
  try {
    providers.value = await supplierAPI.oauthProviders()
    discovery.value = 'loaded'
    if (autoChoose && !selectedManually && !available(oauthPlatform.value)) {
      const first = supportedPlatforms.find(available)
      if (first) oauthPlatform.value = first
    }
  } catch {
    discovery.value = 'failed'
  }
}

function expired() {
  discardGrant()
  step.value = 1
  error.value = t('supply.oauthInvalid')
}

async function resumeOAuth() {
  if (!callback) return
  if (callback.status !== 'complete') {
    error.value = t(callback.status === 'cancelled' ? 'supply.oauthCancelled' : 'supply.oauthInvalid')
    return
  }
  try {
    if (!canAuthorize.value) return
    if (oauthPlatform.value !== 'gemini') {
      const link = await supplierAPI.completePersonalOAuth(oauthPlatform.value, callback.state, callback.code, callback.issuer)
      if (unmounted) return
      app.showSuccess(t(link.status === 'identity' ? 'supply.identityDone' : 'supply.privateDone'))
      emit('linked')
      return
    }
    const result = await supplierAPI.completeOAuth(callback.state, callback.code)
    grant.value = result
    if (unmounted || result.project_id !== project.value) return expired()
    const remaining = Date.parse(result.expires_at) - Date.now()
    if (!(remaining > 0)) return expired()
    expiredTimer = setTimeout(() => { if (!saving.value) expired() }, remaining)
    showModels()
  } catch {
    error.value = t('supply.oauthFailed')
  } finally {
    callback.code = ''
  }
}

onMounted(async () => {
  saving.value = !!callback
  void supplierAPI.endpoints().then(data => { endpoints.value = data }).catch(() => {
    if (!isOAuth.value) error.value = t('workspace.loadFailed')
  })
  await loadProviders()
  if (autoChoose && !selectedManually && (!canAuthorize.value || (props.initialPlatform && !available(preferred)))) kind.value = 'api'
  if (!unmounted) await resumeOAuth()
  saving.value = false
})
onBeforeUnmount(() => {
  unmounted = true
  secret.value = ''
  discardGrant()
})

function quote(id: string, price?: ChannelModelPricing): SupplierPricingRow {
  return {
    model: id,
    input_mtok: perTokenToMTok(price?.input_price),
    output_mtok: perTokenToMTok(price?.output_price),
    cache_write_mtok: perTokenToMTok(price?.cache_write_price),
    cache_read_mtok: perTokenToMTok(price?.cache_read_price),
    image_output_mtok: perTokenToMTok(price?.image_output_price)
  }
}

function addModel() {
  if (!/^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$/.test(model.value) || rows.value.length >= 10) {
    error.value = t('supply.invalidModel')
    return
  }
  if (!rows.value.some(row => row.model === model.value)) rows.value.push(quote(model.value))
  error.value = model.value = ''
}

async function prefill() {
  prefilling.value = true
  error.value = ''
  try {
    const pricing = await Promise.all(rows.value.map(async row => quote(row.model, await supplierAPI.modelPricing(row.model))))
    const missing = pricing.some(row => !row.input_mtok && !row.output_mtok && !row.image_output_mtok)
    rows.value = rows.value.map(row => {
      const rate = pricing.find(price => price.model === row.model)
      if (!rate) return row
      return {
        ...row,
        input_mtok: row.input_mtok ?? rate.input_mtok,
        output_mtok: row.output_mtok ?? rate.output_mtok,
        cache_read_mtok: row.cache_read_mtok ?? rate.cache_read_mtok,
        cache_write_mtok: row.cache_write_mtok ?? rate.cache_write_mtok,
        image_output_mtok: row.image_output_mtok ?? rate.image_output_mtok
      }
    })
    if (missing) error.value = t('supply.manualPrice')
  } catch {
    error.value = t('supplierQuote.pricesFailed')
  } finally {
    prefilling.value = false
  }
}

function back() {
  step.value = 1
  error.value = ''
  authorized.value = false
}
function close() {
  if (saving.value) return
  secret.value = ''
  emit('close')
}

function showModels() {
  step.value = 2
  const current = platform.value
  supplierAPI.listModels(current, isOAuth.value ? 'oauth' : 'apikey').then(items => {
    if (platform.value === current) models.value = items
  }).catch(() => { models.value = [] })
}

async function startAuthorization() {
  if (oauthPlatform.value !== 'gemini') {
    saving.value = true
    try {
      const start = await supplierAPI.startPersonalOAuth(oauthPlatform.value)
      if (!unmounted) beginSupplyOAuth(start, {
        platform: oauthPlatform.value, name: '', concurrency: 1, project: '', rows: [], expiry: ''
      })
    } catch (cause) {
      error.value = t((cause as { reason?: string }).reason === 'OAUTH_LINK_CHANGED' ? 'supply.alreadyLinked' : 'supply.oauthFailed')
    } finally {
      saving.value = false
    }
    return
  }
  if (!/^[a-z][a-z0-9-]{4,28}[a-z0-9]$/.test(project.value)) {
    error.value = t('supply.oauthProjectError')
    return
  }
  saving.value = true
  try {
    const start = await supplierAPI.startOAuth(project.value)
    if (!unmounted) beginSupplyOAuth(start, {
      accountId, name: name.value, concurrency: concurrency.value, project: project.value, rows: rows.value, expiry: expiry.value
    })
  } catch {
    error.value = t('supply.oauthFailed')
  } finally {
    saving.value = false
  }
}

async function proceed() {
  if (!canContinue.value || (!privateMode.value && !name.value) || (!isOAuth.value && !secret.value)) return
  error.value = ''
  if (step.value === 1) {
    if (isOAuth.value && !grant.value) return startAuthorization()
    showModels()
    return
  }
  if (isOAuth.value && (!grant.value || Date.parse(grant.value.expires_at) <= Date.now())) return expired()
  if (!authorized.value || prefilling.value || !rows.value.length) return
  if (model.value) {
    error.value = t('supply.unadded')
    return
  }
  const expiresAt = expiry.value ? Math.floor(Date.parse(expiry.value) / 1000) : null
  if (expiresAt !== null && (!Number.isFinite(expiresAt) || expiresAt <= Date.now() / 1000)) {
    error.value = t('supply.invalidExpiry')
    return
  }
  saving.value = true
  try {
    const payload: SupplierAccountInput = {
      authorized: true, name: name.value, connection_kind: kind.value,
      platform: platform.value, concurrency: concurrency.value,
      ...(grant.value
        ? { type: 'oauth', oauth_grant_id: grant.value.grant_id }
        : { type: 'apikey', credentials: { api_key: secret.value, base_url: baseUrl.value } }),
      supported_models: rows.value.map(row => row.model),
      settlement_pricing: settlementPricing(rows.value, platform.value, t),
      expires_at: expiresAt
    }
    const id = accountId
    const test = id ? await supplierAPI.testAccountUpdate(id, payload) : await supplierAPI.testAccount(payload)
    if (!test.test_token) throw new Error(t('supply.submitFailed'))
    payload.test_token = test.test_token
    if (id) await supplierAPI.updateAccount(id, payload)
    else await supplierAPI.createAccount(payload)
    grant.value = undefined
    clearTimeout(expiredTimer)
    secret.value = ''
    app.showSuccess(t(id ? 'supplierQuote.resubmitted' : 'supplierQuote.created'))
    emit('submitted', platform.value)
  } catch (cause) {
    const { message, reason } = cause as { message?: string; reason?: string }
    if (grant.value && (reason === 'SUPPLY_OAUTH_EXPIRED' || Date.parse(grant.value.expires_at) <= Date.now())) return expired()
    const hidden = grant.value?.grant_id || secret.value
    error.value = message && !message.includes(hidden) ? message : t('supply.submitFailed')
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.steps, .steps span, .notice { display: flex; align-items: center; gap: 9px; }
.steps { font-size: 13px; color: var(--muted); }
.steps i { display: grid; place-items: center; height: 21px; width: 21px; border-radius: 50%; font-size: 12px; font-style: normal; background: var(--soft); }
.steps .current { color: var(--ink); font-weight: 600; }
.steps .current i { background: #18181b; color: white; }
.choice-tag { font-size: 10px; font-weight: 500; color: var(--muted); }
.oauth-panel { padding: 14px; border: 1px solid var(--line); border-radius: 12px; }
.choice { min-width: 0; border: 1px solid var(--line); border-radius: 12px; text-align: left; padding: 13px; }
.choice > span:first-child { display: flex; flex-wrap: wrap; }
@media (max-width: 480px) {
  .choice { padding: 10px; }
  .choice-tag { display: none; }
}
.provider-choice { min-width: 0; padding: 12px; border: 1px solid var(--line); border-radius: 10px; text-align: left; }
.provider-choice:hover { background: var(--soft); }
@media (max-width: 480px) {
  .provider-choice { padding: 10px 6px; }
  .provider-choice > span { justify-content: center; text-align: center; font-size: 12px; }
  .provider-choice > span:last-child { font-size: 11px; }
}
.provider-choice[aria-pressed=true], .choice[aria-pressed=true] { border-color: currentColor; background: var(--soft); }
.notice { align-items: flex-start; border-radius: 10px; padding: 12px; color: var(--muted); background: var(--soft); line-height: 1.65; font-size: 12px; }
.warning { background: #fffbeb; color: #92400e; }
</style>
