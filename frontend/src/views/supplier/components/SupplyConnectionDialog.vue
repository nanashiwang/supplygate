<template>
  <BaseDialog :show="true" :title="t(accountId ? 'supplierQuote.resubmitTitle' : 'pool.add')" :width="step === 1 ? 'wide' : 'extra-wide'" @close="close">
    <form id="supply-connection" class="space-y-5" autocomplete="off" @submit.prevent="proceed">
      <div class="steps" aria-live="polite">
        <span :class="{ current: step === 1 }"><i>1</i>{{ t('supply.connection') }}</span>
        <span class="h-px flex-1 bg-gray-200 dark:bg-dark-600" />
        <span :class="{ current: step === 2 }"><i>2</i>{{ t('supply.models') }}</span>
      </div>

      <fieldset v-if="step === 1" class="min-w-0 space-y-4" :disabled="saving || generating">
        <div v-if="!accountId" class="grid grid-cols-2 gap-2">
          <button v-for="item in kinds" :key="item.id" type="button" class="choice" :aria-pressed="kind === item.id" @click="changeKind(item.id)">
            <span class="flex items-center gap-2 text-sm font-semibold">
              <component :is="item.icon" :size="16" />{{ t('supply.' + item.id) }}
              <span v-if="item.id === 'oauth'" class="choice-tag">OAuth</span>
              <Check v-if="kind === item.id" :size="15" class="ml-auto" />
            </span>
            <span class="workspace-caption mt-1.5 block leading-5">{{ t('supply.' + item.id + 'Hint') }}</span>
          </button>
        </div>

        <div class="grid grid-cols-[minmax(0,1fr)_100px] gap-3">
          <label>
            <span class="input-label">{{ t('supply.name') }}</span>
            <input
              v-model.trim="name"
              class="input"
              :required="!isOAuth"
              maxlength="80"
              :placeholder="isOAuth ? t('supply.nameHint') : t('supply.nameHint')"
            />
          </label>
          <label>
            <span class="input-label">{{ t('supply.limit') }}</span>
            <input v-model.number="concurrency" class="input" type="number" required min="1" max="100" />
          </label>
        </div>

        <template v-if="isOAuth">
          <div class="grid grid-cols-3 gap-2" role="group" :aria-label="t('supply.platform')">
            <button
              v-for="id in supportedPlatforms"
              :key="id"
              type="button"
              class="provider-choice"
              :data-provider="id"
              :aria-pressed="oauthPlatform === id"
              :disabled="Boolean(accountId)"
              @click="chooseProvider(id)"
            >
              <span class="flex flex-wrap items-center gap-1.5 text-sm font-medium">
                <PlatformIcon :platform="id" size="sm" />{{ platformName(id) }}
              </span>
              <span class="workspace-caption mt-1 block" :class="{ 'text-emerald-600': platformReady(id) }">
                {{ providerLabel(id) }}
              </span>
            </button>
          </div>

          <div v-if="!secure" class="notice warning">
            <ShieldCheck :size="17" class="mt-0.5 shrink-0" />
            <span>{{ t('supply.https') }}</span>
          </div>

          <div v-else-if="!platformReady(oauthPlatform)" class="notice">
            <ShieldCheck :size="17" class="mt-0.5 shrink-0" />
            <div role="status">
              <p class="mb-1 font-semibold">{{ platformName(oauthPlatform) }} · {{ t('supply.oauth') }}</p>
              <p>{{ t('supply.oauthUnavailable', { platform: platformName(oauthPlatform) }) }}</p>
            </div>
          </div>

          <div v-else class="oauth-panel space-y-4">
            <div v-if="oauthPlatform === 'anthropic'" class="space-y-1.5">
              <span class="input-label">{{ t('supply.oauthClaudeMode') }}</span>
              <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <button
                  type="button"
                  class="mode-pill"
                  :aria-pressed="claudeMethod === 'oauth'"
                  @click="chooseClaudeMethod('oauth')"
                >
                  {{ t('supply.oauthClaudeStandard') }}
                </button>
                <button
                  type="button"
                  class="mode-pill"
                  :aria-pressed="claudeMethod === 'setup-token'"
                  @click="chooseClaudeMethod('setup-token')"
                >
                  {{ t('supply.oauthClaudeSetupToken') }}
                </button>
              </div>
            </div>

            <div v-if="oauthPlatform === 'gemini'" class="space-y-3">
              <label class="block">
                <span class="input-label">{{ t('supply.oauthGeminiType') }}</span>
                <select v-model="geminiOAuthType" class="input" @change="resetOAuthSession">
                  <option v-if="geminiCaps.code_assist_oauth_enabled" value="code_assist">Code Assist (Gemini CLI)</option>
                  <option v-if="geminiCaps.code_assist_oauth_enabled" value="google_one">Google One</option>
                  <option v-if="geminiCaps.ai_studio_oauth_enabled" value="ai_studio">AI Studio</option>
                </select>
              </label>
              <label v-if="geminiOAuthType === 'code_assist'" class="block">
                <span class="input-label">{{ t('supply.oauthGeminiProjectId') }}</span>
                <input v-model.trim="geminiProjectId" class="input" maxlength="64" placeholder="my-gcp-project-id" @input="resetOAuthSession" />
                <span class="workspace-caption mt-1 block">{{ t('supply.oauthGeminiProjectHint') }}</span>
              </label>
            </div>

            <div v-if="oauthCredentials" class="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-emerald-50 px-3 py-2.5 text-sm text-emerald-800 dark:bg-emerald-900/20 dark:text-emerald-200">
              <div class="flex items-center gap-2">
                <Check :size="16" class="shrink-0" />
                <div>
                  <div class="font-medium">{{ t('supply.oauthAuthorized', { platform: platformName(oauthPlatform) }) }}</div>
                  <div v-if="oauthLabel" class="text-xs opacity-80">{{ oauthLabel }}</div>
                </div>
              </div>
              <button type="button" class="text-xs underline" @click="resetOAuthSession">{{ t('supply.oauthReauth') }}</button>
            </div>

            <template v-else>
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="flex items-center gap-2 text-sm font-semibold">
                  <PlatformIcon :platform="oauthPlatform" size="sm" />
                  <span>{{ platformName(oauthPlatform) }} OAuth</span>
                </div>
                <button type="button" class="btn btn-secondary btn-sm" :disabled="generating" @click="generateAuthLink">
                  {{ t(generating ? 'supply.oauthGenerating' : authUrl ? 'supply.oauthRegenerate' : 'supply.oauthGenerate') }}
                </button>
              </div>

              <div v-if="authUrl" class="space-y-3">
                <div class="space-y-1.5">
                  <div class="flex items-center justify-between gap-2">
                    <span class="workspace-caption">{{ t('supply.oauthUrlLabel') }}</span>
                    <div class="flex items-center gap-2">
                      <button type="button" class="inline-flex items-center gap-1 text-xs underline" @click="copyAuthUrl">
                        <Copy :size="12" />{{ t('supply.oauthCopyUrl') }}
                      </button>
                      <a :href="authUrl" target="_blank" rel="noopener noreferrer" class="btn btn-primary btn-sm">
                        {{ t('supply.oauthOpenPage') }}<ExternalLink :size="13" />
                      </a>
                    </div>
                  </div>
                  <input :value="authUrl" readonly class="input font-mono text-xs" @focus="($event.target as HTMLInputElement).select()" />
                </div>

                <p class="notice">{{ oauthStepHint }}</p>

                <label class="block">
                  <div class="flex items-center justify-between gap-2">
                    <span class="input-label">{{ t('supply.oauthCodeLabel') }}</span>
                    <span v-if="parsedCallback.code" class="text-xs text-emerald-600 dark:text-emerald-400">
                      {{ t('supply.oauthReadyBadge') }}
                    </span>
                  </div>
                  <textarea
                    v-model="callbackInput"
                    rows="2"
                    class="input font-mono text-xs"
                    :placeholder="oauthCodePlaceholder"
                    autocomplete="off"
                    spellcheck="false"
                  />
                </label>
              </div>
              <p v-else class="workspace-caption leading-5">{{ oauthStepHint }}</p>
            </template>
          </div>
        </template>

        <template v-else>
          <label class="block">
            <span class="input-label">{{ t('supply.platform') }}</span>
            <select v-model="apiPlatform" class="input" :disabled="Boolean(accountId)">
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
            <input
              v-model.trim="secret"
              type="password"
              class="input"
              required
              autocomplete="new-password"
              minlength="8"
              maxlength="1024"
              :placeholder="t('supply.secretHint')"
              :disabled="!secure"
              spellcheck="false"
            />
          </label>
          <div :class="['notice', { warning: !secure }]">
            <ShieldCheck :size="16" class="mt-0.5 shrink-0" />
            <span>{{ t(secure ? 'supply.privacy' : 'supply.https') }}</span>
          </div>
        </template>
      </fieldset>

      <fieldset v-else class="min-w-0 space-y-4" :disabled="saving">
        <div class="flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-sm">
          <PlatformIcon :platform="platform" />
          <b class="break-all">{{ name }}</b>
          <span class="workspace-caption break-all">
            {{ isOAuth ? (oauthLabel ? `OAuth · ${oauthLabel}` : currentAccountType) : baseUrl }}
          </span>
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
                一键填入推荐模型
              </button>
              <button
                v-if="selectedModels.length"
                type="button"
                class="text-gray-500 hover:underline dark:text-dark-400"
                @click="selectedModels = []"
              >
                清空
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

        <section class="rounded-lg border border-gray-200 bg-gray-50/70 p-3 text-xs dark:border-dark-700 dark:bg-dark-900/30">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-medium text-gray-900 dark:text-white">平台统一结算单价 · 直通入池</span>
            <span class="rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300">
              免审核 · 无需报价
            </span>
          </div>
          <p class="mt-1.5 leading-5 text-gray-600 dark:text-dark-300">
            结算单价由管理员统一配置，无需逐条填写。验证通过后账号将直接进入候选池（等待管理员拿号加入调度池），跑量与月度结算自动核算。
          </p>
          <div v-if="platformDefaultPricing.length" class="mt-2 flex flex-wrap gap-1.5">
            <span
              v-for="(entry, idx) in platformDefaultPricing"
              :key="idx"
              class="rounded bg-white px-2 py-1 font-mono text-[11px] text-gray-700 ring-1 ring-gray-200 dark:bg-dark-800 dark:text-dark-200 dark:ring-dark-600"
            >
              {{ (entry.models || []).join('/') }}: 输入 ${{ perTokenToMTok(entry.input_price) ?? 0 }} / 输出 ${{ perTokenToMTok(entry.output_price) ?? 0 }} / MTok
            </span>
          </div>
        </section>

        <label class="flex flex-wrap items-center gap-3 text-sm">
          {{ t('supply.expiry') }}
          <input v-model="expiry" class="input max-w-full sm:w-auto" type="datetime-local" />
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
        <button type="button" class="btn btn-secondary" :disabled="saving || generating" @click="step === 1 ? close() : back()">
          {{ t(step === 1 ? 'common.cancel' : 'supply.back') }}
        </button>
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
import { ArrowRight, Check, Cloud, Copy, ExternalLink, KeyRound, Plus, ShieldCheck, X } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import {
  supplierAPI,
  type SupplierAccountInput,
  type SupplierGeminiOAuthCapabilities,
  type SupplyEndpoint,
  type SupplyKind,
  type SupplyOAuthPlatform
} from '@/api/supplier'
import { useAppStore } from '@/stores'
import { parseOAuthCallbackInput } from '@/utils/supplyOAuth'
import { platformName } from '@/stores/workload'
import type { Account, AccountPlatform, AccountType, ChannelModelPricing } from '@/types'
import { perTokenToMTok } from '@/utils/supplierPricing'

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
const accountId = props.account?.id
const accountIsOAuth = props.account
  ? props.account.connection_kind === 'oauth' || props.account.type === 'oauth' || props.account.type === 'setup-token'
  : true
