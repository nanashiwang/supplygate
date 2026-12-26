<template>
  <BaseDialog :show="true" :title="t(reverifyId ? 'supply.reverify' : renewing ? 'pool.reauthorize' : accountId ? 'supplierQuote.resubmitTitle' : 'pool.add')" :width="step === 1 ? 'wide' : 'extra-wide'" @close="close">
    <form id="supply-connection" class="space-y-5" autocomplete="off" @submit.prevent="proceed">
      <div class="steps" aria-live="polite">
        <span :class="{ current: step === 1 }"><i>1</i>{{ t('supply.connection') }}</span>
        <span class="h-px flex-1 bg-gray-200 dark:bg-dark-600" />
        <span :class="{ current: step === 2 }"><i>2</i>{{ t(isOAuth ? 'supply.privateStatus' : 'supply.models') }}</span>
      </div>
      <fieldset v-if="step === 1" class="min-w-0 space-y-4" :disabled="saving">
        <div v-if="!accountId && !reverifyId && !identityOnly" class="grid grid-cols-2 gap-2">
          <button v-for="item in kinds" :key="item.id" type="button" class="choice" :aria-pressed="kind === item.id" @click="changeKind(item.id)">
            <span class="flex items-center gap-2 text-sm font-semibold">
              <component :is="item.icon" :size="16" />{{ t('supply.' + item.id) }}
              <span v-if="item.id === 'oauth'" class="choice-tag">OAuth</span>
              <Check v-if="kind === item.id" :size="15" class="ml-auto" />
            </span>
            <span class="workspace-caption mt-1.5 block leading-5">{{ t(item.id === 'oauth' && discovery === 'loaded' && !providers.length ? 'supply.oauthDisabled' : 'supply.' + item.id + 'Hint') }}</span>
          </button>
        </div>
        <div v-if="isOAuth" class="grid grid-cols-3 gap-2" role="group" :aria-label="t('supply.platform')">
          <button v-for="id in supportedPlatforms" :key="id" type="button" class="provider-choice"
            :disabled="!!reverifyId && id !== oauthPlatform" :data-provider="id" :aria-pressed="oauthPlatform === id" @click="chooseProvider(id)">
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
            <button v-if="oauthStatus === 'failed'" type="button" class="mt-2 underline" @click="loadProviders">{{ t('supply.oauthRetry') }}</button>
          </div>
        </div>
        <div v-else-if="isOAuth" class="oauth-panel">
          <div class="flex items-center gap-2 text-sm font-semibold">
            <PlatformIcon :platform="oauthPlatform" /> {{ t('supply.linkMode.identity') }}
          </div>
          <p class="workspace-caption mt-2 leading-5">{{ t('supply.linkExplain', { platform: oauthPlatform === 'gemini' ? 'Google' : platformName(oauthPlatform) }) }}</p>
          <label class="notice mt-4 cursor-pointer">
            <input v-model="oauthConsent" type="checkbox" required class="mt-0.5 shrink-0 accent-gray-900" />
            <span>{{ t('supply.identityConsent') }}</span>
          </label>
        </div>
        <template v-else>
          <label class="block">
            <span class="input-label">{{ t('supply.name') }}</span>
            <input v-model.trim="name" :disabled="renewing" class="input" required maxlength="80" :placeholder="t('supply.nameHint')" />
          </label>
          <label class="block">
            <span class="input-label">{{ t('supply.platform') }}</span>
            <select v-model="apiPlatform" :disabled="renewing" class="input">
              <option v-for="item in supportedPlatforms" :key="item" :value="item">{{ platformName(item) }}</option>
            </select>
          </label>
          <label class="block">
            <span class="input-label">{{ t('supply.endpoint') }}</span>
            <select v-model="baseUrl" class="input" required :disabled="!choices.length">
              <option v-for="item in choices" :key="item.base_url" :value="item.base_url">
                {{ formatSupplyEndpointLabel(item) }}{{ item.official ? ' · ' + t('supply.official') : '' }}
              </option>
            </select>
            <span class="workspace-caption mt-1 block">{{ t('supply.endpointHint') }}</span>
          </label>
          <label v-if="isAzureBaseUrl" class="block">
            <span class="input-label">{{ t('market.supplyForm.azureEndpointLabel') }}</span>
            <input
              v-model.trim="azureEndpoint"
              type="url"
              class="input font-mono text-xs"
              required
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              :disabled="!secure || (renewing && !!account?.supply_base_url)"
              :placeholder="t(azurePlatform === 'anthropic' ? 'market.supplyForm.azureEndpointAnthropicPlaceholder' : 'market.supplyForm.azureEndpointOpenAIPlaceholder')"
            />
            <span v-if="renewing && account?.supply_base_url" class="workspace-caption mt-1 block">
              {{ t('market.supplyForm.azureRenewLocked') }}
            </span>
            <span v-else-if="azureEndpointResult.ok" class="mt-1 block text-xs text-emerald-700 dark:text-emerald-400">
              {{ t('market.supplyForm.azureNormalizedPreview', { url: azureEndpointResult.normalized }) }}
            </span>
            <span v-else-if="azureEndpoint.trim()" role="alert" class="mt-1 block text-xs text-rose-600 dark:text-rose-400">
              {{ azureEndpointErrorText(azureEndpointResult.reason) }}
            </span>
            <span v-else class="workspace-caption mt-1 block leading-5">
              {{ t(azurePlatform === 'anthropic' ? 'market.supplyForm.azureAnthropicGuide' : 'market.supplyForm.azureOpenAIGuide') }}
            </span>
          </label>
          <label class="block">
            <span class="input-label">{{ t('supply.secret') }}</span>
            <input v-model.trim="secret" type="password" class="input" required autocomplete="new-password" minlength="8" maxlength="1024"
              :placeholder="t('supply.secretHint')" :disabled="!secure" spellcheck="false" />
          </label>
          <SupplyProxyConfig
            v-model="proxyConfig"
            :existing-meta="existingProxyMeta"
            :disabled="saving || !secure"
            id-prefix="legacy-supply"
          />
          <div :class="['notice', { warning: !secure }]">
            <ShieldCheck :size="16" class="mt-0.5 shrink-0" />
            <span>{{ t(secure ? 'supply.privacy' : 'supply.https') }}</span>
          </div>
        </template>
      </fieldset>

      <fieldset v-else class="min-w-0 space-y-4" :disabled="saving">
        <div class="flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-sm">
          <PlatformIcon :platform="platform" /><b class="break-all">{{ name }}</b>
          <span class="workspace-caption break-all">{{ resolvedBaseUrl }}</span>
        </div>
        <div>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <label for="supply-model" class="input-label mb-0">
              {{ t('supplierQuote.supported') }}
              <span class="workspace-caption ml-1">({{ selectedModels.length }}/50)</span>
            </label>
            <div class="flex items-center gap-2 text-xs">
              <button
                v-if="availableModels.length && selectedModels.length < 50"
                type="button"
                class="text-primary-600 hover:underline dark:text-primary-400"
                @click="selectRecommendedModels"
              >
                {{ t('supply.recommended') }}
              </button>
              <button
                v-if="selectedModels.length"
                type="button"
                class="text-gray-500 hover:underline dark:text-dark-400"
                @click="selectedModels = []"
              >
                {{ t('supply.clearSelected') }}
              </button>
            </div>
          </div>
          <div class="mt-1.5 flex gap-2">
            <input
              id="supply-model"
              v-model.trim="model"
              list="supply-models"
              class="input min-w-0 flex-1"
              :placeholder="t('supply.modelHint')"
              maxlength="128"
              @keydown.enter.prevent="addModel"
            />
            <datalist id="supply-models">
              <option v-for="id in availableModels" :key="id" :value="id" />
            </datalist>
            <button type="button" class="btn btn-secondary" :disabled="!model || selectedModels.length >= 50" @click="addModel">
              <Plus />{{ t('supply.addModel') }}
            </button>
          </div>
          <div v-if="suggestedModels.length" class="mt-2 space-y-1">
            <span class="workspace-caption block">{{ t('supply.quickModels') }}</span>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="id in suggestedModels"
                :key="id"
                type="button"
                class="suggest-chip"
                :disabled="selectedModels.length >= 50"
                @click="quickAddModel(id)"
              >
                + {{ id }}
              </button>
            </div>
          </div>
          <div class="mt-2 flex flex-wrap gap-1.5">
            <button
              v-for="id in selectedModels"
              :key="id"
              type="button"
              class="workspace-chip"
              :aria-label="t('supplierQuote.remove', { model: id })"
              @click="selectedModels = selectedModels.filter(item => item !== id)"
            >
              <span class="break-all">{{ id }}</span><X :size="13" />
            </button>
          </div>
          <p class="workspace-caption mt-1.5">{{ t('supply.modelHelp') }}</p>
        </div>

        <section class="space-y-2 rounded-lg border p-3 text-sm">
          <strong>{{ t('pool.platformUnifiedPrice') }}</strong>
          <SupplierRates :rules="pricing" :platform="platform" :models="selectedModels" />
          <p class="workspace-caption">{{ t(renewing ? 'supply.renewHint' : 'supply.rateHint') }}</p>
        </section>
        <label class="flex flex-wrap items-center gap-3 text-sm">
          {{ t(renewing && account?.expires_at ? 'supply.renewUntil' : 'supply.expiry') }}
          <input v-model="expiry" :required="renewing && !!account?.expires_at" class="input max-w-full sm:w-auto" type="datetime-local" />
        </label>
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
        <button type="submit" form="supply-connection" class="btn btn-primary" :disabled="!canContinue">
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
import SupplierRates from './SupplierRates.vue'
import SupplyProxyConfig from './SupplyProxyConfig.vue'
import { supplierAPI, type SupplierAccountInput, type SupplyEndpoint, type SupplyKind, type SupplyOAuthPlatform, type SupplyOAuthProvider } from '@/api/supplier'
import { useAppStore } from '@/stores'
import { beginSupplyOAuth, supplyCallbackURL, takeSupplyOAuthReturn } from '@/utils/supplyOAuth'
import {
  buildSupplierProxyPayload,
  createDefaultProxyConfig,
  isProxyConfigReady,
  readAccountProxyMeta,
  type SupplyProxyConfigValue
} from '@/utils/supplyProxy'
import {
  formatSupplyEndpointLabel,
  isAzureEndpointTemplate,
  isAzureResourceUrl,
  normalizeAzureEndpointInput,
  type AzurePlatform
} from '@/utils/supplyAzure'
import { platformName } from '@/stores/workload'
import type { Account, AccountPlatform, ChannelModelPricing } from '@/types'

