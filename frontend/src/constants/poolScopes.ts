export type PoolScopePlatform = 'anthropic' | 'openai' | 'gemini'
export type PoolScopeMode = 'subscription' | 'api'

export type PoolScope =
  | 'anthropic:subscription'
  | 'openai:subscription'
  | 'gemini:subscription'
  | 'antigravity:subscription'
  | 'anthropic:api'
  | 'openai:api'
  | 'gemini:api'

export interface PoolScopeOption {
  id: PoolScope
  platform: PoolScopePlatform | 'antigravity'
  mode: PoolScopeMode
  labelKey: string
  shortLabelKey: string
}

export const POOL_SCOPE_OPTIONS: readonly PoolScopeOption[] = [
  {
    id: 'anthropic:subscription',
    platform: 'anthropic',
    mode: 'subscription',
    labelKey: 'keys.poolScopes.anthropicSubscription',
    shortLabelKey: 'keys.poolScopes.anthropicSubscriptionShort'
  },
  {
    id: 'openai:subscription',
    platform: 'openai',
    mode: 'subscription',
    labelKey: 'keys.poolScopes.openaiSubscription',
    shortLabelKey: 'keys.poolScopes.openaiSubscriptionShort'
  },
  {
    id: 'gemini:subscription',
    platform: 'gemini',
    mode: 'subscription',
    labelKey: 'keys.poolScopes.geminiSubscription',
    shortLabelKey: 'keys.poolScopes.geminiSubscriptionShort'
  },
  {
    id: 'antigravity:subscription',
    platform: 'antigravity',
    mode: 'subscription',
    labelKey: 'keys.poolScopes.antigravitySubscription',
    shortLabelKey: 'keys.poolScopes.antigravitySubscriptionShort'
  },
  {
    id: 'anthropic:api',
    platform: 'anthropic',
    mode: 'api',
    labelKey: 'keys.poolScopes.anthropicApi',
    shortLabelKey: 'keys.poolScopes.anthropicApiShort'
  },
  {
    id: 'openai:api',
    platform: 'openai',
    mode: 'api',
    labelKey: 'keys.poolScopes.openaiApi',
    shortLabelKey: 'keys.poolScopes.openaiApiShort'
  },
  {
    id: 'gemini:api',
    platform: 'gemini',
    mode: 'api',
    labelKey: 'keys.poolScopes.geminiApi',
    shortLabelKey: 'keys.poolScopes.geminiApiShort'
  }
] as const

const POOL_SCOPE_MAP = new Map<string, PoolScopeOption>(
  POOL_SCOPE_OPTIONS.map((opt) => [opt.id, opt])
)

export function isValidPoolScope(raw: string): raw is PoolScope {
  return POOL_SCOPE_MAP.has(raw.trim().toLowerCase())
}

export function getPoolScopeOption(scope: string): PoolScopeOption | undefined {
  return POOL_SCOPE_MAP.get(scope.trim().toLowerCase())
}

export function normalizePoolScopes(scopes?: readonly string[] | null): PoolScope[] {
  if (!scopes || scopes.length === 0) return []
  const set = new Set<string>()
  for (const raw of scopes) {
    const normalized = raw.trim().toLowerCase()
    if (POOL_SCOPE_MAP.has(normalized)) {
      set.add(normalized)
    }
  }
  return POOL_SCOPE_OPTIONS.filter((opt) => set.has(opt.id)).map((opt) => opt.id)
}

export function poolScopePlatforms(scopes?: readonly string[] | null): PoolScopePlatform[] {
  const normalized = normalizePoolScopes(scopes)
  if (normalized.length === 0) {
    return ['openai', 'anthropic', 'gemini']
  }
  const seen = new Set<PoolScopePlatform>()
  const order: PoolScopePlatform[] = ['openai', 'anthropic', 'gemini']
  for (const scope of normalized) {
    const opt = POOL_SCOPE_MAP.get(scope)
    if (opt?.platform === 'antigravity') {
      seen.add('anthropic')
      seen.add('gemini')
    } else if (opt) seen.add(opt.platform)
  }
  return order.filter((p) => seen.has(p))
}

export function deriveAccountPoolScope(account: {
  platform?: string | null
  type?: string | null
  extra?: Record<string, unknown> | null
}): PoolScope | null {
  const platform = (account.platform || '').trim().toLowerCase()
  if (platform !== 'anthropic' && platform !== 'openai' && platform !== 'gemini' && platform !== 'antigravity') {
    return null
  }
  const extraMode = typeof account.extra?.supply_mode === 'string'
    ? account.extra.supply_mode.trim().toLowerCase()
    : ''
  let mode: PoolScopeMode
  if (extraMode === 'subscription' || extraMode === 'api') {
    mode = extraMode
  } else {
    const type = (account.type || '').trim().toLowerCase()
    mode = type === 'oauth' || type === 'setup-token' ? 'subscription' : 'api'
  }
  const scope = `${platform}:${mode}`
  return isValidPoolScope(scope) ? scope : null
}