const kind = ref<SupplyKind>(accountId ? (accountIsOAuth ? 'oauth' : 'api') : 'oauth')
const isOAuth = computed(() => kind.value === 'oauth')
const preferred = props.requestedProvider ?? supportedPlatforms.find(id => id === initial) ?? 'openai'
const apiPlatform = ref<SupplyOAuthPlatform>(preferred)
const oauthPlatform = ref<SupplyOAuthPlatform>(preferred)
const platform = computed<AccountPlatform>(() => isOAuth.value ? oauthPlatform.value : apiPlatform.value)
const claudeMethod = ref<'oauth' | 'setup-token'>(props.account?.type === 'setup-token' ? 'setup-token' : 'oauth')
const currentAccountType = computed<AccountType>(() => {
  if (!isOAuth.value) return 'apikey'
  if (oauthPlatform.value === 'anthropic' && claudeMethod.value === 'setup-token') return 'setup-token'
  return 'oauth'
})

const name = ref(props.account?.name ?? '')
const concurrency = ref(props.account?.concurrency ?? 1)
const endpoints = ref<SupplyEndpoint[]>([])
const choices = computed(() => endpoints.value.filter(item => item.platform === apiPlatform.value))
const baseUrl = ref('')
const secret = ref('')

// Sub2API built-in OAuth state
const geminiCaps = ref<SupplierGeminiOAuthCapabilities>({
  ai_studio_oauth_enabled: false,
  code_assist_oauth_enabled: false,
  required_redirect_uris: []
})
const geminiCapsLoaded = ref(false)
const geminiOAuthType = ref<'code_assist' | 'google_one' | 'ai_studio'>('code_assist')
const geminiProjectId = ref('')
const authUrl = ref('')
const sessionId = ref('')
const oauthState = ref('')
const callbackInput = ref('')
const generating = ref(false)
const oauthCredentials = ref<Record<string, unknown> | null>(null)
const oauthExtra = ref<Record<string, unknown> | undefined>(undefined)
const oauthLabel = ref('')