const props = defineProps<{
  account: Account | null
  initialPlatform: AccountPlatform | ''
  requestedProvider?: SupplyOAuthPlatform
  reverifyId?: number
  identityOnly?: boolean
}>()
const emit = defineEmits<{ close: []; submitted: [platform: AccountPlatform]; linked: [] }>()
const { t } = useI18n()
const app = useAppStore()
const kinds = [{ id: 'oauth', icon: Cloud }, { id: 'api', icon: KeyRound }] as const
const supportedPlatforms: SupplyOAuthPlatform[] = ['openai', 'anthropic', 'gemini']
const initial = props.account?.platform || props.initialPlatform || 'openai'
const secure = window.isSecureContext
const callback = takeSupplyOAuthReturn()
const accountId = props.account?.id
const renewing = props.account?.approval_status === 'approved'
const pricing = ref<ChannelModelPricing[] | null>(null)
const autoChoose = !props.identityOnly && !callback && !props.account && !props.requestedProvider && !props.initialPlatform
const kind = ref<SupplyKind>(accountId ? 'api' : 'oauth')
let selectedManually = false
const isOAuth = computed(() => kind.value === 'oauth')
const preferred = props.requestedProvider ?? supportedPlatforms.find(id => id === initial) ?? 'openai'
const apiPlatform = ref<SupplyOAuthPlatform>(preferred)
const oauthPlatform = ref<SupplyOAuthPlatform>(callback && callback.status !== 'invalid' ? callback.platform : preferred)
const platform = computed<AccountPlatform>(() => isOAuth.value ? oauthPlatform.value : apiPlatform.value)
const name = ref(props.account?.name ?? '')
const endpoints = ref<SupplyEndpoint[]>([])
const choices = computed(() => endpoints.value.filter(item => item.platform === apiPlatform.value))
const baseUrl = ref('')
const isAzureBaseUrl = computed(() => isAzureEndpointTemplate(baseUrl.value))
const azurePlatform = computed<AzurePlatform>(() => apiPlatform.value === 'anthropic' ? 'anthropic' : 'openai')
const azureEndpoint = ref(props.account?.supply_base_url && isAzureResourceUrl(props.account.supply_base_url) ? props.account.supply_base_url : '')
const azureEndpointResult = computed(() => normalizeAzureEndpointInput(azureEndpoint.value, azurePlatform.value))
const resolvedBaseUrl = computed(() => isAzureBaseUrl.value
  ? (azureEndpointResult.value.ok ? azureEndpointResult.value.normalized : '')
  : baseUrl.value)
