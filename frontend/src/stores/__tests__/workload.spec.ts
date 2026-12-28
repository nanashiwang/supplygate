import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { supplierAPI, type Workload } from '@/api/supplier'
import { adminPlatformOptions, platforms } from '@/constants/platforms'
import { useWorkloadStore } from '@/stores/workload'

vi.mock('@/api/supplier', () => ({ supplierAPI: { workload: vi.fn() } }))
function snapshot(count: number) {
  return { total: { accounts: count }, platforms: [{ platform: 'openai', accounts: count - 1 }] } as Workload
}
describe('supplier workload snapshot', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.mocked(supplierAPI.workload).mockReset()
  })

  it('keeps the same three platforms in the workspace and includes Antigravity for admins', () => {
    expect(platforms.map(p => p.name)).toEqual(['Claude', 'OpenAI', 'Gemini'])
    expect(adminPlatformOptions.map(p => p.value)).toEqual(['anthropic', 'openai', 'gemini', 'antigravity'])
  })

  it('hides retired workload rows from older responses without losing totals', async () => {
    const store = useWorkloadStore()
    const result = snapshot(6)
    const row = result.platforms[0]
    result.platforms.push({ ...row, platform: 'antigravity', accounts: 1 })
    vi.mocked(supplierAPI.workload).mockResolvedValue(result)

    await store.refresh(4)

    expect(store.data?.platforms).toEqual([row])
    expect(store.byPlatform.has('antigravity')).toBe(false)
    expect(store.current?.accounts).toBe(6)
  })

  it('shares a single in-flight request, then filters without reloading', async () => {
    const store = useWorkloadStore()
    vi.mocked(supplierAPI.workload).mockResolvedValue(snapshot(6))
    await Promise.all([store.refresh(4), store.refresh(4)])
    expect(store.current?.accounts).toBe(6)
    store.platform = 'openai'
    expect(store.current?.accounts).toBe(5)
    expect(supplierAPI.workload).toHaveBeenCalledTimes(1)
  })

  it('discards late responses from a previous login and resets platform selection', async () => {
    const store = useWorkloadStore()
    let resolveFirst!: (value: Workload) => void
    vi.mocked(supplierAPI.workload)
      .mockImplementationOnce(() => new Promise(resolve => { resolveFirst = resolve }))
      .mockResolvedValueOnce(snapshot(2))
    const first = store.refresh(4)
    store.platform = 'openai'
    await store.refresh(7)
    expect(vi.mocked(supplierAPI.workload).mock.calls[0][0]?.aborted).toBe(true)
    resolveFirst(snapshot(5))
    await first
    expect(store.platform).toBe('')
    expect(store.current?.accounts).toBe(2)
    store.reset()
    expect(store.data).toBeUndefined()
    expect(store.loading).toBe(false)
  })

  it('shows stale data on an error without silently substituting zeros', async () => {
    const store = useWorkloadStore()
    vi.mocked(supplierAPI.workload).mockResolvedValueOnce(snapshot(6)).mockRejectedValueOnce(new Error())
    await store.refresh(4)
    await store.refresh(4)
    expect(store.current?.accounts).toBe(6)
    expect(store.failed).toBe(true)
    vi.mocked(supplierAPI.workload).mockResolvedValueOnce(snapshot(3))
    await store.refresh(4)
    expect(store.failed).toBe(false)
    expect(store.current?.accounts).toBe(3)
  })
})