const parsedCallback = computed(() => parseOAuthCallbackInput(callbackInput.value, oauthPlatform.value))

function platformReady(id: SupplyOAuthPlatform) {
  if (!secure) return false
  if (id === 'openai' || id === 'anthropic') return true
  if (!geminiCapsLoaded.value) return true
  return geminiCaps.value.code_assist_oauth_enabled || geminiCaps.value.ai_studio_oauth_enabled
}

function providerLabel(id: SupplyOAuthPlatform) {
  if (id === 'openai' || id === 'anthropic') return t('supply.oauthAvailable')
  if (!geminiCapsLoaded.value) return t('common.loading')
  return platformReady(id) ? t('supply.oauthAvailable') : t('supply.oauthNeedsServerSecret')
}

const oauthStepHint = computed(() => ({
  openai: t('supply.oauthStepOpenAI'),
  anthropic: t('supply.oauthStepClaude'),
  gemini: t('supply.oauthStepGemini')
})[oauthPlatform.value])

const oauthCodePlaceholder = computed(() => ({
  openai: t('supply.oauthCodePlaceholderOpenAI'),
  anthropic: t('supply.oauthCodePlaceholderClaude'),
  gemini: t('supply.oauthCodePlaceholderGemini')
})[oauthPlatform.value])

const model = ref('')
const models = ref<string[]>([])
const selectedModels = ref<string[]>(props.account?.supported_models ? [...props.account.supported_models] : [])
const defaultPricingEntries = ref<ChannelModelPricing[]>([])
const platformDefaultPricing = computed(() =>
  defaultPricingEntries.value.filter(entry => !entry.platform || entry.platform === platform.value)
)
const availableModels = computed(() => models.value.filter(id => !selectedModels.value.includes(id)))
const suggestedModels = computed(() => availableModels.value.slice(0, 8))
const expiry = ref('')
const authorized = ref(false)
const step = ref(1)
const error = ref('')
const saving = ref(false)

