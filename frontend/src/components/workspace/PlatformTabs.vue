<template>
  <div class="platform-tabs scrollbar-hide" role="group" :aria-label="t('workspace.platforms')">
    <button :aria-pressed="!load.platform" @click="load.platform = ''">{{ t('common.all') }}</button>
    <button
      v-for="platform in platforms"
      :key="platform.id"
      :aria-pressed="load.platform === platform.id"
      @click="load.platform = platform.id"
    >
      <PlatformIcon :platform="platform.id" :style="{color:platform.color}" />
      {{ platform.name }}
      <span v-if="load.data && load.platform === platform.id">
        {{ t('workspace.inUse', { count: load.current?.available ?? 0 }) }}
      </span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { platforms } from '@/constants/platforms'
import { useWorkloadStore } from '@/stores/workload'

const { t } = useI18n()
const load = useWorkloadStore()
</script>

<style scoped>
.platform-tabs {
  display: inline-flex;
  padding: 2px;
  min-width: 0;
  border: 1px solid var(--line);
  border-radius: 99px;
  overflow-x: auto;
  background: var(--canvas);
}
button {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 26px;
  font-size: 12px;
  color: var(--muted);
  padding: 0 12px;
  border-radius: 99px;
  white-space: nowrap;
  font-weight: 500;
  outline-offset: -1px;
}
button:hover { color: var(--ink); }
button[aria-pressed=true] {
  background: var(--panel);
  box-shadow: var(--elevation);
  color: var(--ink);
  font-weight: 600;
  outline: 1px solid rgb(56 189 248 / 40%);
}
button:focus-visible { outline: 2px solid var(--muted); }
button span { font-size: 10px; line-height: 14px; padding: 0 6px; border-radius: 10px; color: #0369a1; background: #e0f2fe; }
@media (max-width: 580px) {
  .platform-tabs { justify-content: space-between; }
  button { gap: 4px; padding-inline: 6px; font-size: 11px; }
  button span { display: none; }
  button :deep(svg) { width: 12px; height: 12px; }
}
@media (max-width: 360px) {
  button { padding-inline: 5px; }
  button :deep(svg) { display: none; }
}
</style>
