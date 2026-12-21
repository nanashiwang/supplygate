<template>
  <section v-if="links.length || loadFailed" class="workspace-box space-y-3" aria-live="polite">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
      <h2 class="font-semibold">{{ t('supply.myLinks') }}</h2>
      <span class="workspace-caption">{{ t('supply.onlyYou') }}</span>
    </div>
    <p v-if="loadFailed" role="alert" class="text-sm">
      {{ t('supply.linkLoadFailed') }}
      <button class="underline" type="button" @click="refresh">{{ t('supply.oauthRetry') }}</button>
    </p>
    <div v-for="link in links" :key="link.id" class="link-row">
      <div class="flex flex-wrap items-center gap-2">
        <PlatformIcon :platform="link.platform" size="sm" />
        <b class="text-sm">{{ platformName(link.platform) }}</b>
        <span class="workspace-caption">{{ t('supply.linkMode.' + link.mode) }}</span>
        <span class="link-status" :class="link.status">{{ t('supply.linkStatus.' + link.status) }}</span>
      </div>
      <div class="workspace-caption">{{ link.mode === 'identity' ? new Date(link.created_at).toLocaleDateString() : usage(link) }}</div>
      <div class="flex gap-3">
        <button v-if="link.mode !== 'identity' && link.status === 'approved' && !paused" type="button" class="btn btn-secondary btn-sm" @click="open(link)">
          {{ t('supply.tryModel') }}<ArrowUpRight :size="14" />
        </button>
        <button type="button" class="text-xs text-rose-600" @click="removing = link">{{ t('supply.disconnect') }}</button>
      </div>
    </div>
  </section>
  <BaseDialog v-if="removing" :show="true" :title="t('supply.disconnect')" width="narrow" @close="!saving && (removing = null)">
    <div class="flex items-center gap-2 font-medium">
      <PlatformIcon :platform="removing.platform" />{{ platformName(removing.platform) }}
    </div>
    <p class="workspace-caption mt-3 leading-5">{{ t(removing.mode === 'identity' ? 'supply.identityDisconnect' : 'supply.disconnectHint') }}</p>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="removing = null">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-danger" :disabled="saving" @click="disconnect">{{ t('supply.disconnect') }}</button>
      </div>
    </template>
  </BaseDialog>
  <BaseDialog v-if="active" :show="true" :title="platformName(active.platform) + ' · ' + t('supply.linkMode.' + active.mode)" @close="close">
    <form id="private-oauth-request" class="space-y-4" autocomplete="off" @submit.prevent="send">
      <label class="block">
        <span class="input-label">{{ t('supply.chooseModel') }}</span>
        <select v-model="model" class="input" required :disabled="!models.length || saving">
          <option v-if="!models.length" value="">{{ t(fetching ? 'common.loading' : 'supply.noModels') }}</option>
          <option v-for="id in models" :key="id" :value="id">{{ id }}</option>
        </select>
      </label>
      <label class="block">
        <span class="input-label">{{ t('supply.prompt') }}</span>
        <textarea v-model="prompt" class="input h-auto resize-y" maxlength="2000" rows="4" :disabled="saving" required />
      </label>
      <label class="flex items-start gap-2 text-sm">
        <input v-model="consent" class="mt-1 accent-gray-900" type="checkbox" :disabled="saving" required />
        <span>{{ t('supply.usageConsent') }}</span>
      </label>
      <p v-if="error" class="text-sm text-rose-600" role="alert">{{ error }}</p>
      <div v-if="result" class="rounded-lg border p-3" role="status">
        <div class="flex flex-wrap justify-between gap-1 text-xs">
          <b>{{ t('supply.aiAnswer') }}</b>
          <span class="workspace-caption">{{ usage({ ...result, requests: 1 }) }}</span>
        </div>
        <p class="mt-2 max-h-72 overflow-auto whitespace-pre-wrap break-words text-sm">{{ result.text || t('supply.noOutput') }}</p>
      </div>
    </form>
    <template #footer>
      <div class="flex justify-end gap-2">
        <button class="btn btn-secondary" type="button" :disabled="saving" @click="close">{{ t('common.close') }}</button>
        <button class="btn btn-primary" type="submit" form="private-oauth-request" :disabled="!canSend">
          {{ t(saving ? 'supply.sending' : 'supply.send') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpRight } from '@lucide/vue'
import { supplierAPI, type PersonalLink, type PersonalAnswer } from '@/api/supplier'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { platformName } from '@/stores/workload'
import { useAppStore } from '@/stores'

const props = defineProps<{ paused: boolean }>()
const { t } = useI18n()
const app = useAppStore()
const links = ref<PersonalLink[]>([])
const loadFailed = ref(false)
const removing = ref<PersonalLink | null>(null)
const active = ref<PersonalLink | null>(null)
const model = ref('')
const models = ref<string[]>([])
const prompt = ref('')
const consent = ref(false)
const saving = ref(false)
const fetching = ref(false)
const result = ref<PersonalAnswer>()
const error = ref('')
let revision = 0
const canSend = computed(() => !props.paused && !saving.value && !!model.value && models.value.includes(model.value)
  && !!prompt.value.trim() && consent.value && active.value?.status === 'approved')

function usage(data: Pick<PersonalLink, 'requests' | 'input_tokens' | 'output_tokens'>) {
  return t('supply.privateUsage', {
    requests: data.requests.toLocaleString(), input: data.input_tokens.toLocaleString(), output: data.output_tokens.toLocaleString()
  })
}

async function refresh() {
  const next = ++revision
  try {
    const items = await supplierAPI.personalLinks()
    if (next === revision) {
      links.value = items
      loadFailed.value = false
    }
  } catch {
    if (next === revision) loadFailed.value = true
  }
}
defineExpose({ refresh })
onMounted(refresh)

async function disconnect() {
  if (!removing.value || saving.value) return
  saving.value = true
  const link = removing.value
  try {
    const data = await supplierAPI.disconnectLink(link.id)
    if (!data.remote_revoked && link.mode !== 'identity' && link.status !== 'rejected') {
      app.showWarning(t('supply.remotePending'), 9000)
    } else app.showSuccess(t('supply.disconnected'))
    removing.value = null
    links.value = links.value.filter(item => item.id !== link.id)
    await refresh()
  } catch {
    app.showError(t('supply.withdrawFailed'))
  } finally {
    saving.value = false
  }
}

function close() {
  if (saving.value) return
  active.value = null
  result.value = undefined
  model.value = prompt.value = error.value = ''
  models.value = []
  consent.value = fetching.value = false
}

async function open(link: PersonalLink) {
  if (active.value || link.status !== 'approved' || props.paused) return
  active.value = link
  fetching.value = true
  try {
    const items = await supplierAPI.personalModels(link.id)
    if (active.value?.id === link.id) {
      models.value = items
      model.value = items[0] ?? ''
    }
  } catch {
    if (active.value?.id === link.id) error.value = t('supply.privateFailed')
  } finally {
    if (active.value?.id === link.id) fetching.value = false
  }
}

async function send() {
  if (!active.value || !canSend.value) return
  saving.value = true
  result.value = undefined
  error.value = ''
  try {
    result.value = await supplierAPI.invokePersonal(active.value.id, model.value, prompt.value.trim())
    void refresh()
  } catch {
    error.value = t('supply.privateFailed')
  } finally {
    saving.value = consent.value = false
  }
}
</script>

<style scoped>
.link-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; border-top: 1px solid var(--line); padding-top: 12px; }
.link-status { background: var(--soft); padding: 2px 8px; font-size: 12px; border-radius: 7px; }
.link-status.approved { background: #dcfce7; color: #166534; }
.link-status.pending { background: #fef3c7; color: #92400e; }
.link-status.rejected { background: #ffe4e6; color: #9f1239; }
</style>
