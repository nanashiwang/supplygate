<template>
  <label class="block">
    <span class="input-label">{{ t('admin.users.columns.role') }}</span>
    <select v-model="role" class="input">
      <option value="user">{{ t('admin.users.roles.user') }}</option>
      <option value="key_admin">{{ t('admin.users.roles.key_admin') }}</option>
    </select>
    <span class="input-hint block">
      {{ t(revoking && role === 'user' ? 'admin.users.revokeKeyAccessHint' : 'admin.users.keyAdminHint') }}
    </span>
  </label>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { WorkspaceRole } from '@/types'

defineProps<{ revoking?: boolean }>()
const role = defineModel<WorkspaceRole>({ required: true })
const { t } = useI18n()
</script>
