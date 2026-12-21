import type { ChannelModelPricing } from '@/types'

export const priceFields = ['input_mtok', 'output_mtok', 'cache_write_mtok', 'cache_read_mtok', 'image_output_mtok'] as const
export type PriceField = typeof priceFields[number]
export type SupplierPricingRow = { model: string } & Record<PriceField, number | null>

export function perTokenToMTok(value: number | null | undefined) {
  if (value == null || !Number.isFinite(value) || value < 0) return null
  return Number((value * 1_000_000).toFixed(6))
}

function perToken(value: number | null) {
  return value && value > 0 ? value / 1_000_000 : null
}

// Both supplier forms display dollars per million tokens. The API stores unit prices.
export function settlementPricing(
  rows: SupplierPricingRow[],
  platform: string,
  translate: (key: string, params: { model: string }) => string
): ChannelModelPricing[] {
  return rows.map(row => {
    const prices = priceFields.map(key => row[key] ?? 0)
    if (prices.some(value => !Number.isFinite(value) || value < 0)) {
      throw new Error(translate('supplierQuote.invalid', { model: row.model }))
    }
    if (!prices.some(value => value > 0)) {
      throw new Error(translate('supplierQuote.missing', { model: row.model }))
    }
    return {
      platform,
      models: [row.model],
      billing_mode: 'token',
      input_price: perToken(row.input_mtok),
      output_price: perToken(row.output_mtok),
      cache_write_price: perToken(row.cache_write_mtok),
      cache_read_price: perToken(row.cache_read_mtok),
      image_output_price: perToken(row.image_output_mtok),
      per_request_price: null,
      intervals: []
    }
  })
}

// Keep this order identical to supplierPriceForModel on the server.
export function matchSupplierPrice(rules: ChannelModelPricing[], platform: string, model: string) {
  let best = -1
  let matched: ChannelModelPricing | undefined
  const id = model.trim().toLowerCase()
  for (const rule of rules) {
    if (rule.platform && rule.platform !== platform) continue
    for (const raw of rule.models) {
      const pattern = raw.toLowerCase()
      const exact = pattern === id
      if (!exact && !(pattern.endsWith('*') && id.startsWith(pattern.slice(0, -1)))) continue
      const score = 2 * (exact ? id.length + 1 : pattern.length - 1) + Number(!!rule.platform)
      if (score > best) {
        matched = rule
        best = score
      }
    }
  }
  return matched
}
