<template>
  <BaseDialog :show="true" :title="t(account ? 'supplierQuote.resubmitTitle' : 'pool.add')" :width="step === 1 ? 'wide' : 'extra-wide'" @close="close">
    <form id="supply-connection" class="space-y-5" autocomplete="off" @submit.prevent="proceed">
      <div class="steps" aria-live="polite">
        <span :class="{ current: step === 1 }"><i>1</i>{{ t('supply.connection') }}</span>
        <span class="h-px flex-1 bg-gray-200 dark:bg-dark-600" />
        <span :class="{ current: step === 2 }"><i>2</i>{{ t('supply.models') }}</span>
      </div>
      <fieldset v-if="step === 1" class="min-w-0 space-y-4">
        <div class="grid grid-cols-2 gap-2">
          <button v-for="item in kinds" :key="item.id" type="button" class="choice" :aria-pressed="kind === item.id" @click="kind = item.id">
            <span class="flex items-center gap-2 text-sm font-semibold">
              <component :is="item.icon" :size="16" />{{ t('supply.' + item.id) }}
              <Check v-if="kind === item.id" :size="15" class="ml-auto" />
            </span>
            <span class="workspace-caption mt-1.5 block leading-5">{{ t('supply.' + item.id + 'Hint') }}</span>
          </button>
        </div>
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label>
            <span class="input-label">{{ t('supply.name') }}</span>
            <input v-model.trim="name" class="input" required maxlength="80" :placeholder="t('supply.nameHint')" />
          </label>
          <label>
            <span class="input-label">{{ t('supply.platform') }}</span>
            <select v-model="platform" class="input">
              <option v-for="item in supportedPlatforms" :key="item" :value="item">{{ platformName(item) }}</option>
            </select>
          </label>
        </div>
        <label class="block">
          <span class="input-label">{{ t('supply.endpoint') }}</span>
          <select v-model="baseUrl" class="input" required :disabled="!choices.length">
            <option v-for="item in choices" :key="item.base_url" :value="item.base_url">
              {{ item.base_url }}{{ item.official ? ' · ' + t('supply.official') : '' }}
            </option>
          </select>
          <span v-if="kind === 'api'" class="workspace-caption mt-1.5 block">{{ t('supply.endpointHint') }}</span>
        </label>
        <div class="grid grid-cols-[minmax(0,1fr)_100px] gap-3">
          <label>
            <span class="input-label">{{ t('supply.secret') }}</span>
            <input v-model.trim="secret" type="password" class="input" required autocomplete="new-password" minlength="8" maxlength="1024"
              :placeholder="t('supply.secretHint')" :disabled="!secure" spellcheck="false" />
          </label>
          <label>
            <span class="input-label">{{ t('supply.limit') }}</span>
            <input v-model.number="concurrency" class="input" type="number" required min="1" max="100" />
          </label>
        </div>
        <div :class="['notice', { warning: !secure }]">
          <ShieldCheck :size="16" class="mt-0.5 shrink-0" />
          <span>{{ t(secure ? 'supply.privacy' : 'supply.https') }}</span>
        </div>
      </fieldset>

      <fieldset v-else class="min-w-0 space-y-4" :disabled="saving">
        <div class="flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-sm">
          <PlatformIcon :platform="platform" /><b class="break-all">{{ name }}</b>
          <span class="workspace-caption break-all">{{ baseUrl }}</span>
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
        <button type="submit" form="supply-connection" class="btn btn-primary" :disabled="saving || prefilling || !secure || !baseUrl || (step === 2 && (!rows.length || !authorized))">
          {{ t(saving ? 'supplierQuote.testing' : step === 1 ? 'supply.next' : 'supply.submit') }}<ArrowRight v-if="!saving" />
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
import { supplierAPI, type SupplierAccountInput, type SupplyEndpoint, type SupplyKind } from '@/api/supplier'
import { useAppStore } from '@/stores'
import { platformName } from '@/stores/workload'
import type { Account, AccountPlatform, ChannelModelPricing } from '@/types'
import { perTokenToMTok, settlementPricing, type SupplierPricingRow } from '@/utils/supplierPricing'

