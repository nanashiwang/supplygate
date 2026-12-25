<template>
  <div class="min-w-0 space-y-2">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <span class="text-[13px] font-semibold text-gray-900 dark:text-white">{{ t('supplyProxy.title') }}</span>
      <span class="workspace-caption">{{ t('supplyProxy.hint') }}</span>
    </div>

    <div class="grid grid-cols-1 gap-2.5" :class="hasExistingCustom ? 'sm:grid-cols-3' : 'sm:grid-cols-2'" role="radiogroup" :aria-label="t('supplyProxy.title')">
      <label class="proxy-mode-card" :class="{ active: value.mode === 'system' }">
        <input type="radio" :name="radioName" value="system" :checked="value.mode === 'system'" :disabled="disabled" @change="setMode('system')">
        <span class="min-w-0">
          <strong class="mb-1 block text-sm font-semibold">{{ t('supplyProxy.system') }}</strong>
          <small class="workspace-caption block leading-4">{{ t('supplyProxy.systemHint') }}</small>
        </span>
      </label>

      <label v-if="hasExistingCustom" class="proxy-mode-card" :class="{ active: value.mode === 'keep' }">
        <input type="radio" :name="radioName" value="keep" :checked="value.mode === 'keep'" :disabled="disabled" @change="setMode('keep')">
        <span class="min-w-0">
          <strong class="mb-1 block text-sm font-semibold">{{ t('supplyProxy.keep') }}</strong>
          <small class="workspace-caption block truncate leading-4" :title="existingSummary">{{ existingSummary || t('supplyProxy.keepHint') }}</small>
        </span>
      </label>

      <label class="proxy-mode-card" :class="{ active: value.mode === 'custom' }">
        <input type="radio" :name="radioName" value="custom" :checked="value.mode === 'custom'" :disabled="disabled" @change="setMode('custom')">
        <span class="min-w-0">
          <strong class="mb-1 block text-sm font-semibold">{{ t('supplyProxy.custom') }}</strong>
          <small class="workspace-caption block leading-4">{{ t('supplyProxy.customHint') }}</small>
        </span>
      </label>
    </div>

    <div v-if="value.mode === 'custom'" class="space-y-3 rounded-xl border border-gray-200 bg-gray-50/70 p-3.5 dark:border-dark-700 dark:bg-dark-800/60">
      <div>
        <label :for="radioName + '-quick'" class="mb-1 flex flex-wrap items-center justify-between gap-1 text-xs font-medium text-gray-700 dark:text-dark-200">
          <span>{{ t('supplyProxy.quickTitle') }}</span>
          <span class="workspace-caption">{{ t('supplyProxy.quickHint') }}</span>
        </label>
        <div class="relative">
          <input
            :id="radioName + '-quick'"
            v-model="quickInput"
            type="password"
            class="input pr-8 font-mono text-xs"
            autocomplete="new-password"
            spellcheck="false"
            :disabled="disabled"
            :placeholder="t('supplyProxy.quickPlaceholder')"
            @input="applyQuickParse"
            @blur="quickInput = ''"
            @keydown.enter.prevent="applyQuickParse"
          />
          <button
            v-if="quickInput"
            type="button"
            class="absolute inset-y-0 right-0 flex items-center px-2.5 text-gray-400 hover:text-gray-600 dark:hover:text-dark-200"
            :aria-label="t('supplyProxy.clearInput')"
            @mousedown.prevent
            @click="clearQuickInput"
          >
            <X :size="14" />
          </button>
        </div>
        <p v-if="parseError" class="mt-1 text-xs text-rose-600 dark:text-rose-400">{{ parseError }}</p>
        <p v-else-if="parseSuccess" class="mt-1 text-xs text-emerald-600 dark:text-emerald-400">{{ t('supplyProxy.parsed') }}</p>
      </div>

      <div class="grid gap-3 sm:grid-cols-3">
        <label class="block text-xs">
          <span class="mb-1 block font-medium text-gray-700 dark:text-dark-200">{{ t('supplyProxy.protocol') }}</span>
          <select :value="value.protocol" class="input text-xs" :disabled="disabled" @change="patch({ protocol: ($event.target as HTMLSelectElement).value as SupplyProxyProtocol })">
            <option value="socks5">SOCKS5</option>
            <option value="http">HTTP</option>
            <option value="https">HTTPS</option>
          </select>
        </label>
        <label class="block text-xs">
          <span class="mb-1 block font-medium text-gray-700 dark:text-dark-200">{{ t('supplyProxy.host') }}</span>
          <input
            :value="value.host"
            type="text"
            class="input font-mono text-xs"
            autocomplete="off"
            spellcheck="false"
            :disabled="disabled"
            :placeholder="t('supplyProxy.hostPlaceholder')"
            @input="patch({ host: ($event.target as HTMLInputElement).value })"
          />
        </label>
        <label class="block text-xs">
          <span class="mb-1 block font-medium text-gray-700 dark:text-dark-200">{{ t('supplyProxy.port') }}</span>
          <input
            :value="value.port"
            type="text"
            inputmode="numeric"
            maxlength="5"
            class="input font-mono text-xs"
            autocomplete="off"
            :disabled="disabled"
            :placeholder="t('supplyProxy.portPlaceholder')"
            @input="patch({ port: ($event.target as HTMLInputElement).value.replace(/\D/g, '') })"
          />
        </label>
      </div>

      <div class="space-y-2.5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <label class="inline-flex cursor-pointer items-center gap-2 text-xs text-gray-700 dark:text-dark-200">
            <input
              type="checkbox"
              class="rounded"
              :checked="value.showAuth"
              :disabled="disabled"
              @change="toggleAuth(($event.target as HTMLInputElement).checked)"
            />
            <span>{{ t('supplyProxy.auth') }}</span>
          </label>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            :disabled="disabled || testing || !canTest"
            @click="runProxyTest"
          >
            <RefreshCw v-if="testing" :size="13" class="animate-spin" />
            <Wifi v-else :size="13" />
            {{ t(testing ? 'supplyProxy.testing' : 'supplyProxy.test') }}
          </button>
        </div>

        <div v-if="value.showAuth" class="grid gap-3 sm:grid-cols-2">
          <label class="block text-xs">
            <span class="mb-1 block font-medium text-gray-700 dark:text-dark-200">{{ t('supplyProxy.username') }}</span>
            <input
              :value="value.username"
              type="text"
              class="input text-xs"
              autocomplete="off"
              spellcheck="false"
              maxlength="100"
              :disabled="disabled"
              :placeholder="t('supplyProxy.usernamePlaceholder')"
              @input="patch({ username: ($event.target as HTMLInputElement).value })"
            />
          </label>
          <label class="block text-xs">
            <span class="mb-1 block font-medium text-gray-700 dark:text-dark-200">{{ t('supplyProxy.password') }}</span>
            <div class="relative">
              <input
                :value="value.password"
                :type="showPassword ? 'text' : 'password'"
                class="input pr-8 text-xs"
                autocomplete="new-password"
                spellcheck="false"
                maxlength="100"
                :disabled="disabled"
                :placeholder="t('supplyProxy.passwordPlaceholder')"
                @input="patch({ password: ($event.target as HTMLInputElement).value })"
              />
              <button
                type="button"
                class="absolute inset-y-0 right-0 flex items-center px-2.5 text-gray-400 hover:text-gray-600 dark:hover:text-dark-200"
                :aria-label="t(showPassword ? 'supplyProxy.hidePassword' : 'supplyProxy.showPassword')"
                @click="showPassword = !showPassword"
              >
                <EyeOff v-if="showPassword" :size="14" />
                <Eye v-else :size="14" />
              </button>
            </div>
          </label>
        </div>
      </div>

      <p v-if="!canTest" class="text-xs text-amber-700 dark:text-amber-300">{{ t('supplyProxy.incomplete') }}</p>
      <div
        v-if="testResult"
        role="status"
        class="rounded-lg px-3 py-2 text-xs"
        :class="testResult.success
          ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/20 dark:text-emerald-300'
          : 'bg-rose-50 text-rose-700 dark:bg-rose-900/20 dark:text-rose-300'"
      >
        <span class="font-medium">{{ testResult.success ? t('supplyProxy.testSuccess') : testResult.message }}</span>
        <span v-if="testResult.success" class="ml-2 font-mono">
          <template v-if="testResult.ip_address">{{ testResult.ip_address }}</template>
          <template v-if="testLocation"> · {{ testLocation }}</template>
          <template v-if="testResult.latency_ms"> · {{ testResult.latency_ms }}ms</template>
        </span>
      </div>

      <p class="workspace-caption leading-5">{{ t('supplyProxy.note') }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Eye, EyeOff, RefreshCw, Wifi, X } from '@lucide/vue'