const canContinue = computed(() => {
  if (saving.value || generating.value || !secure) return false
  if (step.value === 2) return selectedModels.value.length > 0 && authorized.value
  if (!isOAuth.value) return !!baseUrl.value && !!name.value && !!secret.value
  if (!platformReady(oauthPlatform.value)) return false
  if (oauthCredentials.value) return true
  return !!sessionId.value && !!parsedCallback.value.code
})

const actionLabel = computed(() => {
  if (saving.value) return step.value === 1 ? 'supply.oauthLoading' : 'supplierQuote.testing'
  if (step.value === 2) return 'supply.submit'
  if (!isOAuth.value) return 'supply.next'
  return oauthCredentials.value ? 'supply.next' : 'supply.oauthVerifyNext'
})

let unmounted = false

watch(choices, options => { baseUrl.value = options[0]?.base_url ?? '' })
watch([baseUrl, kind], () => {
  secret.value = ''
  authorized.value = false
})
watch(platform, () => {
  if (!accountId) {
    selectedModels.value = []
  }
  models.value = []
  model.value = ''
})

function resetOAuthSession() {
  authUrl.value = ''
  sessionId.value = ''
  oauthState.value = ''
  callbackInput.value = ''
  oauthCredentials.value = null
  oauthExtra.value = undefined
  oauthLabel.value = ''
  error.value = ''
}