const props = defineProps<{
  account: Account | null
  initialPlatform: AccountPlatform | ''
  pricing?: ChannelModelPricing[]
}>()
const emit = defineEmits<{ close: []; submitted: [platform: AccountPlatform] }>()
const { t } = useI18n()
const app = useAppStore()
const kinds = [{ id: 'service_account', icon: Cloud }, { id: 'api', icon: KeyRound }] as const
const supportedPlatforms: AccountPlatform[] = ['openai', 'anthropic', 'gemini']
const initial = props.account?.platform || props.initialPlatform || 'openai'
const secure = window.isSecureContext
const kind = ref<SupplyKind>(props.account?.connection_kind ?? 'service_account')
const platform = ref<AccountPlatform>(supportedPlatforms.includes(initial) ? initial : 'openai')
const name = ref(props.account?.name || '')
const concurrency = ref(props.account?.concurrency || 1)
const endpoints = ref<SupplyEndpoint[]>([])
const choices = computed(() => endpoints.value.filter(item =>
  item.platform === platform.value && (kind.value === 'api' || item.official)
))
const baseUrl = ref('')
const secret = ref('')
const model = ref('')
const models = ref<string[]>([])
const rows = ref<SupplierPricingRow[]>((props.account?.supported_models ?? []).map(id =>
  quote(id, props.pricing?.find(entry => entry.models.includes(id)))
))
const availableModels = computed(() => models.value.filter(id => !rows.value.some(row => row.model === id)))
const expiry = ref('')
const authorized = ref(false)
const step = ref(1)
const error = ref('')
const saving = ref(false)
const prefilling = ref(false)

watch(choices, options => { baseUrl.value = options[0]?.base_url ?? '' })
watch([baseUrl, kind], () => {
  secret.value = ''
  authorized.value = false
})
watch(platform, () => {
  rows.value = []
  models.value = []
  model.value = ''
})
onMounted(async () => {
  try {
    endpoints.value = await supplierAPI.endpoints()
  } catch {
    error.value = t('workspace.loadFailed')
  }
})
onBeforeUnmount(() => { secret.value = '' })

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

async function proceed() {
  if (!secure || saving.value || !baseUrl.value || !secret.value || !name.value) return
  error.value = ''
  if (step.value === 1) {
    step.value = 2
    const current = platform.value
    supplierAPI.listModels(current, 'apikey').then(items => {
      if (platform.value === current) models.value = items
    }).catch(() => { models.value = [] })
    return
  }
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
      type: 'apikey', platform: platform.value, concurrency: concurrency.value,
      credentials: { api_key: secret.value, base_url: baseUrl.value },
      supported_models: rows.value.map(row => row.model),
      settlement_pricing: settlementPricing(rows.value, platform.value, t),
      expires_at: expiresAt
    }
    const id = props.account?.id
    const test = id ? await supplierAPI.testAccountUpdate(id, payload) : await supplierAPI.testAccount(payload)
    if (!test.test_token) throw new Error(t('supply.submitFailed'))
    payload.test_token = test.test_token
    if (id) await supplierAPI.updateAccount(id, payload)
    else await supplierAPI.createAccount(payload)
    secret.value = ''
    app.showSuccess(t(id ? 'supplierQuote.resubmitted' : 'supplierQuote.created'))
    emit('submitted', platform.value)
  } catch (cause) {
    const message = (cause as { message?: string })?.message
    error.value = message && !message.includes(secret.value) ? message : t('supply.submitFailed')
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
.choice { border: 1px solid var(--line); border-radius: 12px; text-align: left; padding: 13px; }
.choice[aria-pressed=true] { border-color: currentColor; background: var(--soft); }
.notice { align-items: flex-start; border-radius: 10px; padding: 12px; color: var(--muted); background: var(--soft); line-height: 1.65; font-size: 12px; }
.warning { background: #fffbeb; color: #92400e; }
</style>
