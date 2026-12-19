<template>
  <AppLayout>
    <div class="space-y-6">
      <WorkspaceHeading :title="t('supplierProfile.title')" :description="t(profile?.account_submission_enabled ? 'supplierProfile.hintEnabled' : 'supplierProfile.hintPending')">
        <span v-if="profile" class="workspace-chip">
          <i class="workspace-dot" :class="profile.status === 'approved' ? 'bg-emerald-500' : profile.status === 'rejected' ? 'bg-red-500' : 'bg-amber-500'" />
          {{ t('pool.' + profile.status) }}
        </span>
      </WorkspaceHeading>
      <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
      <EmptyState v-else-if="failed" :title="t('workspace.loadFailed')" :action-text="t('workspace.retry')" @action="loadProfile" />
      <form v-else class="workspace-panel max-w-4xl space-y-5" @submit.prevent="submit">
        <p v-if="profile?.review_note" class="workspace-box text-sm">{{ t('supplierProfile.note') }} · {{ profile.review_note }}</p>
        <div class="grid gap-4 md:grid-cols-2">
          <label>
            <span class="input-label">{{ t('supplierProfile.name') }}</span>
            <input v-model="form.company_name" class="input" required maxlength="120" autocomplete="organization">
          </label>
          <label>
            <span class="input-label">{{ t('supplierProfile.contact') }}</span>
            <input v-model="form.contact_name" class="input" autocomplete="name">
          </label>
          <label>
            <span class="input-label">{{ t('supplierProfile.email') }}</span>
            <input v-model="form.contact_email" class="input" type="email" autocomplete="email">
          </label>
          <label>
            <span class="input-label">{{ t('supplierProfile.phone') }}</span>
            <input v-model="form.contact_phone" class="input" type="tel" autocomplete="tel">
          </label>
        </div>
        <label class="block">
          <span class="input-label">{{ t('supplierProfile.notes') }}</span>
          <textarea v-model="form.notes" class="input min-h-28" :placeholder="t('supplierProfile.notesPlaceholder')"></textarea>
        </label>
        <div class="flex justify-end">
          <button class="btn btn-primary" :disabled="saving || !form.company_name.trim()">
            {{ t(saving ? 'common.loading' : 'supplierProfile.save') }}
          </button>
        </div>
      </form>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import { supplierAPI, type SupplierProfile } from '@/api'
import { useAppStore } from '@/stores'

const { t } = useI18n()
const app = useAppStore()
const profile = ref<SupplierProfile>()
const loading = ref(true)
const failed = ref(false)
const saving = ref(false)
const form = reactive({ company_name: '', contact_name: '', contact_email: '', contact_phone: '', notes: '' })

function fillProfile(data: SupplierProfile) {
  profile.value = data
  form.company_name = data.company_name || ''
  form.contact_name = data.contact_name || ''
  form.contact_email = data.contact_email || ''
  form.contact_phone = data.contact_phone || ''
  form.notes = data.notes || ''
}

async function loadProfile() {
  loading.value = true
  failed.value = false
  try {
    fillProfile(await supplierAPI.getProfile())
  } catch (error) {
    // A supplier without a profile still needs the first-time application form.
    failed.value = (error as { reason?: string }).reason !== 'SUPPLIER_PROFILE_NOT_FOUND'
    profile.value = undefined
  } finally {
    loading.value = false
  }
}
async function submit() {
  if (saving.value) return
  saving.value = true
  const enabled = profile.value?.account_submission_enabled
  try {
    const updated = await supplierAPI.updateProfile(form)
    fillProfile(updated)
    app.showSuccess(t(enabled || updated.account_submission_enabled ? 'supplierProfile.submitted' : 'supplierProfile.waiting'))
  } catch {
    app.showError(t('supplierProfile.failed'))
  } finally {
    saving.value = false
  }
}
onMounted(loadProfile)
</script>
