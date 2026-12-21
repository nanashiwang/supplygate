<template>
  <BaseDialog :show="true" :title="`重新授权 · #${account.id} ${account.name}`" width="wide" @close="close">
    <form id="supplier-reauthorize" class="space-y-4" autocomplete="off" @submit.prevent="submit">
      <div class="flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-sm">
        <PlatformIcon :platform="account.platform" size="sm" />
        <b class="break-all">{{ account.name }}</b>
        <span class="workspace-caption">{{ platformName(account.platform) }} · {{ account.type === 'setup-token' ? 'Setup Token' : 'OAuth' }}</span>
        <span
          class="ml-auto rounded-full px-2 py-0.5 text-xs font-medium"
          :class="account.schedulable ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300' : 'bg-blue-50 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'"
        >
          {{ account.schedulable ? '调度池（保留状态）' : '候选池（保留状态）' }}
        </span>
      </div>

      <p class="workspace-caption leading-5">
        重新授权会直接更新该账号的 OAuth 凭据并恢复可用状态，不会改变当前的候选池/调度池状态与历史跑量。
      </p>

      <div v-if="!secure" class="notice warning">
        <ShieldCheck :size="16" class="mt-0.5 shrink-0" />
        <span>{{ t('supply.https') }}</span>
      </div>

      <div v-else class="oauth-panel space-y-4">
        <div v-if="account.platform === 'gemini'" class="space-y-2">
          <label class="block">
            <span class="input-label">{{ t('supply.oauthGeminiType') }}</span>
            <select v-model="geminiOAuthType" class="input" @change="resetSession">
              <option value="code_assist">Code Assist (Gemini CLI)</option>
              <option value="google_one">Google One</option>
              <option value="ai_studio">AI Studio</option>
            </select>
          </label>
          <label v-if="geminiOAuthType === 'code_assist'" class="block">
            <span class="input-label">{{ t('supply.oauthGeminiProjectId') }}</span>
            <input v-model.trim="geminiProjectId" class="input" maxlength="64" placeholder="my-gcp-project-id" @input="resetSession" />
          </label>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-sm font-medium">{{ platformName(account.platform) }} OAuth</span>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="generating || saving" @click="generateAuthLink">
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
              :placeholder="codePlaceholder"
              autocomplete="off"
              spellcheck="false"
            />
          </label>
        </div>
        <p v-else class="workspace-caption leading-5">{{ stepHint }}</p>
      </div>

      <div v-if="error" role="alert" class="text-sm text-rose-600 dark:text-rose-400">{{ error }}</div>
    </form>

    <template #footer>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="saving || generating" @click="close">{{ t('common.cancel') }}</button>
        <button type="submit" form="supplier-reauthorize" class="btn btn-primary" :disabled="!canSubmit">
          {{ saving ? '验证并更新中...' : '验证并更新授权' }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Copy, ExternalLink, ShieldCheck } from '@lucide/vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { supplierAPI, type SupplyOAuthPlatform } from '@/api/supplier'
import { parseOAuthCallbackInput } from '@/utils/supplyOAuth'
import { platformName } from '@/stores/workload'
import { useAppStore } from '@/stores'
import type { Account } from '@/types'

const props = defineProps<{ account: Account }>()
const emit = defineEmits<{ close: []; updated: [] }>()
const { t } = useI18n()
const app = useAppStore()
const secure = window.isSecureContext

const oauthPlatform = computed<SupplyOAuthPlatform>(() =>
  props.account.platform === 'anthropic' ? 'anthropic' : props.account.platform === 'gemini' ? 'gemini' : 'openai'
)
const geminiOAuthType = ref<'code_assist' | 'google_one' | 'ai_studio'>('code_assist')
const geminiProjectId = ref('')
const authUrl = ref('')
const sessionId = ref('')
const oauthState = ref('')
const callbackInput = ref('')
const generating = ref(false)
const saving = ref(false)
const error = ref('')

const parsedCallback = computed(() => parseOAuthCallbackInput(callbackInput.value, oauthPlatform.value))
const canSubmit = computed(() => secure && !saving.value && !generating.value && !!sessionId.value && !!parsedCallback.value.code)

const stepHint = computed(() => ({
  openai: t('supply.oauthStepOpenAI'),
  anthropic: t('supply.oauthStepClaude'),
  gemini: t('supply.oauthStepGemini')
})[oauthPlatform.value])

const codePlaceholder = computed(() => ({
  openai: t('supply.oauthCodePlaceholderOpenAI'),
  anthropic: t('supply.oauthCodePlaceholderClaude'),
  gemini: t('supply.oauthCodePlaceholderGemini')
})[oauthPlatform.value])

function resetSession() {
  authUrl.value = ''
  sessionId.value = ''
  oauthState.value = ''
  callbackInput.value = ''
  error.value = ''
}

