import { it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { defineComponent } from 'vue'
const mock = vi.hoisted(() => ({
  create: vi.fn(),
  validate: vi.fn(),
  generate: vi.fn(),
  exchange: vi.fn(),
  warn: vi.fn(),
  error: vi.fn()
}))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: mock.error,
    showWarning: mock.warn,
    showSuccess: vi.fn(),
    showInfo: vi.fn()
  })
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: true }) }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: { create: mock.create, checkMixedChannelRisk: vi.fn().mockResolvedValue({ has_risk: false }) },
    antigravity: {
      refreshAntigravityToken: mock.validate,
      generateAuthUrl: mock.generate,
      exchangeCode: mock.exchange
    },
    gemini: {
      getCapabilities: vi.fn().mockResolvedValue({ ai_studio_oauth_enabled: false }),
      generateAuthUrl: mock.generate,
      exchangeCode: mock.exchange
    },
    settings: {
      getWebSearchEmulationConfig: vi.fn().mockResolvedValue({}),
      getSettings: vi.fn().mockResolvedValue({})
    },
    tlsFingerprintProfiles: { list: vi.fn().mockResolvedValue([]) }
  }
}))
vi.mock('@/api/admin/accounts', () => ({
  getAntigravityDefaultModelMapping: vi.fn().mockResolvedValue({ 'model-in': 'initial' })
}))
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key })
}))
import Modal from '../CreateAccountModal.vue'
const Dialog = defineComponent({
  props: ['show'],
  template: '<div v-if="show"><slot/><slot name="footer"/></div>'
})
async function open(platform = 'Antigravity') {
  const w = mount(Modal, {
    props: { show: false, proxies: [], groups: [] },
    global: {
      mocks: { $t: (k: string) => k },
      stubs: {
        BaseDialog: Dialog,
        Icon: true,
        ProxySelector: true,
        GroupSelector: true,
        Select: true,
        ConfirmDialog: true,
        ModelWhitelistSelector: true,
        QuotaLimitCard: true
      }
    }
  })
  await w.setProps({ show: true })
  await w.get('[data-tour="account-form-name"]').setValue('review')
  await w
    .findAll('[data-tour="account-form-platform"] button')
    .find((b) => b.text() === platform)!
    .trigger('click')
  await flushPromises()
  return w
}
const btn = (w: VueWrapper, text: string) => w.findAll('button').find((b) => b.text().includes(text))!
async function step(w: VueWrapper) {
  await w.get('form').trigger('submit')
  await flushPromises()
}
async function runRT(w: VueWrapper, text: string) {
  await step(w)
  await w.get('input[value="refresh_token"]').setValue()
  await w.get('textarea').setValue(text)
  await btn(w, 'validateAndCreate').trigger('click')
  await flushPromises()
}
beforeEach(() => {
  vi.clearAllMocks()
  mock.create.mockResolvedValue({})
  mock.validate.mockImplementation(async (rt) => ({
    access_token: 'dummy',
    expires_at: 4000,
    refresh_token: rt
  }))
  mock.generate.mockResolvedValue({
    auth_url: 'https://invalid.example/auth',
    state: 'new',
    session_id: 'fresh',
    proxy_id: 123
  })
  mock.exchange.mockResolvedValue({ access_token: 'dummy', refresh_token: 'rotated' })
})
it('Antigravity keeps input RT on a refresh response without a rotated RT', async () => {
  mock.validate.mockResolvedValueOnce({ access_token: 'dummy', refresh_token: '', expires_at: 4000 })
  const w = await open()
  await runRT(w, 'original')
  expect(mock.create.mock.calls[0][0].credentials.refresh_token).toBe('original')
})
it('Antigravity preserves a rotated RT', async () => {
  mock.validate.mockResolvedValueOnce({ access_token: 'dummy', refresh_token: 'rotated', expires_at: 4000 })
  const w = await open()
  await runRT(w, 'original')
  expect(mock.create.mock.calls[0][0].credentials.refresh_token).toBe('rotated')
})
it('Antigravity retains custom settings', async () => {
  const w = await open()
  for (const name of ['mixedScheduling', 'allowOverages'])
    await w
      .findAll('label')
      .find((x) => x.text() === 'admin.accounts.' + name)!
      .get('input')
      .setValue(true)
  await w.get('input[placeholder="admin.accounts.actualModel"]').setValue('changed')
  await runRT(w, 'first\nsecond')
  expect(mock.create).toHaveBeenCalledTimes(2)
  expect(mock.create.mock.calls[0][0]).toMatchObject({
    concurrency: 10000,
    credentials: { model_mapping: { 'model-in': 'changed' } },
    extra: { mixed_scheduling: true, allow_overages: true }
  })
})
it('Antigravity disables submit while create is pending', async () => {
  let release!: () => void
  mock.create.mockImplementationOnce(
    () =>
      new Promise<void>((resolve) => {
        release = resolve
      })
  )
  const w = await open()
  await runRT(w, 'first')
  expect(mock.create).toHaveBeenCalledTimes(1)
  const b = w.get('button.btn-primary.w-full')
  expect(b.attributes('disabled')).toBeDefined()
  await b.trigger('click')
  await flushPromises()
  release()
  await flushPromises()
  expect(mock.create).toHaveBeenCalledTimes(1)
})
it('Antigravity does not re-create a successful row on retry', async () => {
  mock.validate.mockImplementation(async (rt) => {
    if (rt === 'bad') throw { message: 'No proxy available' }
    return { access_token: 'dummy', refresh_token: rt }
  })
  const w = await open()
  await runRT(w, 'good\nbad')
  expect(mock.warn).toHaveBeenCalledOnce()
  expect((w.get('textarea').element as HTMLTextAreaElement).value).toBe('bad')
  expect(w.text()).toContain('#2: No proxy available')
  await btn(w, 'validateAndCreate').trigger('click')
  await flushPromises()
  expect(mock.create).toHaveBeenCalledTimes(1)
  expect(w.text()).toContain('#2: No proxy available')
  mock.validate.mockResolvedValueOnce({ access_token: 'dummy', refresh_token: 'bad', proxy_id: 12 })
  await btn(w, 'validateAndCreate').trigger('click')
  await flushPromises()
  expect(mock.create.mock.calls[1][0]).toMatchObject({
    name: 'review #2',
    proxy_id: 12,
    proxy_auto_selected: true
  })
})
it('Antigravity ignores duplicate lines', async () => {
  const w = await open()
  await runRT(w, 'a\n a \r\n')
  expect(mock.create).toHaveBeenCalledTimes(1)
})
it.each(['Gemini', 'Antigravity'])(
  '%s uses the current state after regeneration and pasting a bare code',
  async (platform) => {
    const w = await open(platform)
    await step(w)
    mock.generate.mockResolvedValueOnce({
      auth_url: 'https://invalid.example/first',
      state: 'old',
      session_id: 'old-session'
    })
    await btn(w, 'generateAuthUrl').trigger('click')
    await flushPromises()
    await w.get('textarea').setValue('https://invalid.example/callback?state=old&code=one')
    await btn(w, 'regenerate').trigger('click')
    await flushPromises()
    await w.get('textarea').setValue('two')
    await w.get('button.btn-primary:not(.w-full):not(.text-sm)').trigger('click')
    await flushPromises()
    expect(mock.exchange.mock.calls[0][0]).toMatchObject({ state: 'new', session_id: 'fresh', code: 'two' })
  }
)
it.each(['google_one', 'code_assist'])(
  'Gemini first authorization passes expected %s type, proxy, code and state',
  async (type) => {
    const w = await open('Gemini')
    await btn(w, type === 'google_one' ? 'Google One' : 'GCP Code Assist').trigger('click')
    await step(w)
    if (type === 'code_assist')
      await w
        .get('input[placeholder="admin.accounts.oauth.gemini.projectIdPlaceholder"]')
        .setValue('demo-gcp')
    await btn(w, 'generateAuthUrl').trigger('click')
    await flushPromises()
    expect(mock.generate.mock.calls[0][0]).toMatchObject({
      oauth_type: type,
      proxy_id: -1,
      ...(type === 'code_assist' ? { project_id: 'demo-gcp' } : {})
    })
    await w.get('textarea').setValue('examplecode')
    await w.get('button.btn-primary:not(.w-full):not(.text-sm)').trigger('click')
    await flushPromises()
    expect(mock.exchange.mock.calls[0][0]).toMatchObject({
      oauth_type: type,
      code: 'examplecode',
      state: 'new',
      session_id: 'fresh'
    })
    expect(mock.create.mock.calls[0][0]).toMatchObject({ platform: 'gemini', proxy_id: 123 })
  }
)
it('Google One permits project ID recovery when automatic detection fails', async () => {
  const w = await open('Gemini')
  await btn(w, 'Google One').trigger('click')
  await step(w)
  mock.exchange.mockRejectedValueOnce({
    message:
      'google One accounts require a project_id, failed to auto-detect: Please provide Project ID manually in the authorization form'
  })
  await btn(w, 'generateAuthUrl').trigger('click')
  await flushPromises()
  await w.get('textarea').setValue('examplecode')
  await w.get('button.btn-primary:not(.w-full):not(.text-sm)').trigger('click')
  await flushPromises()
  expect(w.text()).toContain('admin.accounts.oauth.gemini.missingProjectId')
  await w.get('input[placeholder="admin.accounts.oauth.gemini.projectIdPlaceholder"]').setValue('manual-id')
  await btn(w, 'regenerate').trigger('click')
  await flushPromises()
  expect(mock.generate).toHaveBeenLastCalledWith(
    expect.objectContaining({ oauth_type: 'google_one', project_id: 'manual-id' })
  )
})
it('Antigravity renders actionable sanitized proxy failure', async () => {
  mock.validate.mockRejectedValueOnce({
    status: 400,
    reason: 'NO_AVAILABLE_SYSTEM_PROXY',
    message: '暂无可用的系统代理名额'
  })
  const w = await open()
  await runRT(w, 'single')
  expect(mock.create).not.toHaveBeenCalled()
  expect(w.text()).toContain('暂无可用的系统代理名额')
})
it('Antigravity code exchange retains custom options and selected proxy', async () => {
  const w = await open()
  for (const name of ['mixedScheduling', 'allowOverages'])
    await w
      .findAll('label')
      .find((x) => x.text() === 'admin.accounts.' + name)!
      .get('input')
      .setValue(true)
  await w.get('input[placeholder="admin.accounts.actualModel"]').setValue('changed')
  await step(w)
  await btn(w, 'generateAuthUrl').trigger('click')
  await flushPromises()
  await w.get('textarea').setValue('https://invalid.example/finish?state=new&code=demo')
  await w.get('button.btn-primary:not(.w-full):not(.text-sm)').trigger('click')
  await flushPromises()
  expect(mock.create.mock.calls[0][0]).toMatchObject({
    proxy_id: 123,
    concurrency: 10000,
    credentials: { model_mapping: { 'model-in': 'changed' } },
    extra: { mixed_scheduling: true, allow_overages: true }
  })
})
it('replays an uncertain create with the same key and rotated credentials', async () => {
  mock.validate.mockResolvedValueOnce({ access_token: 'dummy', refresh_token: 'rotated', proxy_id: 8 })
  mock.create.mockRejectedValueOnce({ status: 0, message: 'connection interrupted' })
  const w = await open()
  await runRT(w, 'original')
  await btn(w, 'validateAndCreate').trigger('click')
  await flushPromises()
  expect(mock.validate).toHaveBeenCalledOnce()
  expect(mock.create.mock.calls[0][1]).toMatch(/^[a-f0-9]{32}$/)
  expect(mock.create.mock.calls[1]).toEqual(mock.create.mock.calls[0])
})
it('revalidates a rejected binding without losing a rotated token', async () => {
  mock.validate.mockResolvedValueOnce({ access_token: 'dummy', refresh_token: 'rotated', proxy_id: 8 })
  mock.create.mockRejectedValueOnce({ status: 400, reason: 'NO_AVAILABLE_SYSTEM_PROXY', message: 'full' })
  const w = await open()
  await runRT(w, 'original')
  mock.validate.mockResolvedValueOnce({ access_token: 'dummy2', refresh_token: '', proxy_id: 9 })
  await btn(w, 'validateAndCreate').trigger('click')
  await flushPromises()
  expect(mock.validate).toHaveBeenLastCalledWith('rotated', -1)
  expect(mock.create.mock.calls[1][0]).toMatchObject({
    credentials: { refresh_token: 'rotated' },
    proxy_id: 9,
    proxy_auto_selected: true
  })
})