const secret = ref('')
const oauthConsent = ref(false)
const providers = ref<SupplyOAuthProvider[]>([])
const discovery = ref<'loading' | 'loaded' | 'failed'>('loading')
const provider = (id: SupplyOAuthPlatform) => providers.value.find(p => p.platform === id)
const available = (id: SupplyOAuthPlatform) => secure && provider(id)?.redirect_uri === supplyCallbackURL(id)
const oauthStatus = computed(() => {
  if (discovery.value !== 'loaded') return discovery.value
  if (!provider(oauthPlatform.value)) return 'disabled'
  return available(oauthPlatform.value) ? 'ready' : 'wrongOrigin'
})
function providerLabel(id: SupplyOAuthPlatform) {
  if (discovery.value === 'loading') return t('common.loading')
  if (discovery.value === 'failed') return t('supply.unknown')
  if (!available(id)) return t(provider(id) ? 'supply.siteMismatch' : 'supply.off')
  return t('supply.oauthAvailable')
}
const canAuthorize = computed(() => secure && oauthStatus.value === 'ready')
const oauthStatusText = computed(() => !secure ? 'supply.https' : ({
  loading: 'supply.oauthLoading', ready: 'supply.oauthReady', wrongOrigin: 'supply.oauthOrigin',
  disabled: 'supply.oauthUnavailable', failed: 'supply.oauthNetwork'
})[oauthStatus.value])
const model = ref('')
const models = ref<string[]>([])
const selectedModels = ref<string[]>([...(props.account?.supported_models ?? [])])
const availableModels = computed(() => models.value.filter(id => !selectedModels.value.includes(id)))
const suggestedModels = computed(() => availableModels.value.slice(0, 8))
const expiry = ref('')
const existingProxyMeta = computed(() => readAccountProxyMeta(props.account?.extra))
const proxyConfig = ref<SupplyProxyConfigValue>(createDefaultProxyConfig(existingProxyMeta.value ? 'keep' : 'system'))
const authorized = ref(false)
const step = ref(1)
const error = ref('')
const saving = ref(false)
const canContinue = computed(() => {
  if (saving.value || !secure) return false
  if (step.value === 2 && (!selectedModels.value.length || !authorized.value)) return false
  if (!isOAuth.value) return !!resolvedBaseUrl.value && isProxyConfigReady(proxyConfig.value)
  return canAuthorize.value && oauthConsent.value && step.value === 1
})

