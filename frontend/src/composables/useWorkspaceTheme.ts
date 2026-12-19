import { readonly, ref } from 'vue'
import { createSharedComposable, useMutationObserver } from '@vueuse/core'

// main.ts applies the initial theme before Vue mounts. Keep charts, public
// pages, and the account menu in sync when the class changes afterwards.
export const useWorkspaceTheme = createSharedComposable(() => {
  const root = document.documentElement
  const isDark = ref(root.classList.contains('dark'))
  useMutationObserver(root, () => { isDark.value = root.classList.contains('dark') },
    { attributes: true, attributeFilter: ['class'] })
  function toggleTheme() {
    isDark.value = root.classList.toggle('dark')
    localStorage.setItem('theme', isDark.value ? 'dark' : 'light')
  }
  return { isDark: readonly(isDark), toggleTheme }
})
