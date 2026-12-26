import { describe, expect, it } from 'vitest'
import {
  AZURE_ANTHROPIC_ENDPOINT_TEMPLATE,
  AZURE_OPENAI_ENDPOINT_TEMPLATE,
  formatAzureEndpointHost,
  formatSupplyEndpointLabel,
  isAzureEndpointTemplate,
  isAzureResourceUrl,
  normalizeAzureEndpointInput,
  parseAzureSupplyLines
} from '../supplyAzure'

describe('supplyAzure helpers', () => {
  it('recognizes Azure dynamic endpoint templates and concrete URLs', () => {
    expect(isAzureEndpointTemplate(AZURE_OPENAI_ENDPOINT_TEMPLATE)).toBe(true)
    expect(isAzureEndpointTemplate(AZURE_ANTHROPIC_ENDPOINT_TEMPLATE)).toBe(true)
    expect(isAzureEndpointTemplate('https://api.openai.com/v1')).toBe(false)

    expect(isAzureResourceUrl('https://contoso.openai.azure.com/openai/v1')).toBe(true)
    expect(isAzureResourceUrl('https://contoso.services.ai.azure.com/anthropic')).toBe(true)
    expect(isAzureResourceUrl(AZURE_OPENAI_ENDPOINT_TEMPLATE)).toBe(false)
    expect(isAzureResourceUrl('https://api.openai.com/v1')).toBe(false)
    expect(formatAzureEndpointHost('https://contoso.openai.azure.com/openai/v1/')).toBe('contoso.openai.azure.com/openai/v1')
  })

  it('normalizes Azure OpenAI and Foundry endpoints cleanly and rejects unsafe inputs', () => {
    expect(normalizeAzureEndpointInput('https://Contoso-East.openai.azure.com/', 'openai')).toEqual({
      ok: true,
      normalized: 'https://contoso-east.openai.azure.com/openai/v1',
      host: 'contoso-east.openai.azure.com',
      resource: 'contoso-east'
    })
    expect(normalizeAzureEndpointInput('my-res.services.ai.azure.com/openai/v1/responses', 'openai')).toEqual({
      ok: true,
      normalized: 'https://my-res.services.ai.azure.com/openai/v1',
      host: 'my-res.services.ai.azure.com',
      resource: 'my-res'
    })
    expect(normalizeAzureEndpointInput('https://my-res.openai.azure.com/openai/deployments/gpt-4o/chat/completions?api-version=2024-10-21', 'openai')).toEqual({
      ok: true,
      normalized: 'https://my-res.openai.azure.com/openai/v1',
      host: 'my-res.openai.azure.com',
      resource: 'my-res'
    })
    expect(normalizeAzureEndpointInput('https://my-res.cognitiveservices.azure.com', 'openai')).toEqual({
      ok: true,
      normalized: 'https://my-res.cognitiveservices.azure.com/openai/v1',
      host: 'my-res.cognitiveservices.azure.com',
      resource: 'my-res'
    })
    expect(normalizeAzureEndpointInput('https://my-foundry.services.ai.azure.com/anthropic/v1/messages', 'anthropic')).toEqual({
      ok: true,
      normalized: 'https://my-foundry.services.ai.azure.com/anthropic',
      host: 'my-foundry.services.ai.azure.com',
      resource: 'my-foundry'
    })

    expect(normalizeAzureEndpointInput('http://my-res.openai.azure.com', 'openai')).toEqual({ ok: false, reason: 'https' })
    expect(normalizeAzureEndpointInput('https://api.openai.com/v1', 'openai')).toEqual({ ok: false, reason: 'host' })
    expect(normalizeAzureEndpointInput('https://evil.sub.openai.azure.com', 'openai')).toEqual({ ok: false, reason: 'host' })
    expect(normalizeAzureEndpointInput('https://my-res.openai.azure.com', 'anthropic')).toEqual({ ok: false, reason: 'host' })
    expect(normalizeAzureEndpointInput('https://my-res.openai.azure.com:8443/openai/v1', 'openai')).toEqual({ ok: false, reason: 'invalid' })
    expect(normalizeAzureEndpointInput('https://user@my-res.openai.azure.com', 'openai')).toEqual({ ok: false, reason: 'invalid' })
    expect(normalizeAzureEndpointInput(AZURE_OPENAI_ENDPOINT_TEMPLATE, 'openai')).toEqual({ ok: false, reason: 'invalid' })
  })

  it('parses single-endpoint keys, multi-resource endpoint|key batches, and deduplicates pairs', () => {
    const res = parseAzureSupplyLines(
      [
        'https://res-a.openai.azure.com | azure-key-11111111',
        'https://res-a.openai.azure.com/openai/v1 | azure-key-11111111',
        'azure-key-22222222 | https://res-b.services.ai.azure.com',
        'azure-key-33333333'
      ].join('\n'),
      'https://default-res.openai.azure.com',
      'openai'
    )
    expect(res.duplicates).toBe(1)
    expect(res.missingEndpoint).toBe(false)
    expect(res.invalidEndpoint).toBe(false)
    expect(res.invalidKeyLength).toBe(false)
    expect(res.items).toHaveLength(3)
    expect(res.items[0]).toMatchObject({
      endpoint: 'https://res-a.openai.azure.com/openai/v1',
      key: 'azure-key-11111111',
      hasInlineEndpoint: true,
      validEndpoint: true
    })
    expect(res.items[1]).toMatchObject({
      endpoint: 'https://res-b.services.ai.azure.com/openai/v1',
      key: 'azure-key-22222222',
      hasInlineEndpoint: true,
      validEndpoint: true
    })
    expect(res.items[2]).toMatchObject({
      endpoint: 'https://default-res.openai.azure.com/openai/v1',
      key: 'azure-key-33333333',
      hasInlineEndpoint: false,
      validEndpoint: true
    })
    expect(res.distinctEndpoints).toHaveLength(3)
  })

  it('flags missing or invalid endpoints in batch input', () => {
    const missing = parseAzureSupplyLines('azure-key-11111111', '', 'openai')
    expect(missing.missingEndpoint).toBe(true)

    const bad = parseAzureSupplyLines('https://evil.example.com | azure-key-11111111', '', 'openai')
    expect(bad.invalidEndpoint).toBe(true)

    expect(formatSupplyEndpointLabel({
      platform: 'openai',
      base_url: AZURE_OPENAI_ENDPOINT_TEMPLATE,
      dynamic: true,
      provider: 'azure'
    })).toContain('Azure OpenAI')
  })
})
