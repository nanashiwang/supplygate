<template>
  <section class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
    <div class="font-semibold">{{ t('market.geminiAuth') }}</div>
    <fieldset class="min-w-0 space-y-3" :disabled="busy">
      <div class="flex flex-wrap gap-4">
        <label v-for="item in kinds" :key="item.id" class="flex items-center gap-2">
          <input v-model="kind" type="radio" name="gemini-subscription" :value="item.id">
          {{ item.title }}
        </label>
      </div>
      <label class="block">
        {{ t('market.geminiProject') }}
        <input v-model.trim="project" class="input mt-1" autocomplete="off" placeholder="example-project" maxlength="30">
      </label>
      <p class="workspace-caption">{{ t('market.geminiHelp') }}</p>
      <div class="flex flex-wrap items-center gap-3">
        <button type="button" class="btn btn-secondary btn-sm" data-gemini-start
          :disabled="!validProject" @click="start">{{ t(link || grant ? 'market.regenerate' : 'market.generate') }}</button>
        <a v-if="link" class="btn btn-primary btn-sm" target="_blank" rel="noopener noreferrer"
          :href="link.authorization_url">{{ t('market.authorize') }}</a>
      </div>
      <p v-if="!validProject" class="text-xs text-rose-600">{{ t('market.invalidProject') }}</p>
      <template v-if="link">
        <label class="block">{{ t('market.geminiCode') }}
          <input v-model.trim="code" type="password" class="input mt-1" autocomplete="off" spellcheck="false"
            data-gemini-code @keydown.enter.prevent="complete">
        </label>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="!code" data-gemini-complete
          @click="complete">{{ t('market.verifyCode') }}</button>
      </template>
    </fieldset>
    <p v-if="busy" role="status" class="workspace-caption">{{ t('market.authorizing') }}</p>
    <p v-if="grant" role="status" class="text-emerald-700 dark:text-emerald-400">{{ t('market.authorizedProject', { project: grant.project_id }) }}</p>
    <p v-if="error" role="alert" class="text-rose-600">{{ error }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { supplyCatalogAPI, type ProjectGrant, type ProjectStart } from '@/api/supplyCatalog'

const props = defineProps<{ channel: string }>()
const grant = defineModel<ProjectGrant>()
const { t } = useI18n()
const kinds = [{ id: 'google_one', title: 'Google One' }, { id: 'code_assist', title: 'Code Assist' }] as const
const kind = ref<(typeof kinds)[number]['id']>('google_one')
const project = ref('')
const validProject = computed(() => !project.value || /^[a-z][a-z0-9-]{4,28}[a-z0-9]$/.test(project.value))
const link = ref<ProjectStart>()
const code = ref('')
const busy = ref(false)
const error = ref('')
let disposed = false

function cancel(id: string) {
  void supplyCatalogAPI.cancelProject(id).catch(() => {})
}

function reset() {
  if (grant.value) cancel(grant.value.grant_id)
  grant.value = undefined
  link.value = undefined
  code.value = error.value = ''
}
watch([kind, project], reset)
onBeforeUnmount(() => {
  disposed = true
  reset()
})

async function start() {
  if (busy.value || !validProject.value) return
  reset()
  busy.value = true
  try {
    const data = await supplyCatalogAPI.startGemini(props.channel, kind.value, project.value)
    if (!disposed) link.value = data
  } catch (cause) {
    error.value = (cause as Error).message || t('market.failed')
  } finally {
    busy.value = false
  }
}

async function complete() {
  if (busy.value || !link.value || !code.value) return
  const state = link.value.state
  let value = code.value
  if (/^https?:\/\//i.test(value)) {
    try {
      const params = new URL(value).searchParams
      if (params.get('state') !== state || !params.get('code')) throw new Error()
      value = params.get('code')!
    } catch {
      error.value = t('market.staleCode')
      return
    }
  }
  busy.value = true
  code.value = error.value = ''
  link.value = undefined
  try {
    const result = await supplyCatalogAPI.completeGemini(state, value)
    if (disposed) cancel(result.grant_id)
    else grant.value = result
  } catch (cause) {
    error.value = (cause as Error).message || t('market.failed')
  } finally {
    busy.value = false
  }
}
</script>