function azureEndpointErrorText(reason?: 'empty' | 'https' | 'host' | 'invalid') {
  if (reason === 'https') return t('market.supplyForm.azureErrorHttps')
  if (reason === 'host') {
    return t(azurePlatform.value === 'anthropic' ? 'market.supplyForm.azureErrorHostAnthropic' : 'market.supplyForm.azureErrorHostOpenAI')
  }
  return t('market.supplyForm.azureErrorInvalid')
}
const actionLabel = computed(() => {
  if (saving.value) return step.value === 1 ? 'supply.oauthLoading' : 'supplierQuote.testing'
  if (step.value === 2) return renewing ? 'pool.reauthorize' : 'supply.submit'
  if (!isOAuth.value) return 'supply.next'
  return { openai: 'supply.continueOpenAI', anthropic: 'supply.continueClaudeIdentity', gemini: 'supply.continueGoogle' }[oauthPlatform.value]
})
let unmounted = false

watch(choices, options => {
  if (props.account?.supply_base_url && isAzureResourceUrl(props.account.supply_base_url)) {
    const azureChoice = options.find(item => isAzureEndpointTemplate(item.base_url))
    if (azureChoice) {
      baseUrl.value = azureChoice.base_url
      return
    }
  }
  baseUrl.value = options[0]?.base_url ?? ''
})
watch([baseUrl, kind], () => {
  secret.value = ''
  authorized.value = false
})
watch(platform, () => {
  selectedModels.value = []
  models.value = []
  model.value = ''
})

