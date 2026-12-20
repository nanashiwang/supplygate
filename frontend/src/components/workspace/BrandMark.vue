<template>
  <img class="brand-mark object-contain" :src="logo || '/mark.svg'" alt="" />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useAppStore } from '@/stores/app'
import { sanitizeUrl } from '@/utils/url'

const app = useAppStore()
const logo = computed(() => sanitizeUrl(app.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
</script>

<style scoped>
.brand-mark { width: 32px; height: 32px; flex: none; border-radius: 10px; }
</style>
