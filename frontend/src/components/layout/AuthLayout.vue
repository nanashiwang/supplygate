<template>
  <div class="auth-shell">
    <PublicHeader />
    <main class="flex flex-1 items-center justify-center px-4 py-10">
      <div class="w-full max-w-[430px]">
        <div class="workspace-panel auth-panel">
          <BrandMark class="mx-auto mb-5" />
          <slot />
        </div>
        <div v-if="$slots.footer" class="mt-5 text-center text-sm"><slot name="footer" /></div>
      </div>
    </main>
    <div class="workspace-caption pb-5 text-center">&copy; {{ new Date().getFullYear() }} {{ app.siteName }}</div>
  </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { useAppStore } from '@/stores/app'
import BrandMark from '@/components/workspace/BrandMark.vue'
import PublicHeader from './PublicHeader.vue'

const app = useAppStore()
onMounted(() => { void app.fetchPublicSettings() })
</script>

<style scoped>
.auth-shell { min-height: 100dvh; display: flex; flex-direction: column; }
.auth-shell :deep(header) { background: var(--panel); }
.auth-panel { padding: clamp(20px, 5vw, 32px); }
.auth-panel :deep(.input) { min-height: 40px; }
.auth-panel :deep(h1) { letter-spacing: -.03em; }
.auth-panel :deep(.btn-primary) { min-height: 40px; }
</style>