function changeKind(next: SupplyKind) {
  if (saving.value || generating.value || accountId) return
  if (next === kind.value) return
  error.value = ''
  if (next === 'api' && isOAuth.value) apiPlatform.value = oauthPlatform.value
  if (next === 'oauth' && !isOAuth.value) oauthPlatform.value = apiPlatform.value
  kind.value = next
}

function chooseProvider(id: SupplyOAuthPlatform) {
  if (saving.value || generating.value || accountId) return
  if (id === oauthPlatform.value) return
  oauthPlatform.value = id
  resetOAuthSession()
}

function chooseClaudeMethod(method: 'oauth' | 'setup-token') {
  if (saving.value || generating.value || method === claudeMethod.value) return
  claudeMethod.value = method
  resetOAuthSession()
}

async function generateAuthLink() {
  if (!secure || generating.value) return
  generating.value = true
  error.value = ''
  authUrl.value = ''
  sessionId.value = ''
  oauthState.value = ''
  callbackInput.value = ''
  try {
    if (oauthPlatform.value === 'openai') {
      const res = await supplierAPI.generateOpenAIAuthUrl()
      if (unmounted) return
      authUrl.value = res.auth_url
      sessionId.value = res.session_id
      try {
        oauthState.value = new URL(res.auth_url).searchParams.get('state') || ''
      } catch {
        oauthState.value = ''
      }
    } else if (oauthPlatform.value === 'anthropic') {
      const res = await supplierAPI.generateClaudeAuthUrl(claudeMethod.value === 'setup-token')
      if (unmounted) return
      authUrl.value = res.auth_url
      sessionId.value = res.session_id
    } else {
      const res = await supplierAPI.generateGeminiAuthUrl({
        oauth_type: geminiOAuthType.value,
        project_id: geminiOAuthType.value === 'code_assist' ? geminiProjectId.value.trim() || undefined : undefined
      })
      if (unmounted) return
      authUrl.value = res.auth_url
      sessionId.value = res.session_id
      oauthState.value = res.state
    }
  } catch (cause) {
    if (!unmounted) error.value = extractError(cause, t('supply.oauthFailed'))
  } finally {
    if (!unmounted) generating.value = false
  }
}

async function copyAuthUrl() {
  if (!authUrl.value) return
  try {
    await navigator.clipboard.writeText(authUrl.value)
    app.showSuccess(t('supply.oauthCopied'))
  } catch {
    error.value = t('supply.oauthCopyUrl')
  }
}