function changeKind(next: SupplyKind) {
  if (saving.value || accountId || props.reverifyId || props.identityOnly) return
  selectedManually = true
  if (next === kind.value) return
  oauthConsent.value = false
  error.value = ''
  if (next === 'api' && isOAuth.value) apiPlatform.value = oauthPlatform.value
  kind.value = next
}

function chooseProvider(id: SupplyOAuthPlatform) {
  if (saving.value || accountId || props.reverifyId) return
  selectedManually = true
  if (id === oauthPlatform.value) return
  oauthConsent.value = false
  error.value = ''
  oauthPlatform.value = id
}

async function loadProviders() {
  discovery.value = 'loading'
  try {
    providers.value = (await supplierAPI.oauthProviders()).filter(p => p.mode === 'identity')
    discovery.value = 'loaded'
    if (autoChoose && !selectedManually && !available(oauthPlatform.value)) {
      const first = supportedPlatforms.find(available)
      if (first) oauthPlatform.value = first
    }
  } catch {
    discovery.value = 'failed'
  }
}

async function resumeOAuth() {
  if (!callback) return
  if (callback.status !== 'complete') {
    if (callback.status === 'cancelled') {
      // The server also expires abandoned tabs after five minutes.
      void supplierAPI.cancelPersonalOAuth(callback.platform, callback.session, callback.state).catch(() => {})
      callback.session = ''
    }
    error.value = t(callback.status === 'cancelled' ? 'supply.oauthCancelled' : 'supply.oauthInvalid')
    return
  }
  try {
    if (!canAuthorize.value) {
      error.value = t('supply.oauthFailed')
      return
    }
    const link = await supplierAPI.completePersonalOAuth(callback.platform, callback.session, callback.state, callback.code, callback.issuer)
    if (unmounted) return
    if (link.mode !== 'identity' || link.status !== 'identity' || link.platform !== callback.platform) throw new Error()
    app.showSuccess(t('supply.identityDone'))
    emit('linked')
  } catch {
    error.value = t('supply.oauthFailed')
  } finally {
    callback.code = callback.session = ''
  }
}

onMounted(async () => {
  saving.value = !!callback
  void supplierAPI.defaultPricing().then(data => { pricing.value = data }).catch(() => { pricing.value = null })
  void supplierAPI.endpoints().then(data => { endpoints.value = data }).catch(() => {
    if (!isOAuth.value) error.value = t('workspace.loadFailed')
  })
  await loadProviders()
  if (!unmounted) await resumeOAuth()
  saving.value = false
})
onBeforeUnmount(() => {
  unmounted = true
  secret.value = ''
  proxyConfig.value.password = ''
  oauthConsent.value = false
})

