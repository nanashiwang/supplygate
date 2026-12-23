<template>
  <AppLayout v-if="auth.isAuthenticated">
    <PlatformUsageBoard />
  </AppLayout>
  <div v-else class="public-usage">
    <PublicHeader>
      <RouterLink to="/login" class="btn btn-primary btn-sm ml-1">{{ t('home.login') }}</RouterLink>
    </PublicHeader>
    <main class="mx-auto max-w-[1400px] px-4 py-6 sm:px-8 sm:py-8">
      <PlatformUsageBoard />
    </main>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import AppLayout from '@/components/layout/AppLayout.vue'
import PublicHeader from '@/components/layout/PublicHeader.vue'
import PlatformUsageBoard from '@/components/platform/PlatformUsageBoard.vue'

const { t } = useI18n()
const auth = useAuthStore()
</script>

<style scoped>
.public-usage { min-height: 100dvh; }
.public-usage :deep(header) { background: var(--panel); }
</style>
