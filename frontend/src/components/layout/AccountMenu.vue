<template>
  <div v-if="user" ref="menu" class="relative" @keydown.esc="close">
    <button
      ref="trigger" type="button" class="account-trigger"
      :aria-expanded="open" :aria-label="t('nav.myAccount')" @click="open = !open"
    >
      <span class="avatar">
        <img v-if="user.avatar_url" :src="user.avatar_url" alt="" class="h-full w-full object-cover" />
        <CircleUserRound v-else :size="16" />
      </span>
      <span v-if="!compact" class="min-w-0 flex-1 text-left">
        <span class="block truncate text-sm font-medium">{{ user.username || user.email }}</span>
        <span class="workspace-caption block truncate">{{ roleLabel }}</span>
      </span>
      <ChevronsUpDown v-if="!compact" :size="16" />
    </button>
    <div v-if="open" class="account-popup" :class="{ compact }">
      <div class="border-b px-3 py-2 text-sm">
        <p class="truncate font-medium">{{ user.email }}</p>
        <div class="mt-1 flex items-center justify-between text-xs">
          <span class="workspace-caption">{{ t('common.balance') }}</span>
          <span class="tabular-nums">${{ (user.balance || 0).toFixed(2) }}</span>
        </div>
      </div>
      <div class="space-y-0.5 p-1">
        <RouterLink to="/profile" class="sidebar-link" @click="close"><UserRound />{{ t('nav.profile') }}</RouterLink>
        <RouterLink v-if="auth.hasSupplierProfile && !auth.isAdmin" to="/supplier/profile" class="sidebar-link" @click="close"><Building2 />{{ t('supplier.dashboard.profile') }}</RouterLink>
        <RouterLink to="/keys" class="sidebar-link" @click="close"><KeyRound />{{ t('nav.apiKeys') }}</RouterLink>
        <RouterLink v-if="!auth.isSimpleMode" to="/subscriptions" class="sidebar-link" @click="close"><CreditCard />{{ t('nav.mySubscriptions') }}</RouterLink>
        <a v-if="auth.isAdmin" href="https://github.com/hlaym129-stack/supplygate" target="_blank" rel="noopener noreferrer" class="sidebar-link" @click="close"><ExternalLink />GitHub</a>
        <button class="sidebar-link" @click="toggleTheme">
          <Sun v-if="isDark" /><Moon v-else />{{ t(isDark ? 'nav.lightMode' : 'nav.darkMode') }}
        </button>
        <button class="sidebar-link" @click="setLocale(locale === 'zh' ? 'en' : 'zh')">
          <Languages />{{ locale === 'zh' ? 'English' : '简体中文' }}
        </button>
      </div>
      <p v-if="app.contactInfo" class="workspace-caption break-words border-t px-3 py-2">{{ t('common.contactSupport') }} · {{ app.contactInfo }}</p>
      <div class="border-t p-1">
        <button class="sidebar-link" @click="logout"><LogOut />{{ t('nav.logout') }}</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useWorkspaceTheme } from '@/composables/useWorkspaceTheme'
import { computed, ref } from 'vue'
import { onClickOutside } from '@vueuse/core'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Building2, ChevronsUpDown, CircleUserRound, CreditCard, ExternalLink, KeyRound, Languages, LogOut, Moon, Sun, UserRound } from '@lucide/vue'
import { useAppStore, useAuthStore } from '@/stores'
import { setLocale } from '@/i18n'

defineProps<{ compact: boolean }>()
const { t, locale } = useI18n()
const router = useRouter()
const auth = useAuthStore()
const app = useAppStore()
const user = computed(() => auth.user)
const roleLabel = computed(() => {
  if (auth.isAdmin) return t('profile.administrator')
  if (auth.isSupplier) return t('profile.supplier')
  if (auth.hasSupplierProfile) return t('profile.supplier') + ' · ' + t('workspace.review')
  return t('profile.user')
})
const menu = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()
const open = ref(false)
const { isDark, toggleTheme } = useWorkspaceTheme()

onClickOutside(menu, () => { open.value = false })

function close() {
  open.value = false
  app.setMobileOpen(false)
  trigger.value?.focus()
}
async function logout() {
  close()
  try { await auth.logout() } finally { await router.push('/login') }
}
</script>

<style scoped>
.account-trigger { display: flex; align-items: center; gap: 8px; width: 100%; padding: 6px 8px; border-radius: 8px; }
.account-trigger:hover, .account-trigger[aria-expanded=true], .avatar { background: var(--soft); }
.avatar { width: 32px; height: 32px; border: 1px solid var(--line); border-radius: 10px; display: grid; place-items: center; overflow: hidden; }
.account-popup {
  position: absolute;
  z-index: 2;
  bottom: calc(100% + 8px);
  left: 0;
  width: min(252px, calc(100vw - 32px));
  max-height: calc(100dvh - 122px);
  overflow: auto;
  border-radius: 12px;
  border: 1px solid var(--line);
  background: var(--panel);
  box-shadow: 0 5px 20px #0002;
}
.account-popup.compact { left: 50px; bottom: 0; }
.account-popup svg { width: 16px; height: 16px; }
</style>