function addModel() {
  if (!/^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$/.test(model.value) || selectedModels.value.length >= 50) {
    error.value = t('supply.invalidModel')
    return
  }
  if (!selectedModels.value.includes(model.value)) selectedModels.value.push(model.value)
  error.value = model.value = ''
}

function quickAddModel(id: string) {
  if (selectedModels.value.length >= 50 || selectedModels.value.includes(id)) return
  selectedModels.value.push(id)
  error.value = ''
}

function selectRecommendedModels() {
  for (const id of models.value) {
    if (selectedModels.value.length >= 50) break
    if (!selectedModels.value.includes(id)) selectedModels.value.push(id)
  }
  error.value = ''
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
  const acctType = 'apikey'
  supplierAPI.listModels(current, acctType).then(items => {
    if (platform.value !== current) return
    models.value = items
    if (!accountId && selectedModels.value.length === 0 && items.length > 0) {
      selectedModels.value = items.slice(0, 6)
    }
  }).catch(() => { models.value = [] })
}

async function startAuthorization() {
  saving.value = true
  try {
    const start = props.reverifyId
      ? await supplierAPI.startPersonalOAuth(oauthPlatform.value, props.reverifyId)
      : await supplierAPI.startPersonalOAuth(oauthPlatform.value)
    if (!unmounted) beginSupplyOAuth(start, oauthPlatform.value)
  } catch (cause) {
    error.value = t((cause as { reason?: string }).reason === 'OAUTH_LINK_CHANGED' ? 'supply.alreadyLinked' : 'supply.oauthFailed')
  } finally {
    saving.value = false
  }
}

async function proceed() {
  if (!canContinue.value) return
  error.value = ''
  if (isOAuth.value) return startAuthorization()
  if (!name.value || !secret.value) return
  if (step.value === 1) return showModels()
  if (!authorized.value || !selectedModels.value.length) return
  if (model.value) {
    error.value = t('supply.unadded')
    return
  }
  const expiresAt = expiry.value ? Math.floor(Date.parse(expiry.value) / 1000) : null
  if ((renewing && props.account?.expires_at && !expiresAt) || (expiresAt !== null && (!Number.isFinite(expiresAt) || expiresAt <= Date.now() / 1000))) {
    error.value = t('supply.invalidExpiry')
    return
  }
  saving.value = true
  try {
    const proxyPayload = buildSupplierProxyPayload(proxyConfig.value)
    if (!proxyPayload) {
      error.value = t('supplyProxy.incomplete')
      return
    }
    const payload: SupplierAccountInput = {
      authorized: true, name: name.value, connection_kind: 'api',
      platform: platform.value,
      type: 'apikey', credentials: { api_key: secret.value, base_url: resolvedBaseUrl.value },
      supported_models: [...selectedModels.value],
      expires_at: expiresAt,
      ...proxyPayload
    }
    const id = accountId
    const test = id ? await supplierAPI.testAccountUpdate(id, payload) : await supplierAPI.testAccount(payload)
    if (!test.test_token) throw new Error(t('supply.submitFailed'))
    payload.test_token = test.test_token
    if (id) await supplierAPI.updateAccount(id, payload)
    else await supplierAPI.createAccount(payload)
    secret.value = ''
    proxyConfig.value.password = ''
    app.showSuccess(t(renewing ? 'supply.renewed' : id ? 'supplierQuote.resubmitted' : 'supplierQuote.created'))
    emit('submitted', platform.value)
  } catch (cause) {
    const { message } = cause as { message?: string }
    const proxySecret = proxyConfig.value.password
    error.value = message && !message.includes(secret.value) && (!proxySecret || !message.includes(proxySecret))
      ? message
      : t('supply.submitFailed')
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
