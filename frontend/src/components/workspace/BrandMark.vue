<template>
  <img v-if="logo" class="brand-mark object-contain" :src="logo" alt="" />
  <span v-else class="brand-mark grid place-items-center bg-neutral-900 text-white dark:bg-neutral-100 dark:text-black" aria-hidden="true">
    <Layers :size="16" />
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Layers } from '@lucide/vue'
import { useAppStore } from '@/stores/app'
import { sanitizeUrl } from '@/utils/url'

const app = useAppStore()
const logo = computed(() => sanitizeUrl(app.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
</script>

<style scoped>
.brand-mark { width: 32px; height: 32px; flex: none; border-radius: 10px; }
</style>
