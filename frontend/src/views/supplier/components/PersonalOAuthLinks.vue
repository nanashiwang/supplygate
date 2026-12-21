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
      <div class="workspace-caption">{{ link.mode === 'identity' ? t('supply.verifiedAt', { time: new Date(link.last_used_at || link.created_at).toLocaleString() }) : usage(link) }}</div>
      <div class="flex gap-3">
        <button v-if="!paused && link.mode === 'identity' && link.status === 'identity'" type="button" class="btn btn-secondary btn-sm" @click="emit('reverify', link.platform, link.id)">{{ t('supply.reverify') }}</button>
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
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { supplierAPI, type PersonalLink } from '@/api/supplier'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { platformName } from '@/stores/workload'
import { useAppStore } from '@/stores'

defineProps<{ paused: boolean }>()
const emit = defineEmits<{ reverify: [platform: PersonalLink['platform'], linkId: number] }>()
const { t } = useI18n()
const app = useAppStore()
const links = ref<PersonalLink[]>([])
const loadFailed = ref(false)
const removing = ref<PersonalLink | null>(null)
const saving = ref(false)
let revision = 0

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
</script>

<style scoped>
.link-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; border-top: 1px solid var(--line); padding-top: 12px; }
.link-status { background: var(--soft); padding: 2px 8px; font-size: 12px; border-radius: 7px; }
.link-status.approved { background: #dcfce7; color: #166534; }
.link-status.pending { background: #fef3c7; color: #92400e; }
.link-status.rejected { background: #ffe4e6; color: #9f1239; }
</style>
