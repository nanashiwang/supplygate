import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, put, post } = vi.hoisted(() => ({
  get: vi.fn(),
  put: vi.fn(),
  post: vi.fn(),
}))

vi.mock('@/api/client', () => ({
  apiClient: {
    get,
    put,
    post,
  },
}))

import { supplierAPI } from '@/api/supplier'
import { suppliersAPI } from '@/api/admin/suppliers'

describe('supplier api', () => {
  beforeEach(() => {
    get.mockReset()
    put.mockReset()
    post.mockReset()
  })

  it('rejects malformed pricing responses instead of silently switching to reference prices', async () => {
    get.mockResolvedValue({ data: null })
    put.mockResolvedValue({ data: {} })
    await expect(supplierAPI.defaultPricing()).rejects.toThrow()
    await expect(suppliersAPI.getDefaultPricing()).rejects.toThrow()
    await expect(suppliersAPI.setDefaultPricing([])).rejects.toThrow()
    get.mockResolvedValue({ data: [] })
    await expect(supplierAPI.defaultPricing()).resolves.toEqual([])
    await expect(suppliersAPI.getDefaultPricing()).resolves.toEqual([])
  })

  it('does not expose removed supplier profile or legacy review endpoints', () => {
    expect('applyProfile' in supplierAPI).toBe(false)
    expect('getProfile' in supplierAPI).toBe(false)
    expect('updateProfile' in supplierAPI).toBe(false)
    expect('requestAccountEdit' in supplierAPI).toBe(false)
    expect('approveAccount' in suppliersAPI).toBe(false)
    expect('rejectAccount' in suppliersAPI).toBe(false)
    expect('returnAccountForEdit' in suppliersAPI).toBe(false)
    expect('rejectAccountEditRequest' in suppliersAPI).toBe(false)
  })
})
