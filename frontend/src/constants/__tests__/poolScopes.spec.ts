import { describe, expect, it } from 'vitest'
import {
  deriveAccountPoolScope,
  isValidPoolScope,
  normalizePoolScopes,
  poolScopePlatforms
} from '../poolScopes'

describe('poolScopes helpers', () => {
  it('validates and canonically sorts pool scopes', () => {
    expect(isValidPoolScope('anthropic:subscription')).toBe(true)
    expect(isValidPoolScope('antigravity:api')).toBe(false)

    expect(
      normalizePoolScopes([' OPENAI:API ', 'anthropic:subscription', 'openai:api', 'invalid:pool'])
    ).toEqual(['anthropic:subscription', 'openai:api'])
    expect(normalizePoolScopes([])).toEqual([])
    expect(normalizePoolScopes(null)).toEqual([])
  })

  it('derives covered platforms from pool scopes', () => {
    expect(poolScopePlatforms([])).toEqual(['openai', 'anthropic', 'gemini'])
    expect(poolScopePlatforms(['anthropic:subscription', 'anthropic:api'])).toEqual(['anthropic'])
    expect(poolScopePlatforms(['gemini:api', 'openai:subscription'])).toEqual(['openai', 'gemini'])
  })

  it('derives account pool scope from supply_mode or account type fallback', () => {
    expect(
      deriveAccountPoolScope({
        platform: 'anthropic',
        type: 'apikey',
        extra: { supply_mode: 'subscription' }
      })
    ).toBe('anthropic:subscription')
    expect(
      deriveAccountPoolScope({
        platform: 'openai',
        type: 'oauth'
      })
    ).toBe('openai:subscription')
    expect(
      deriveAccountPoolScope({
        platform: 'gemini',
        type: 'apikey'
      })
    ).toBe('gemini:api')
    expect(
      deriveAccountPoolScope({
        platform: 'antigravity',
        type: 'oauth'
      })
    ).toBe('antigravity:subscription')
    expect(poolScopePlatforms(['antigravity:subscription'])).toEqual(['anthropic', 'gemini'])
    expect(deriveAccountPoolScope({ platform: 'antigravity', type: 'apikey' })).toBeNull()
  })
})