async function exchangeOAuthCode(): Promise<boolean> {
  const { code, state: parsedState } = parsedCallback.value
  if (!sessionId.value || !code) {
    error.value = t('supply.oauthCodeRequired')
    return false
  }
  saving.value = true
  error.value = ''
  try {
    if (oauthPlatform.value === 'openai') {
      const state = parsedState || oauthState.value
      const info = await supplierAPI.exchangeOpenAICode(sessionId.value, code, state)
      if (unmounted) return false
      const creds: Record<string, unknown> = { access_token: info.access_token }
      if (info.refresh_token) creds.refresh_token = info.refresh_token
      if (info.id_token) creds.id_token = info.id_token
      if (info.expires_at != null) creds.expires_at = info.expires_at
      if (info.client_id) creds.client_id = info.client_id
      if (info.email) creds.email = info.email
      if (info.chatgpt_account_id) creds.chatgpt_account_id = info.chatgpt_account_id
      if (info.chatgpt_user_id) creds.chatgpt_user_id = info.chatgpt_user_id
      if (info.organization_id) creds.organization_id = info.organization_id
      if (info.plan_type) creds.plan_type = info.plan_type
      oauthCredentials.value = creds
      const extra: Record<string, unknown> = {}
      if (info.email) extra.email = info.email
      if (info.name) extra.name = info.name
      if (info.privacy_mode) extra.privacy_mode = info.privacy_mode
      oauthExtra.value = Object.keys(extra).length ? extra : undefined
      oauthLabel.value = [info.email, info.plan_type].filter(Boolean).join(' · ')
      if (!name.value) name.value = info.email || 'OpenAI OAuth'
    } else if (oauthPlatform.value === 'anthropic') {
      const info = await supplierAPI.exchangeClaudeCode(sessionId.value, code, claudeMethod.value === 'setup-token')
      if (unmounted) return false
      const creds: Record<string, unknown> = { access_token: info.access_token }
      if (info.refresh_token) creds.refresh_token = info.refresh_token
      if (info.token_type) creds.token_type = info.token_type
      if (info.expires_at != null) creds.expires_at = info.expires_at
      if (info.scope) creds.scope = info.scope
      if (info.org_uuid) creds.org_uuid = info.org_uuid
      if (info.account_uuid) creds.account_uuid = info.account_uuid
      if (info.email_address) creds.email_address = info.email_address
      oauthCredentials.value = creds
      const extra: Record<string, unknown> = {}
      if (info.org_uuid) extra.org_uuid = info.org_uuid
      if (info.account_uuid) extra.account_uuid = info.account_uuid
      if (info.email_address) extra.email_address = info.email_address
      oauthExtra.value = Object.keys(extra).length ? extra : undefined
      oauthLabel.value = info.email_address || (claudeMethod.value === 'setup-token' ? 'Setup Token' : 'OAuth')
      if (!name.value) name.value = info.email_address || 'Claude OAuth'
    } else {
      const state = parsedState || oauthState.value
      const info = await supplierAPI.exchangeGeminiCode({
        session_id: sessionId.value,
        state,
        code,
        oauth_type: geminiOAuthType.value
      })
      if (unmounted) return false
      const creds: Record<string, unknown> = { access_token: info.access_token }
      if (info.refresh_token) creds.refresh_token = info.refresh_token
      if (info.token_type) creds.token_type = info.token_type
      if (info.expires_at != null) {
        creds.expires_at = typeof info.expires_at === 'number'
          ? Math.floor(info.expires_at).toString()
          : String(info.expires_at)
      }
      if (info.scope) creds.scope = info.scope
      if (info.project_id) creds.project_id = info.project_id
      if (info.oauth_type) creds.oauth_type = info.oauth_type
      if (info.tier_id) creds.tier_id = info.tier_id
      oauthCredentials.value = creds
      oauthExtra.value = info.extra && typeof info.extra === 'object' ? info.extra : undefined
      oauthLabel.value = [info.project_id, info.oauth_type].filter(Boolean).join(' · ')
      if (!name.value) name.value = info.project_id ? `Gemini ${info.project_id}` : 'Gemini OAuth'
    }
    callbackInput.value = ''
    return true
  } catch (cause) {
    if (!unmounted) error.value = extractError(cause, t('supply.oauthFailed'))
    return false
  } finally {
    if (!unmounted) saving.value = false
  }
}

function extractError(cause: unknown, fallback: string) {
  const err = cause as { response?: { data?: { message?: string; detail?: string } }; message?: string }
  const msg = err?.response?.data?.message || err?.response?.data?.detail || err?.message
  if (msg && (!secret.value || !msg.includes(secret.value))) return msg
  return fallback
}

