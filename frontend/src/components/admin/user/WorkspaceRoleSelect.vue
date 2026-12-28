<template>
  <fieldset class="min-w-0">
    <legend class="input-label">{{ t('admin.users.columns.role') }}</legend>
    <div class="grid grid-cols-2 gap-2">
      <label
        v-for="option in roles"
        :key="option"
        class="flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm font-medium"
        :class="role === option
          ? 'border-blue-500 bg-blue-50 text-blue-700 dark:bg-blue-900/20 dark:text-blue-300'
          : 'border-gray-200 text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700'"
      >
        <input v-model="role" type="radio" name="workspace-role" :value="option" class="accent-blue-600" />
        {{ t('admin.users.roles.' + option) }}
      </label>
    </div>
    <p class="input-hint">
      {{ t(revoking && role === 'user' ? 'admin.users.revokeKeyAccessHint' : 'admin.users.keyAdminHint') }}
    </p>
  </fieldset>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { WorkspaceRole } from '@/types'

defineProps<{ revoking?: boolean }>()
const role = defineModel<WorkspaceRole>({ required: true })
const roles: WorkspaceRole[] = ['user', 'key_admin']
const { t } = useI18n()
</script>
