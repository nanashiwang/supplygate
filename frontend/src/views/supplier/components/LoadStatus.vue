<template>
  <button
    class="workspace-chip hover:bg-gray-50 dark:hover:bg-dark-800"
    :disabled="load.loading"
    :title="t('monitor.refresh')"
    @click="auth.user && load.refresh(auth.user.id)"
  >
    <span class="workspace-dot" :class="load.failed ? 'bg-amber-500' : load.data ? 'bg-emerald-500' : 'bg-gray-300'"></span>
    <span v-if="load.failed">{{ load.data ? t('workspace.refreshFailed') : t('workspace.loadFailed') }} · {{ t('workspace.retry') }}</span>
    <template v-else-if="load.data">
      {{ load.selectedName || t('monitor.system') }} · {{ t('monitor.live') }} ·
      {{ t('monitor.observed', { time: load.data.observed_at.slice(11, 19) }) }}
    </template>
    <span v-else>{{ t('common.loading') }}</span>
  </button>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useWorkloadStore } from '@/stores/workload'
import { useAuthStore } from '@/stores'
const { t } = useI18n()
const auth = useAuthStore()
const load = useWorkloadStore()
</script>
