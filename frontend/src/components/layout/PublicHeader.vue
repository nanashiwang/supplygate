<template>
  <header class="flex min-h-14 items-center justify-between gap-3 border-b px-4 py-2 sm:px-6">
    <RouterLink to="/home" class="flex min-w-0 items-center gap-2">
      <BrandMark />
      <span class="truncate text-sm font-semibold">{{ app.siteName }}</span>
    </RouterLink>
    <nav class="flex shrink-0 items-center gap-1">
      <a v-if="docs" class="workspace-tool" :href="docs" target="_blank" rel="noopener noreferrer" :aria-label="t('nav.docs')">
        <BookOpen /><span class="hidden sm:inline">{{ t('nav.docs') }}</span>
      </a>
      <button class="workspace-icon" :aria-label="t(dark ? 'nav.lightMode' : 'nav.darkMode')" @click="toggleTheme">
        <Sun v-if="dark" /><Moon v-else />
      </button>
      <LocaleSwitcher />
      <slot />
    </nav>
  </header>
</template>

<script setup lang="ts">
import { useWorkspaceTheme } from '@/composables/useWorkspaceTheme'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { BookOpen, Moon, Sun } from '@lucide/vue'
import { useAppStore } from '@/stores/app'
import { sanitizeUrl } from '@/utils/url'
import BrandMark from '@/components/workspace/BrandMark.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'

const { t } = useI18n()
const app = useAppStore()
const docs = computed(() => sanitizeUrl(app.docUrl || '', { allowRelative: true }))
const { isDark: dark, toggleTheme } = useWorkspaceTheme()
</script>