onMounted(async () => {
  void supplierAPI.endpoints().then(data => { endpoints.value = data }).catch(() => {
    if (!isOAuth.value) error.value = t('workspace.loadFailed')
  })
  void supplierAPI.defaultPricing?.().then(data => {
    if (!unmounted && Array.isArray(data)) defaultPricingEntries.value = data
  }).catch(() => {
    // Non-blocking: platform unified pricing summary is informational
  })
  try {
    const caps = await supplierAPI.geminiOAuthCapabilities()
    if (!unmounted && caps) {
      geminiCaps.value = caps
      if (!caps.code_assist_oauth_enabled && caps.ai_studio_oauth_enabled) {
        geminiOAuthType.value = 'ai_studio'
      }
    }
  } catch {
    // Keep default capabilities if probe fails
  } finally {
    if (!unmounted) geminiCapsLoaded.value = true
  }
})

onBeforeUnmount(() => {
  unmounted = true
  secret.value = ''
  callbackInput.value = ''
  oauthCredentials.value = null
  oauthExtra.value = undefined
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
  if (saving.value || generating.value) return
  secret.value = ''
  callbackInput.value = ''
  oauthCredentials.value = null
  emit('close')
}

function showModels() {
  step.value = 2
  const current = platform.value
  const acctType = currentAccountType.value
  supplierAPI.listModels(current, acctType).then(items => {
    if (platform.value !== current) return
    models.value = items
    if (!accountId && selectedModels.value.length === 0 && items.length > 0) {
      selectedModels.value = items.slice(0, 6)
    }
  }).catch(() => { models.value = [] })
}

async function proceed() {
  if (!canContinue.value) return
  error.value = ''
  if (step.value === 1) {
    if (isOAuth.value) {
      if (!oauthCredentials.value) {
        const ok = await exchangeOAuthCode()
        if (!ok || unmounted) return
      } else if (!name.value) {
        name.value = `${platformName(oauthPlatform.value)} OAuth`
      }
      showModels()
      return
    }
    if (!name.value || !secret.value) return
    showModels()
    return
  }

  if (!authorized.value || !selectedModels.value.length) return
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
      authorized: true,
      name: name.value,
      connection_kind: isOAuth.value ? 'oauth' : 'api',
      platform: platform.value,
      concurrency: concurrency.value,
      type: currentAccountType.value,
      credentials: isOAuth.value
        ? { ...(oauthCredentials.value || {}) }
        : { api_key: secret.value, base_url: baseUrl.value },
      extra: isOAuth.value ? oauthExtra.value : undefined,
      supported_models: [...selectedModels.value],
      expires_at: expiresAt
    }
    const id = accountId
    const test = id ? await supplierAPI.testAccountUpdate(id, payload) : await supplierAPI.testAccount(payload)
    if (!test.test_token) throw new Error(t('supply.submitFailed'))
    payload.test_token = test.test_token
    if (id) await supplierAPI.updateAccount(id, payload)
    else await supplierAPI.createAccount(payload)
    secret.value = ''
    callbackInput.value = ''
    oauthCredentials.value = null
    oauthExtra.value = undefined
    app.showSuccess(t(id ? 'supplierQuote.resubmitted' : 'supplierQuote.created'))
    emit('submitted', platform.value)
  } catch (cause) {
    error.value = extractError(cause, t('supply.submitFailed'))
  } finally {
    if (!unmounted) saving.value = false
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
.provider-choice[aria-pressed=true], .choice[aria-pressed=true], .mode-pill[aria-pressed=true] { border-color: currentColor; background: var(--soft); }
.mode-pill { border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; font-size: 12px; text-align: left; }
.suggest-chip { border: 1px dashed var(--line); border-radius: 999px; padding: 2px 10px; font-size: 12px; color: var(--muted); }
.suggest-chip:hover:not(:disabled) { border-style: solid; color: var(--ink); background: var(--soft); }
.notice { align-items: flex-start; border-radius: 10px; padding: 12px; color: var(--muted); background: var(--soft); line-height: 1.65; font-size: 12px; }
.warning { background: #fffbeb; color: #92400e; }
</style>
