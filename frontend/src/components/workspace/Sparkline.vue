<template>
  <svg class="sparkline" viewBox="0 0 76 20" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true">
    <template v-if="high">
      <polyline :points="points" stroke-linejoin="round" />
      <circle cx="73" :cy="y(values[values.length - 1])" r="2" fill="currentColor" stroke="none" />
    </template>
    <line v-else x1="2" y1="10" x2="74" y2="10" stroke-dasharray="4 2" opacity=".25" />
  </svg>
</template>

<script setup lang="ts">
import { computed } from 'vue'
const props = defineProps<{ values: number[] }>()
const high = computed(() => Math.max(...props.values, 0))
const y = (value: number) => 17 - 14 * value / (high.value || 1)
const points = computed(() => props.values.map((value, i) =>
  [2 + 71 * i / Math.max(props.values.length - 1, 1), y(value)].join(',')
).join(' '))
</script>

<style scoped>
.sparkline { width: 76px; max-width: 42%; height: 20px; }
</style>