function close() {
  if (saving.value || generating.value) return
  emit('close')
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

async function generateAuthLink() {
  if (!secure || generating.value) return
  generating.value = true
  error.value = ''
  resetSession()
  try {
    if (oauthPlatform.value === 'openai') {
      const res = await supplierAPI.generateOpenAIAuthUrl()
      authUrl.value = res.auth_url
      sessionId.value = res.session_id
      try {
        oauthState.value = new URL(res.auth_url).searchParams.get('state') || ''
      } catch {
        oauthState.value = ''
      }
    } else if (oauthPlatform.value === 'anthropic') {
      const res = await supplierAPI.generateClaudeAuthUrl(props.account.type === 'setup-token')
      authUrl.value = res.auth_url
      sessionId.value = res.session_id
    } else {
      const res = await supplierAPI.generateGeminiAuthUrl({
        oauth_type: geminiOAuthType.value,
        project_id: geminiOAuthType.value === 'code_assist' ? geminiProjectId.value.trim() || undefined : undefined
      })
      authUrl.value = res.auth_url
      sessionId.value = res.session_id
      oauthState.value = res.state
    }
  } catch (cause: any) {
    error.value = cause?.response?.data?.message || cause?.message || t('supply.oauthFailed')
  } finally {
    generating.value = false
  }
}

async function submit() {
  if (!canSubmit.value) return
  const { code, state: parsedState } = parsedCallback.value
  saving.value = true
  error.value = ''
  try {
    let credentials: Record<string, unknown> = {}
    let extra: Record<string, unknown> | undefined
    if (oauthPlatform.value === 'openai') {
      const info = await supplierAPI.exchangeOpenAICode(sessionId.value, code, parsedState || oauthState.value)
      credentials = { access_token: info.access_token }
      if (info.refresh_token) credentials.refresh_token = info.refresh_token
      if (info.id_token) credentials.id_token = info.id_token
      if (info.expires_at != null) credentials.expires_at = info.expires_at
      if (info.client_id) credentials.client_id = info.client_id
      if (info.email) credentials.email = info.email
      if (info.chatgpt_account_id) credentials.chatgpt_account_id = info.chatgpt_account_id
      if (info.chatgpt_user_id) credentials.chatgpt_user_id = info.chatgpt_user_id
      if (info.organization_id) credentials.organization_id = info.organization_id
      if (info.plan_type) credentials.plan_type = info.plan_type
      const ex: Record<string, unknown> = {}
      if (info.email) ex.email = info.email
      if (info.name) ex.name = info.name
      if (info.privacy_mode) ex.privacy_mode = info.privacy_mode
      extra = Object.keys(ex).length ? ex : undefined
    } else if (oauthPlatform.value === 'anthropic') {
      const info = await supplierAPI.exchangeClaudeCode(sessionId.value, code, props.account.type === 'setup-token')
      credentials = { access_token: info.access_token }
      if (info.refresh_token) credentials.refresh_token = info.refresh_token
      if (info.token_type) credentials.token_type = info.token_type
      if (info.expires_at != null) credentials.expires_at = info.expires_at
      if (info.scope) credentials.scope = info.scope
      if (info.org_uuid) credentials.org_uuid = info.org_uuid
      if (info.account_uuid) credentials.account_uuid = info.account_uuid
      if (info.email_address) credentials.email_address = info.email_address
      const ex: Record<string, unknown> = {}
      if (info.org_uuid) ex.org_uuid = info.org_uuid
      if (info.account_uuid) ex.account_uuid = info.account_uuid
      if (info.email_address) ex.email_address = info.email_address
      extra = Object.keys(ex).length ? ex : undefined
    } else {
      const info = await supplierAPI.exchangeGeminiCode({
        session_id: sessionId.value,
        state: parsedState || oauthState.value,
        code,
        oauth_type: geminiOAuthType.value
      })
      credentials = { access_token: info.access_token }
      if (info.refresh_token) credentials.refresh_token = info.refresh_token
      if (info.token_type) credentials.token_type = info.token_type
      if (info.expires_at != null) {
        credentials.expires_at = typeof info.expires_at === 'number'
          ? Math.floor(info.expires_at).toString()
          : String(info.expires_at)
      }
      if (info.scope) credentials.scope = info.scope
      if (info.project_id) credentials.project_id = info.project_id
      if (info.oauth_type) credentials.oauth_type = info.oauth_type
      if (info.tier_id) credentials.tier_id = info.tier_id
      extra = info.extra && typeof info.extra === 'object' ? info.extra : undefined
    }

    await supplierAPI.reauthorizeAccount(props.account.id, { credentials, extra })
    app.showSuccess('重新授权成功，账号已更新并恢复可用')
    emit('updated')
    emit('close')
  } catch (cause: any) {
    error.value = cause?.response?.data?.message || cause?.response?.data?.detail || cause?.message || '重新授权失败，请检查授权码并重试'
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.oauth-panel { padding: 14px; border: 1px solid var(--line); border-radius: 12px; }
.notice { display: flex; align-items: flex-start; gap: 9px; border-radius: 10px; padding: 12px; color: var(--muted); background: var(--soft); line-height: 1.65; font-size: 12px; }
.warning { background: #fffbeb; color: #92400e; }
</style>