import { supplierAPI, type SupplierProxyTestResult } from '@/api/supplier'
import {
  buildSupplierProxyPayload,
  createDefaultProxyConfig,
  formatProxyMetaSummary,
  parseSupplyProxyUrl,
  type StoredSupplyProxyMeta,
  type SupplyProxyConfigValue,
  type SupplyProxyMode,
  type SupplyProxyProtocol
} from '@/utils/supplyProxy'

const props = defineProps<{
  modelValue: SupplyProxyConfigValue
  existingMeta?: StoredSupplyProxyMeta | null
  disabled?: boolean
  idPrefix?: string
}>()
const emit = defineEmits<{ 'update:modelValue': [value: SupplyProxyConfigValue] }>()

const { t } = useI18n()
const radioName = computed(() => `${props.idPrefix || 'supply-proxy'}-mode`)
const value = computed(() => props.modelValue)
const existingSummary = computed(() => formatProxyMetaSummary(props.existingMeta))
const hasExistingCustom = computed(() => !!existingSummary.value)

const quickInput = ref('')
const parseError = ref('')
const parseSuccess = ref(false)
const showPassword = ref(false)
const testing = ref(false)
const testResult = ref<SupplierProxyTestResult | null>(null)

const canTest = computed(() => {
  const built = buildSupplierProxyPayload(value.value)
  return !!built?.custom_proxy
})

