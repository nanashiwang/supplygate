import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const state = 'a'.repeat(43)
const draftKey = 'starpool.personal.oauth.v2'
const session = 'b'.repeat(43)
const platform = 'gemini'

describe('个人 OAuth 回调', () => {
  beforeEach(() => {
    vi.resetModules()
    vi.stubGlobal('isSecureContext', true)
    sessionStorage.setItem(draftKey, JSON.stringify({ platform, session, state, until: Date.now() + 300000 }))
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
    expect(takeSupplyOAuthReturn()).toEqual({ status: 'complete', code: 'temporary', platform, session, state })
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
      expect(() => beginSupplyOAuth({ state, session_id: session, authorization_url: 'https://' + host + '/o/oauth2/v2/auth?' + params }, platform)).toThrow()
    }
  })

  it.each([
    ['openai', 'openai', 'https://auth.openai.com', 'complete'],
    ['anthropic', 'anthropic', 'https://identity.anthropic.com/users', 'complete'],
    ['anthropic', 'openai', 'https://auth.openai.com', 'invalid'],
    ['anthropic', 'anthropic', '', 'invalid'],
    ['openai', 'openai', 'https://other.test', 'invalid']
  ])('校验发起平台 %s、返回路径 %s 和签发方 %s', async (platform, path, issuer, status) => {
    sessionStorage.setItem(draftKey, JSON.stringify({ platform, session, state, until: Date.now() + 30000 }))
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
      expect(() => beginSupplyOAuth({ state, session_id: session, authorization_url }, 'anthropic')).toThrow()
    }
  })

  it.each([
    'iss=https://other.test&code=once', 'error=denied&code=once', 'code=&code=once', 'code=once&state=duplicate'
  ])('拒绝错误的 Google 回调 %s', async query => {
    history.replaceState(null, '', '/supplier/oauth/callback?state=' + state + '&' + query)
    const { takeSupplyOAuthReturn } = await import('../supplyOAuth')
    expect(takeSupplyOAuthReturn()).toEqual({ status: 'invalid' })
    expect(sessionStorage.getItem(draftKey)).toBeNull()
  })

  it.each([{ session: '', until: Date.now() + 60000 }, { session, until: 1 }])('拒绝丢失标签页凭据或过期的回调', async draft => {
    sessionStorage.setItem(draftKey, JSON.stringify({ state, platform, ...draft }))
    history.replaceState(null, '', '/supplier/oauth/callback?state=' + state + '&code=once')
    const { takeSupplyOAuthReturn } = await import('../supplyOAuth')
    expect(takeSupplyOAuthReturn()).toEqual({ status: 'invalid' })
  })

  it('取消后清理临时状态，旧项目草稿不能混入新流程', async () => {
    sessionStorage.setItem('starpool.supply.oauth.v1', 'old-project')
    history.replaceState(null, '', '/supplier/oauth/callback?state=' + state + '&error=access_denied')
    const { takeSupplyOAuthReturn } = await import('../supplyOAuth')
    expect(takeSupplyOAuthReturn()).toEqual({ status: 'cancelled', platform, session, state })
    expect(sessionStorage.getItem(draftKey)).toBeNull()
    expect(sessionStorage.getItem('starpool.supply.oauth.v1')).toBeNull()
  })

  it('拒绝离线权限、项目权限、重复参数和站外跳转', async () => {
    const { beginSupplyOAuth } = await import('../supplyOAuth')
    const q = new URLSearchParams({
      state, redirect_uri: location.origin + '/supplier/oauth/callback', client_id: 'app', nonce: state,
      response_type: 'code', code_challenge_method: 'S256', code_challenge: state,
      scope: 'openid email', access_type: 'online', include_granted_scopes: 'false'
    })
    for (const extra of ['&access_type=offline', '&scope=project', '&scope=openid', '&client_secret=secret', '&resource=model']) {
      const authorization_url = 'https://accounts.google.com/o/oauth2/v2/auth?' + q + extra
      expect(() => beginSupplyOAuth({ authorization_url, state, session_id: session }, platform)).toThrow()
    }
  })

  it('正确解析手动粘贴的回调链接和授权码', async () => {
    const { parseOAuthCallbackInput } = await import('../supplyOAuth')
    expect(parseOAuthCallbackInput('http://localhost:1455/auth/callback?code=abc123&state=st456', 'openai'))
      .toEqual({ code: 'abc123', state: 'st456' })
    expect(parseOAuthCallbackInput('https://platform.claude.com/oauth/code/callback?code=c1&state=s1', 'anthropic'))
      .toEqual({ code: 'c1#s1', state: 's1' })
    expect(parseOAuthCallbackInput('rawCode#rawState', 'anthropic'))
      .toEqual({ code: 'rawCode#rawState', state: '' })
    expect(parseOAuthCallbackInput('gemini-raw-code', 'gemini'))
      .toEqual({ code: 'gemini-raw-code', state: '' })
  })
})

describe('可调用的项目授权与个人身份隔离', () => {
  const draft = { platform: 'gemini', state, purpose: 'project', model: 'demo-1', channel: 'Sample', account: 7, revision: 3 }
  beforeEach(() => {
    vi.resetModules()
    vi.stubGlobal('isSecureContext', true)
    sessionStorage.setItem(draftKey, JSON.stringify({ ...draft, until: Date.now() + 300_000 }))
    history.replaceState(null, '', '/supplier/oauth/callback?state=' + state + '&code=temporary')
  })
  afterEach(() => {
    history.replaceState(null, '', '/')
    sessionStorage.removeItem(draftKey)
    vi.unstubAllGlobals()
  })

  it('授权码在跳转前从 URL 清除，项目返回只可用于单次指定渠道的提交', async () => {
    const auth = await import('../supplyOAuth')
    expect(auth.hasSupplyOAuthReturn()).toBe(false)
    expect(auth.takeSupplyOAuthReturn()).toBeUndefined()
    expect(location.search).toBe('?connect=1')
    expect(sessionStorage.getItem(draftKey)).toBeNull()
    expect(auth.takeProjectReturn()).toEqual({ code: 'temporary', state, channel: 'Sample', model: 'demo-1', account: 7, revision: 3 })
    expect(auth.takeProjectReturn()).toBeUndefined()
  })
  it.each(['&state=unexpected', '&error=access_denied', '&iss=https%3A%2F%2Fexample.org'])('拒绝混合返回参数 %s', async extra => {
    history.replaceState(null, '', location.pathname + location.search + extra)
    const auth = await import('../supplyOAuth')
    expect(auth.takeProjectReturn()).toBeUndefined()
    expect(auth.takeSupplyOAuthReturn()).toEqual({ status: 'invalid' })
    expect(location.search).toBe('?connect=1')
  })
  it('拒绝将身份登录授权用作项目授权', async () => {
    const auth = await import('../supplyOAuth')
    const url = new URL('https://accounts.google.com/o/oauth2/v2/auth')
    url.search = new URLSearchParams({
      client_id: 'example', state, redirect_uri: auth.supplyCallbackURL('gemini'), scope: 'openid email',
      access_type: 'offline', prompt: 'consent', include_granted_scopes: 'false', response_type: 'code',
      code_challenge: 'c'.repeat(43), code_challenge_method: 'S256'
    }).toString()
    expect(() => auth.beginProjectOAuth({ authorization_url: url.href, state }, 'Sample', 'demo-1', 3)).toThrow()
    expect(sessionStorage.getItem(draftKey)).toBeNull()
  })
})
