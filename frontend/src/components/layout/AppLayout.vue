<template>
  <div class="workspace">
    <AppSidebar />
    <div class="workspace-frame" :class="{ 'is-compact': app.sidebarCollapsed }" :inert="app.mobileOpen">
      <AppHeader :title="title" />
      <main class="workspace-body" :class="{ 'has-heading': showHeading }">
        <WorkspaceHeading v-if="showHeading" :title="title" :description="description" class="mb-6" />
        <slot />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import { computed, onMounted, watch } from 'vue'
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore, useAuthStore, useAdminSettingsStore, useOnboardingStore } from '@/stores'
import { useWorkloadStore, workloadRefresh } from '@/stores/workload'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import WorkspaceHeading from '@/components/workspace/WorkspaceHeading.vue'
import AppSidebar from './AppSidebar.vue'
import AppHeader from './AppHeader.vue'

const app = useAppStore()
const auth = useAuthStore()
const admin = useAdminSettingsStore()
const route = useRoute()
const { t } = useI18n()
const load = useWorkloadStore()
const visibility = useDocumentVisibility()

const title = computed(() => {
  if (route.name === 'CustomPage') {
    const items = app.cachedPublicSettings?.custom_menu_items ?? []
    const match = items.find(item => item.id === route.params.id)
      ?? (auth.isAdmin && admin.customMenuItems.find(item => item.id === route.params.id))
    if (match && match.label) return match.label
  }
  return route.meta.titleKey ? t(String(route.meta.titleKey)) : String(route.meta.title || '')
})
const description = computed(() => route.meta.descriptionKey ? t(String(route.meta.descriptionKey)) : '')
const showHeading = computed(() => Boolean(description.value) &&
  !route.path.startsWith('/supplier/') && !route.path.startsWith('/supplier-marketplace') &&
  !['/admin/ops', '/admin/risk-control', '/available-channels-legacy/detail'].includes(route.path)
)

function refresh() {
  if (auth.user && visibility.value === 'visible') void load.refresh(auth.user.id)
}
const poll = useIntervalFn(refresh, workloadRefresh, { immediate: false })
watch([() => auth.user?.id, () => !auth.isAdmin, visibility],
  ([id, supplier, visible]) => {
    if (!supplier || !id) load.reset()
    if (id && supplier && visible === 'visible' && route.name !== 'PlatformUsage') {
      refresh()
      poll.resume()
    } else poll.pause()
  }, { immediate: true })

const { replayTour } = useOnboardingTour({
  storageKey: auth.isAdmin ? 'admin_guide' : 'user_guide',
  autoStart: false
})
const onboarding = useOnboardingStore()
onMounted(() => onboarding.setReplayCallback(replayTour))
defineExpose({ replayTour })
</script>