const testLocation = computed(() => {
  if (!testResult.value) return ''
  return [testResult.value.country, testResult.value.region, testResult.value.city].filter(Boolean).join(' ')
})

onBeforeUnmount(() => {
  quickInput.value = ''
})

function patch(partial: Partial<SupplyProxyConfigValue>) {
  clearQuickInput()
  testResult.value = null
  emit('update:modelValue', { ...value.value, ...partial })
}

function setMode(mode: SupplyProxyMode) {
  showPassword.value = false
  patch({ mode })
}

function toggleAuth(checked: boolean) {
  showPassword.value = false
  patch({
    showAuth: checked,
    ...(checked ? {} : { username: '', password: '' })
  })
}

function applyQuickParse() {
  parseError.value = ''
  parseSuccess.value = false
  testResult.value = null
  showPassword.value = false
  const raw = quickInput.value.trim()
  if (!raw) return
  const parsed = parseSupplyProxyUrl(raw)
  if (!parsed.ok) {
    emit('update:modelValue', createDefaultProxyConfig('custom'))
    parseError.value = t('supplyProxy.parseError')
    return
  }
  const hasAuth = !!(parsed.username && parsed.password)
  emit('update:modelValue', {
    ...value.value,
    mode: 'custom',
    protocol: parsed.protocol,
    host: parsed.host,
    port: parsed.port,
    showAuth: hasAuth,
    username: parsed.username,
    password: parsed.password
  })
  parseSuccess.value = true
}

function clearQuickInput() {
  quickInput.value = ''
  parseError.value = ''
  parseSuccess.value = false
}

async function runProxyTest() {
  const config = value.value
  const built = buildSupplierProxyPayload(config)
  if (!built?.custom_proxy || testing.value) return
  testing.value = true
  testResult.value = null
  try {
    const result = await supplierAPI.testProxy(built.custom_proxy)
    if (config === value.value) testResult.value = result
  } catch (err) {
    if (config !== value.value) return
    const msg = (err as { message?: string })?.message
    const secret = built.custom_proxy.password
    testResult.value = {
      success: false,
      message: msg && (!secret || !msg.includes(secret)) ? msg : t('supplyProxy.testFailed')
    }
  } finally {
    testing.value = false
  }
}
</script>

<style scoped>
.proxy-mode-card {
  display: flex;
  min-width: 0;
  align-items: flex-start;
  gap: 0.55rem;
  padding: 0.65rem 0.8rem;
  border: 1px solid var(--line);
  border-radius: 10px;
  cursor: pointer;
  transition: border-color 0.15s ease, background-color 0.15s ease;
}
.proxy-mode-card input {
  margin-top: 0.2rem;
  flex-shrink: 0;
  accent-color: rgb(37 99 235);
}
.proxy-mode-card:focus-within {
  outline: 2px solid rgb(59 130 246 / 40%);
  outline-offset: 2px;
}
.proxy-mode-card.active,
.proxy-mode-card:hover {
  border-color: rgb(59 130 246 / 75%);
  background: rgb(59 130 246 / 5%);
}
</style>
