<template>
  <BaseDialog :show="true" :title="t('market.' + quote.mode) + ' · ' + quote.channel" @close="close">
    <form id="quoted-supply" class="space-y-4 text-sm" autocomplete="off" @submit.prevent="submit">
      <p v-if="!secure" role="alert" class="text-rose-600">{{ t('supply.https') }}</p>
      <fieldset :disabled="busy || !secure" class="min-w-0 space-y-4">
        <div class="rounded-lg bg-gray-50 px-3 py-2 dark:bg-dark-800">
          <p v-if="rate" class="mb-2 flex justify-between font-medium">
            {{ t('market.discount') }} <span class="tabular-nums">{{ subscriptionPercent(rate) }}</span>
          </p>
          <p class="workspace-caption">{{ t('market.destination') }}</p>
          <p class="mt-1 break-all font-mono text-xs">{{ isAzureQuote ? (azureEndpointResult.ok ? azureEndpointResult.normalized : quote.base_url) : quote.base_url }}</p>
        </div>
        <template v-if="needsGrant">
          <label class="block">{{ t('market.projectID') }}
            <input v-model.trim="project" required class="input mt-1" pattern="[a-z][a-z0-9\-]{4,28}[a-z0-9]" placeholder="example-project">
          </label>
          <label class="flex items-start gap-2 text-xs leading-5">
            <input v-model="consent" class="mt-1 rounded" type="checkbox" required>{{ t('market.consent') }}
          </label>
        </template>
        <template v-else>
          <p v-if="grant" class="text-emerald-700 dark:text-emerald-400">{{ t('market.project') }} · {{ grant.project_id }}</p>
          <label class="block">{{ t('market.name') }}
            <input v-model.trim="name" class="input mt-1" :disabled="renewing" maxlength="80" required>
          </label>
          <GeminiSupplyAuthorization v-if="quote.auth === 'gemini_oauth'" v-model="geminiGrant" :channel="quote.channel" />
          <label v-if="isAzureQuote && quote.auth === 'key'" class="block">{{ t('market.supplyForm.azureEndpointLabel') }}
            <input
              v-model.trim="azureEndpoint"
              type="url"
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              class="input mt-1 font-mono text-xs"
              :disabled="renewing && !!account?.supply_base_url"
              :placeholder="t(azurePlatform === 'anthropic' ? 'market.supplyForm.azureEndpointAnthropicPlaceholder' : 'market.supplyForm.azureEndpointOpenAIPlaceholder')"
              required
            >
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
          <label v-if="quote.auth === 'key'" class="block">{{ t(quote.mode === 'api' ? 'market.api' : 'market.key') }}
            <input v-model="secret" type="password" autocomplete="new-password" autocapitalize="off" spellcheck="false"
              class="input mt-1" minlength="8" maxlength="1024" required>
            <span class="workspace-caption mt-1 block leading-5">
              {{ t(quote.mode === 'subscription' && quote.platform === 'openai' ? 'market.openAISubscriptionHint' : 'market.keyHint') }}
            </span>
          </label>
          <SupplyProxyConfig
            v-if="quote.auth === 'key' || isAntigravityQuote"
            v-model="proxyConfig"
            :existing-meta="existingProxyMeta"
            :disabled="busy || !secure"
            id-prefix="quoted-supply"
          />
          <AntigravitySupplyAuthorization v-if="isAntigravityQuote"
            v-model="antigravityGrant" v-model:method="antigravityMethod"
            :channel="quote.channel" :account-id="account?.id" :proxy-config="proxyConfig">
            <label class="block">{{ t('market.antigravityRefreshToken') }}
              <textarea
                v-model.trim="antigravityRefreshToken"
                rows="3"
                autocomplete="off"
                autocapitalize="off"
                spellcheck="false"
                class="input mt-1 font-mono text-xs leading-6"
                maxlength="4096"
                required
                :placeholder="t('market.rtSingle')"
              />
              <span class="workspace-caption mt-1 block leading-5">{{ t('market.antigravityRefreshTokenHint') }} {{ t('market.rtHelp') }}</span>
            </label>
            <a v-if="!account" class="text-sm text-primary-600 hover:underline"
              :href="'/supplier/supply?mode=subscription&amp;auth=rt&amp;channel=' + encodeURIComponent(quote.channel)">{{ t('market.rtBatchLink') }}</a>
          </AntigravitySupplyAuthorization>
          <div>
            <div class="mb-2 flex items-center justify-between">
              <h3 class="font-medium">{{ t('market.models') }} · {{ selected.length }} / {{ choices.length }}</h3>
              <span v-if="!rate" class="workspace-caption">{{ t('market.discount') }}</span>
            </div>
            <div class="max-h-48 divide-y divide-gray-100 overflow-y-auto rounded-lg border border-gray-200 dark:divide-dark-700 dark:border-dark-700">
              <label v-for="q in choices" :key="q.model" class="flex cursor-pointer items-center gap-2 px-3 py-2.5">
                <input v-model="selected" type="checkbox" class="rounded" :value="q.model" :disabled="selected.length >= 50 && !selected.includes(q.model)">
                <span class="min-w-0 flex-1 break-all text-xs">
                  <span class="font-mono">{{ q.model }}</span>
                  <small v-if="q.condition" class="workspace-caption mt-1 block">{{ q.condition }}</small>
                </span>
                <span v-if="!rate" class="font-medium tabular-nums">{{ formatPercent(q.discount) }}</span>
              </label>
            </div>
            <AntigravityTestModel v-if="isAntigravityQuote" v-model="testModel" :models="selected" />
            <p v-else class="workspace-caption mt-1">{{ t('market.limit') }}</p>
            <p v-if="needsReview" class="workspace-caption mt-1 text-amber-700 dark:text-amber-300">{{ t(renewing && account?.schedulable ? 'market.reviewRenewal' : 'market.review') }}</p>
          </div>
          <label class="block text-xs">
            {{ t('market.until') }}
            <input v-model="expiry" class="input mt-1" type="datetime-local" :required="renewing && !!account?.expires_at">
          </label>
          <label class="flex items-start gap-2 text-xs leading-5">
            <input v-model="accepted" class="mt-1 rounded" type="checkbox" required>{{ t(isAntigravityQuote ? 'market.antigravityConsent' : quote.auth === 'gemini_oauth' ? 'market.geminiConsent' : 'market.accept') }}
          </label>
        </template>
      </fieldset>
      <p v-if="error" class="text-sm text-rose-600" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button class="btn btn-secondary" :disabled="busy" @click="close">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" form="quoted-supply" type="submit" :disabled="!ready">
          {{ t(busy ? 'market.testing' : needsGrant ? 'market.authorize' : 'market.join') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AntigravityTestModel from './AntigravityTestModel.vue'
import AntigravitySupplyAuthorization from './AntigravitySupplyAuthorization.vue'
import GeminiSupplyAuthorization from './GeminiSupplyAuthorization.vue'
import SupplyProxyConfig from './SupplyProxyConfig.vue'
import { formatPercent, supplyCatalogAPI, type AntigravityGrant, type ProjectGrant, type SupplyMarket, type SupplyOffer } from '@/api/supplyCatalog'
import { supplierAPI, type SupplierAccountInput } from '@/api/supplier'
import { useAppStore } from '@/stores'
import { subscriptionPercent, uniformRate } from '@/utils/subscriptionPricing'
import { beginProjectOAuth } from '@/utils/supplyOAuth'
import {
  antigravitySupplyErrorKey,
  buildSupplierProxyPayload,
  createDefaultProxyConfig,
  isProxyConfigReady,
  readAccountProxyMeta,
  type SupplyProxyConfigValue
} from '@/utils/supplyProxy'
import { isAzureEndpointTemplate, normalizeAzureEndpointInput, type AzurePlatform } from '@/utils/supplyAzure'
import type { Account } from '@/types'

const props = defineProps<{ quote: SupplyOffer; market: SupplyMarket; account?: Account; grant?: ProjectGrant }>()
const emit = defineEmits<{ close: []; submitted: [platform: Account['platform']] }>()
const { t } = useI18n()
const app = useAppStore()
const secure = window.isSecureContext
const name = ref(props.account?.name || props.quote.channel)
const isAzureQuote = computed(() => isAzureEndpointTemplate(props.quote.base_url))
const azurePlatform = computed<AzurePlatform>(() => props.quote.platform === 'anthropic' ? 'anthropic' : 'openai')
const azureEndpoint = ref(props.account?.supply_base_url || '')
const azureEndpointResult = computed(() => normalizeAzureEndpointInput(azureEndpoint.value, azurePlatform.value))
const isAntigravityQuote = computed(() => props.quote.auth === 'refresh_token')
const secret = ref('')
const antigravityRefreshToken = ref('')
const antigravityGrant = ref<AntigravityGrant>()
const testModel = ref('')
const antigravityMethod = ref<'google' | 'rt'>('google')
const geminiGrant = ref<ProjectGrant>()
const project = ref('')
const consent = ref(false)
const accepted = ref(false)
const busy = ref(false)
const error = ref('')
const expiry = ref('')
const renewing = props.account?.approval_status === 'approved'
const existingProxyMeta = computed(() => readAccountProxyMeta(props.account?.extra))
const proxyConfig = ref<SupplyProxyConfigValue>(createDefaultProxyConfig(existingProxyMeta.value ? 'keep' : 'system'))
const needsGrant = props.quote.auth === 'project' && !props.grant
const choices = computed(() => props.market.offers.filter(q => q.mode === props.quote.mode && q.channel === props.quote.channel))
const rate = computed(() => props.quote.mode === 'subscription' ? uniformRate(choices.value) : null)
const selected = ref(props.account ? choices.value.filter(q => props.account?.supported_models?.includes(q.model)).map(q => q.model) : [props.quote.model])
const needsReview = computed(() => props.quote.mode === 'subscription' || choices.value.some(q => selected.value.includes(q.model) && (q.condition || props.market.offers.some(
  other => other.auth === q.auth && other.base_url === q.base_url && other.model.toLowerCase() === q.model.toLowerCase() &&
    (other.discount !== q.discount || JSON.stringify(other.base) !== JSON.stringify(q.base))))))
const ready = computed(() => {
  if (busy.value || !secure) return false
  if (needsGrant) return consent.value && !!project.value
  if (!accepted.value || !selected.value.length || !name.value) return false
  if (props.quote.auth === 'gemini_oauth') return !!geminiGrant.value
  if (props.quote.auth === 'project') return !!props.grant
  if (!isProxyConfigReady(proxyConfig.value)) return false
  if (isAntigravityQuote.value) {
    return antigravityMethod.value === 'google'
      ? !!antigravityGrant.value
      : antigravityRefreshToken.value.length >= 8 && !/\s/.test(antigravityRefreshToken.value)
  }
  return secret.value.length >= 8 && (!isAzureQuote.value || azureEndpointResult.value.ok)
})

watch(antigravityMethod, () => {
  antigravityRefreshToken.value = error.value = ''
  accepted.value = false
})

function azureEndpointErrorText(reason?: 'empty' | 'https' | 'host' | 'invalid') {
  if (reason === 'https') return t('market.supplyForm.azureErrorHttps')
  if (reason === 'host') {
    return t(azurePlatform.value === 'anthropic' ? 'market.supplyForm.azureErrorHostAnthropic' : 'market.supplyForm.azureErrorHostOpenAI')
  }
  return t('market.supplyForm.azureErrorInvalid')
}
let disposed = false
let submitted = false
watch([selected, testModel], () => { accepted.value = false }, { deep: true })

function close() {
  if (!busy.value) emit('close')
}
onBeforeUnmount(() => {
  disposed = true
  secret.value = ''
  antigravityRefreshToken.value = ''
  proxyConfig.value.password = ''
  if (!submitted && props.grant && !busy.value) void supplyCatalogAPI.cancelProject(props.grant.grant_id).catch(() => {})
})

async function submit() {
  if (!ready.value) return
  error.value = ''
  const id = props.account?.id
  const q = props.quote
  busy.value = true
  try {
    if (needsGrant) {
      const start = await supplyCatalogAPI.startProject(q.channel, project.value)
      if (!disposed) beginProjectOAuth(start, q.channel, q.model, props.market.revision, id)
      return
    }
    const until = expiry.value ? Math.floor(Date.parse(expiry.value) / 1000) : null
    if ((renewing && props.account?.expires_at && !until) || (until !== null && (!Number.isFinite(until) || until <= Date.now() / 1000))) {
      error.value = t('supply.invalidExpiry')
      return
    }
    const usesProxy = q.auth === 'key' || isAntigravityQuote.value
    const proxyPayload = usesProxy ? buildSupplierProxyPayload(proxyConfig.value) : null
    if (usesProxy && !proxyPayload) {
      error.value = t('supplyProxy.incomplete')
      return
    }
    const resolvedBaseUrl = isAzureQuote.value
      ? (azureEndpointResult.value.ok ? azureEndpointResult.value.normalized : '')
      : q.base_url
    if (q.auth === 'key' && !resolvedBaseUrl) {
      error.value = azureEndpointErrorText(azureEndpointResult.value.ok ? undefined : azureEndpointResult.value.reason)
      return
    }
    let oauthGrantID = antigravityGrant.value?.grant_id || geminiGrant.value?.grant_id || props.grant?.grant_id
    if (isAntigravityQuote.value && antigravityMethod.value === 'rt' && proxyPayload) {
      const grant = await supplyCatalogAPI.startAntigravity(q.channel, antigravityRefreshToken.value, true,
        id ? { ...proxyPayload, account_id: id } : proxyPayload)
      if (disposed) return
      oauthGrantID = grant.grant_id
    }
    const payload: SupplierAccountInput = {
      supply_mode: q.mode, supply_channel: q.channel, catalog_revision: props.market.revision,
      name: name.value, authorized: true, platform: q.platform,
      expires_at: until, supported_models: [...selected.value],
      ...proxyPayload,
      ...(oauthGrantID
        ? { connection_kind: 'oauth', type: 'oauth', oauth_grant_id: oauthGrantID }
        : { connection_kind: 'api', type: 'apikey', credentials: { base_url: resolvedBaseUrl, api_key: secret.value } })
    }
    const testInput = isAntigravityQuote.value ? { ...payload, test_model: testModel.value } : payload
    const receipt = id ? await supplierAPI.testAccountUpdate(id, testInput) : await supplierAPI.testAccount(testInput)
    if (disposed) return
    if (!receipt.test_token) throw new Error()
    payload.test_token = receipt.test_token
    if (id) await supplierAPI.updateAccount(id, payload)
    else await supplierAPI.createAccount(payload)
    geminiGrant.value = antigravityGrant.value = undefined
    submitted = true
    if (disposed) return
    secret.value = ''
    antigravityRefreshToken.value = ''
    proxyConfig.value.password = ''
    app.showSuccess(t(renewing ? 'supply.renewed' : 'market.submitted'))
    emit('submitted', q.platform)
  } catch (cause) {
    const reason = (cause as { reason?: string })?.reason
    if (reason === 'SUPPLY_OAUTH_EXPIRED' || reason === 'NO_AVAILABLE_SYSTEM_PROXY') {
      geminiGrant.value = antigravityGrant.value = undefined
    }
    const proxyError = isAntigravityQuote.value && antigravitySupplyErrorKey(reason)
    error.value = proxyError ? t(proxyError, { model: testModel.value }) : t(['SUPPLY_CATALOG_CHANGED', 'SUPPLY_QUOTE_UNAVAILABLE', 'SUPPLY_OAUTH_EXPIRED'].includes(reason || '') ? 'market.expired' : 'market.failed')
  } finally {
    busy.value = false
    if (disposed && props.grant && !submitted) void supplyCatalogAPI.cancelProject(props.grant.grant_id).catch(() => {})
  }
}
</script>
