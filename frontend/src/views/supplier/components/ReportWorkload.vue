<template>
  <section class="workspace-panel spectrum space-y-4 !p-4">
    <div>
      <div class="workspace-tools">
        <h2>{{ t('monitor.current') }}</h2>
        <LoadStatus />
      </div>
      <p class="workspace-description mt-2">{{ t('monitor.window') }}</p>
    </div>
    <template v-if="load.data && load.current">
      <div class="workspace-box flex items-center justify-between gap-4 px-4">
        <div>
          <p class="workspace-caption">{{ t('report.live') }}</p>
          <p class="my-1 text-2xl font-semibold tabular-nums">{{ formatRate(load.current.rpm) }} <span class="workspace-description font-normal">RPM</span></p>
          <p class="workspace-caption">{{ compact(load.current.tpm) }} TPM · {{ t('report.capacity', { available: load.current.available, total: load.current.accounts }) }}</p>
        </div>
        <Sparkline class="!h-10 !w-40" :values="load.current.requests" />
      </div>
      <div>
        <div class="workspace-section !mb-2">
          {{ t('report.liveAll') }}
          <RouterLink class="inline-flex items-center gap-1 text-gray-950 dark:text-white" to="/supplier/dashboard">
            {{ t('report.viewLive') }} <ArrowRight :size="14" />
          </RouterLink>
        </div>
        <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
          <button v-for="row in load.data.platforms" :key="row.platform" :aria-pressed="load.platform === row.platform"
            class="workspace-box text-left" :class="{ 'is-selected': load.platform === row.platform }"
            @click="load.platform = load.platform === row.platform ? '' : row.platform">
            <span class="flex items-center gap-1.5 text-sm font-medium">
              <i class="workspace-dot" :class="row.available ? 'bg-emerald-500' : 'bg-gray-300'" />
              {{ platformName(row.platform) }}
            </span>
            <span class="workspace-caption mt-1 block tabular-nums">
              <strong class="text-gray-950 dark:text-white">{{ formatRate(row.rpm) }} RPM</strong>
              · {{ compact(row.tpm) }} TPM · {{ t('report.capacity', { available: row.available, total: row.accounts }) }}
            </span>
          </button>
        </div>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ArrowRight } from '@lucide/vue'
import { compact, formatRate } from '@/utils/supplierReport'
import { useWorkloadStore, platformName } from '@/stores/workload'
import Sparkline from '@/components/workspace/Sparkline.vue'
import LoadStatus from './LoadStatus.vue'
const { t } = useI18n()
const load = useWorkloadStore()
</script>
