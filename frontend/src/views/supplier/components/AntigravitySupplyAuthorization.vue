<template>
  <section class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
    <fieldset class="min-w-0 space-y-3" :disabled="busy">
      <legend class="font-semibold">{{ t('market.antigravityAuth') }}</legend>
      <div class="flex flex-wrap gap-x-5 gap-y-2">
        <label class="flex cursor-pointer items-center gap-2">
          <input v-model="method" name="antigravity-method" type="radio" value="google">
          {{ t('market.antigravityGoogle') }}
        </label>
        <label class="flex cursor-pointer items-center gap-2">
          <input v-model="method" name="antigravity-method" type="radio" value="rt">
          {{ t('market.antigravityManual') }}
        </label>
      </div>
      <slot v-if="method === 'rt'" />
      <template v-else>
        <p v-if="!grant" class="workspace-caption leading-5">{{ t('market.antigravityGuide') }}</p>
        <p v-else role="status" class="break-words text-emerald-700 dark:text-emerald-400">
          {{ t('market.antigravityAuthorized', { account: grant.email || 'Antigravity' }) }}
        </p>
        <div class="flex flex-wrap items-center gap-2">
          <a v-if="link" :href="link.authorization_url" target="_blank" rel="noopener noreferrer"
            class="btn btn-primary btn-sm">{{ t('market.authorize') }}</a>
          <button type="button" class="btn btn-secondary btn-sm" data-antigravity-start
            :disabled="!proxy || !secure" @click="start">{{ t(link || grant ? 'market.regenerate' : 'market.generate') }}</button>
        </div>
        <p v-if="!proxy" class="workspace-caption">{{ t('supplyProxy.incomplete') }}</p>
        <template v-if="link">
          <p class="workspace-caption leading-5">{{ t('market.antigravityCallback') }}</p>
          <label class="block">{{ t('market.geminiCode') }}
            <input v-model.trim="code" type="password" class="input mt-1" autocomplete="off"
              autocapitalize="off" spellcheck="false" maxlength="8192" data-antigravity-code
              @keydown.enter.prevent="complete">
          </label>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="!code || !proxy || !secure"
            data-antigravity-complete @click="complete">{{ t('market.verifyCode') }}</button>
        </template>
      </template>
    </fieldset>
    <p v-if="busy" role="status" class="workspace-caption">{{ t('market.authorizing') }}</p>
    <p v-if="error" role="alert" class="text-rose-600">{{ error }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { supplyCatalogAPI, type AntigravityGrant, type ProjectStart } from '@/api/supplyCatalog'
import { antigravitySupplyErrorKey, buildSupplierProxyPayload, type SupplyProxyConfigValue } from '@/utils/supplyProxy'

const props = defineProps<{ channel: string; accountId?: number; proxyConfig: SupplyProxyConfigValue }>()
const method = defineModel<'google' | 'rt'>('method', { required: true })
const grant = defineModel<AntigravityGrant>()
const { t } = useI18n()
const secure = window.isSecureContext
const proxy = computed(() => buildSupplierProxyPayload(props.proxyConfig))
const link = ref<ProjectStart>()
const code = ref('')
const error = ref('')
const busy = ref(false)
let generation = 0

function discard(id: string) {
  void supplyCatalogAPI.cancelProject(id).catch(() => {})
}

function reset() {
  generation++
  if (grant.value) discard(grant.value.grant_id)
  grant.value = undefined
  link.value = undefined
  code.value = error.value = ''
  busy.value = false
}

// An exchange can finish after a proxy change, channel switch or dialog close.
watch([method, () => props.channel, () => props.accountId, proxy], reset)
onBeforeUnmount(reset)

function showError(cause: unknown) {
  const reason = (cause as { reason?: string })?.reason
  const expired = ['SUPPLY_OAUTH_EXPIRED', 'SUPPLY_QUOTE_UNAVAILABLE', 'SUPPLY_CATALOG_CHANGED'].includes(reason || '')
  error.value = t(antigravitySupplyErrorKey(reason) || (expired ? 'market.expired' : 'market.antigravityAuthFailed'))
}

async function start() {
  if (!secure || busy.value || !proxy.value) return
  reset()
  const current = generation
  busy.value = true
  try {
    const data = await supplyCatalogAPI.startAntigravityOAuth(props.channel)
    if (current === generation) link.value = data
  } catch (cause) {
    if (current === generation) showError(cause)
  } finally {
    if (current === generation) busy.value = false
  }
}

function readCode(input: string, state: string) {
  try {
    if (!/^https?:/i.test(input) && !input.includes('?')) {
      return /^4%2f/i.test(input) ? decodeURIComponent(input) : input
    }
    const url = new URL(input.startsWith('localhost:8085/') ? 'http://' + input : input)
    const params = url.searchParams
    if (url.origin === 'http://localhost:8085' && url.pathname === '/callback' &&
      params.getAll('state').length === 1 && params.get('state') === state &&
      params.getAll('code').length === 1 && !params.has('error')) return params.get('code')
  } catch { /* Show the same local mismatch message for malformed callbacks. */ }
  return null
}

async function complete() {
  if (!secure || busy.value || !proxy.value || !link.value || !code.value) return
  const { state } = link.value
  const value = readCode(code.value, state)
  if (!value || /\s/.test(value) || value.length > 4096) {
    error.value = t('market.staleCode')
    return
  }
  const current = generation
  const route = props.accountId ? { ...proxy.value, account_id: props.accountId } : proxy.value
  busy.value = true
  code.value = error.value = ''
  link.value = undefined
  try {
    const result = await supplyCatalogAPI.completeAntigravityOAuth(state, value, route)
    if (current === generation) grant.value = result
    else discard(result.grant_id)
  } catch (cause) {
    if (current === generation) showError(cause)
  } finally {
    if (current === generation) busy.value = false
  }
}
</script>
