import { describe, it, expect } from 'vitest'
import { matchSupplierPrice, perTokenToMTok, settlementPricing, type SupplierPricingRow } from '../supplierPricing'

const quote: SupplierPricingRow = {
  model: 'sample-model',
  input_mtok: 0.25,
  output_mtok: 5,
  cache_write_mtok: 1.75,
  cache_read_mtok: 0.012345,
  image_output_mtok: 10
}

const translate = (key: string, { model }: { model: string }) => key + ' ' + model

describe('supplier settlement quotes', () => {
  it('keeps the model, platform and all five prices when editing a quote', () => {
    const [result] = settlementPricing([quote], 'anthropic', translate)
    expect(result).toEqual({
      models: ['sample-model'], platform: 'anthropic', billing_mode: 'token',
      input_price: 0.00000025, output_price: 0.000005, cache_write_price: 0.00000175,
      cache_read_price: 0.000000012345, image_output_price: 0.00001,
      per_request_price: null, intervals: []
    })
    expect(perTokenToMTok(result.cache_read_price)).toBe(quote.cache_read_mtok)
  })

  it('leaves unused fields unset and does not mutate an input row', () => {
    const row = { ...quote, input_mtok: null, cache_write_mtok: 0 }
    const [result] = settlementPricing([row], 'openai', translate)
    expect(result.input_price).toBeNull()
    expect(result.cache_write_price).toBeNull()
    expect(row.cache_write_mtok).toBe(0)
  })

  it.each([-1, NaN, Infinity])('rejects invalid price %s on a later row', price => {
    const bad = { ...quote, model: 'invalid-row', output_mtok: price }
    expect(() => settlementPricing([quote, bad], 'gemini', translate)).toThrow('supplierQuote.invalid invalid-row')
  })

  it('requires a positive price for each model', () => {
    const row = { ...quote, input_mtok: 0, output_mtok: 0, cache_write_mtok: null, cache_read_mtok: null, image_output_mtok: null }
    expect(() => settlementPricing([row], 'openai', translate)).toThrow('supplierQuote.missing sample-model')
  })
})

it('matches generic, platform, wildcard and zero prices like the billing service', () => {
  const [base] = settlementPricing([quote], 'openai', translate)
  const rules = [
    { ...base, platform: '', models: ['*'] },
    { ...base, models: ['gpt-*'] },
    { ...base, platform: '', models: ['gpt-5*'] },
    { ...base, platform: '', models: ['gpt-5'] },
    { ...base, models: ['gpt-5'], input_price: 0 }
  ]
  expect(matchSupplierPrice(rules, 'openai', 'GPT-5')).toBe(rules[4])
  expect(matchSupplierPrice(rules, 'openai', 'gpt-5-mini')).toBe(rules[2])
  expect(matchSupplierPrice(rules, 'anthropic', 'claude')).toBe(rules[0])
  expect(perTokenToMTok(0)).toBe(0)
  expect(perTokenToMTok(null)).toBeNull()
})
