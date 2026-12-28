<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.createUser')"
    width="normal"
    @close="$emit('close')"
  >
    <form id="create-user-form" @submit.prevent="submit" class="space-y-5">
      <div>
        <label for="create-account" class="input-label">{{ t('auth.accountLabel') }}</label>
        <input id="create-account" v-model="form.username" type="text" required maxlength="100" autocomplete="off" autocapitalize="none" spellcheck="false" class="input" :placeholder="t('auth.accountPlaceholder')" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.password') }}</label>
        <div class="flex gap-2">
          <div class="relative flex-1">
            <input v-model="form.password" type="text" autocomplete="new-password" minlength="6" required class="input pr-10" :placeholder="t('admin.users.enterPassword')" />
          </div>
          <button type="button" @click="form.password = generateAccountPassword()" :aria-label="t('admin.users.generatePassword')" class="btn btn-secondary px-3">
            <Icon name="refresh" size="md" />
          </button>
        </div>
      </div>
      <WorkspaceRoleSelect v-model="form.role" />
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button @click="$emit('close')" type="button" class="btn btn-secondary">{{ t('common.cancel') }}</button>
        <button type="submit" form="create-user-form" :disabled="loading" class="btn btn-primary">
          {{ loading ? t('admin.users.creating') : t('common.create') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { validLoginName } from '@/utils/loginName'
import { generateAccountPassword } from './accountPassword'
import type { WorkspaceRole } from '@/types'
import WorkspaceRoleSelect from './WorkspaceRoleSelect.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits(['close', 'success'])
const { t } = useI18n()
const appStore = useAppStore()
const loading = ref(false)
const emptyForm = () => ({ username: '', password: '', role: 'user' as WorkspaceRole })
const form = reactive(emptyForm())

watch(() => props.show, () => Object.assign(form, emptyForm()))

async function submit() {
  if (loading.value) return
  if (!validLoginName(form.username)) {
    appStore.showError(t('auth.invalidAccount'))
    return
  }
  loading.value = true
  try {
    await adminAPI.users.create({
      username: form.username.trim(),
      password: form.password,
      ...(form.role === 'key_admin' && { role: form.role })
    })
    appStore.showSuccess(t('admin.users.userCreated'))
    emit('success')
    emit('close')
  } catch (error) {
    appStore.showError(extractI18nErrorMessage(error, t, 'auth.errors', t('auth.registrationFailed')))
  } finally {
    loading.value = false
  }
}
</script>
