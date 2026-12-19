<template>
  <span class="availability" aria-hidden="true">
    <span class="bg-emerald-500" :style="portion(load.available)"></span>
    <span class="bg-amber-500" :style="portion(load.limited)"></span>
    <span class="bg-red-500" :style="portion(load.invalid)"></span>
  </span>
</template>

<script setup lang="ts">
import type { PlatformLoad } from '@/api/supplier'
const props = defineProps<{ load: PlatformLoad }>()
const portion = (count: number) => ({ width: 100 * count / (props.load.accounts || 1) + '%' })
</script>

<style scoped>
.availability { display: inline-flex; width: 64px; height: 6px; border-radius: 10px; background: var(--soft); overflow: hidden; }
</style>
