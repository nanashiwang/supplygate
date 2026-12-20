import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const state = 'a'.repeat(43)
const draftKey = 'starpool.supply.oauth.v1'
const draft = { name: '测试项目', concurrency: 1, project: 'test-project', rows: [], expiry: '' }

describe('供给 OAuth 回调', () => {
  beforeEach(() => {
    vi.resetModules()
    vi.stubGlobal('isSecureContext', true)
    sessionStorage.setItem(draftKey, JSON.stringify({ draft, state, until: Date.now() + 300000 }))
  })

  afterEach(() => {
    sessionStorage.removeItem(draftKey)
    history.replaceState(null, '', '/')
    vi.unstubAllGlobals()
  })

  it('进入路由前清理 URL 与临时草稿，授权码仅可取一次', async () => {
    history.replaceState(null, '', '/supplier/oauth/callback?state=' + state + '&code=temporary')
    const { takeSupplyOAuthReturn } = await import('../supplyOAuth')
    expect(location.pathname + location.search).toBe('/supplier/tasks?connect=1')
    expect(sessionStorage.getItem(draftKey)).toBeNull()
    expect(takeSupplyOAuthReturn()).toEqual({ status: 'complete', code: 'temporary', draft, state })
    expect(takeSupplyOAuthReturn()).toBeUndefined()
  })

  it.each(['state=wrong&code=test', 'state=' + state + '&code=a&code=b', 'code=missing'])('拒绝错误的状态或重复的授权码 %s', async query => {
    history.replaceState(null, '', '/supplier/oauth/callback?' + query)
    const { takeSupplyOAuthReturn } = await import('../supplyOAuth')
    expect(takeSupplyOAuthReturn()).toEqual({ status: 'invalid' })
    expect(location.search).toBe('?connect=1')
  })

  it('不会跳转到第三方授权地址或跨站回调地址', async () => {
    const { beginSupplyOAuth } = await import('../supplyOAuth')
    const params = new URLSearchParams({ state, redirect_uri: 'https://other.test/supplier/oauth/callback' })
    for (const host of ['other.test', 'accounts.google.com']) {
      expect(() => beginSupplyOAuth({ state, authorization_url: 'https://' + host + '/o/oauth2/v2/auth?' + params }, draft)).toThrow()
    }
  })

  it.each([
    ['openai', 'openai', 'https://auth.openai.com', 'complete'],
    ['anthropic', 'anthropic', 'https://identity.anthropic.com/users', 'complete'],
    ['anthropic', 'openai', 'https://auth.openai.com', 'invalid'],
    ['anthropic', 'anthropic', '', 'invalid'],
    ['openai', 'openai', 'https://other.test', 'invalid']
  ])('校验发起平台 %s、返回路径 %s 和签发方 %s', async (platform, path, issuer, status) => {
    const linked = { ...draft, platform, project: '' }
    sessionStorage.setItem(draftKey, JSON.stringify({ draft: linked, state, until: Date.now() + 30000 }))
    const params = new URLSearchParams({ state, code: 'for-one-use' })
    if (issuer) params.set('iss', issuer)
    history.replaceState(null, '', '/supplier/oauth/callback/' + path + '?' + params)
    const { takeSupplyOAuthReturn } = await import('../supplyOAuth')
    expect(takeSupplyOAuthReturn()?.status).toBe(status)
    expect(takeSupplyOAuthReturn()).toBeUndefined()
    expect(location.pathname + location.search).toBe('/supplier/tasks?connect=1')
    expect(sessionStorage.getItem(draftKey)).toBeNull()
  })

  it('拒绝混用提供方、伪造 PAR 或不安全跳转', async () => {
    const { beginSupplyOAuth } = await import('../supplyOAuth')
    for (const authorization_url of [
      'https://auth.openai.com/api/accounts/authorize?client_id=a&request_uri=b',
      'https://auth.claude.com/oauth/authorize?client_id=a',
      'https://auth.claude.com/oauth/authorize?client_id=a&request_uri=b&redirect_uri=https://other.test',
      'http://auth.claude.com/oauth/authorize?client_id=a&request_uri=b'
    ]) {
      expect(() => beginSupplyOAuth({ state, authorization_url }, { ...draft, platform: 'anthropic', project: '' })).toThrow()
    }
  })
})
