import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import type { AccountPlatform } from '@/types'
import { supplierAPI, type PlatformLoad, type Workload } from '@/api/supplier'

export const platforms = [
  { id: 'antigravity', name: 'Antigravity', color: '#3898ff' },
  { id: 'anthropic', name: 'Claude', color: '#e17e5e' },
  { id: 'openai', name: 'OpenAI', color: 'currentColor' },
  { id: 'gemini', name: 'Gemini', color: '#6875ea' }
] as const

export function platformName(id: string) {
  return platforms.find(p => p.id === id)?.name ?? id
}

export const workloadRefresh = 15_000

// A single snapshot feeds the header, navigation and active page. Only the layout polls.
export const useWorkloadStore = defineStore('supplier-workload', () => {
  const data = ref<Workload>()
  const platform = ref<AccountPlatform | ''>('')
  const loading = ref(false)
  const failed = ref(false)
  let owner: number | undefined
  let request: AbortController | undefined

  function reset() {
    request?.abort()
    request = undefined
    owner = undefined
    data.value = undefined
    platform.value = ''
    failed.value = false
    loading.value = false
  }

  async function refresh(userId: number) {
    if (owner !== userId) reset()
    if (loading.value) return
    owner = userId
    const controller = new AbortController()
    request = controller
    loading.value = true
    try {
      const result = await supplierAPI.workload(controller.signal)
      if (request === controller) {
        data.value = result
        failed.value = false
      }
    } catch {
      if (request === controller) failed.value = true
    } finally {
      if (request === controller) loading.value = false
    }
  }

  const selected = computed(() => data.value?.platforms.find(p => p.platform === platform.value))
  const current = computed(() => platform.value ? selected.value : data.value?.total)
  const selectedName = computed(() => platformName(platform.value))
  const byPlatform = computed(() => new Map<string, PlatformLoad>(
    data.value?.platforms.map(p => [p.platform, p])
  ))
  return { data, platform, selectedName, current, byPlatform, loading, failed, refresh, reset }
})
