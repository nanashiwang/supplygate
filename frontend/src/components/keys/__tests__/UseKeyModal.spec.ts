import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key
  })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard: vi.fn().mockResolvedValue(true)
  })
}))

import UseKeyModal from '../UseKeyModal.vue'

describe('UseKeyModal', () => {
  it('renders GPT-5.4 mini entry in OpenCode config', async () => {
    const wrapper = mount(UseKeyModal, {
      props: {
        show: true,
        apiKey: 'sk-test',
        baseUrl: 'https://example.com/v1',
        platform: 'openai'
      },
      global: {
        stubs: {
          BaseDialog: {
            template: '<div><slot /><slot name="footer" /></div>'
          },
          Icon: {
            template: '<span />'
          }
        }
      }
    })

    const opencodeTab = wrapper.findAll('button').find((button) =>
      button.text().includes('keys.useKeyModal.cliTabs.opencode')
    )

    expect(opencodeTab).toBeDefined()
    await opencodeTab!.trigger('click')
    await nextTick()

    const codeBlock = wrapper.find('pre code')
    expect(codeBlock.exists()).toBe(true)
    expect(codeBlock.text()).toContain('"name": "GPT-5.4 Mini"')
    expect(codeBlock.text()).not.toContain('"name": "GPT-5.4 Nano"')
  })

  it('shows all-pool platform switcher and configs when platform is null', async () => {
    const wrapper = mount(UseKeyModal, {
      props: {
        show: true,
        apiKey: 'sk-all-pool',
        baseUrl: 'https://starpool.vip',
        platform: null
      },
      global: {
        stubs: {
          BaseDialog: {
            template: '<div><slot /><slot name="footer" /></div>'
          },
          Icon: {
            template: '<span />'
          }
        }
      }
    })

    expect(wrapper.text()).toContain('keys.useKeyModal.allPoolTitle')
    expect(wrapper.text()).not.toContain('keys.useKeyModal.noGroupTitle')
    const allOpenAICode = wrapper.findAll('pre code').map((el) => el.text()).join('\n')
    expect(allOpenAICode).toContain('base_url = "https://starpool.vip"')
    expect(allOpenAICode).toContain('"OPENAI_API_KEY": "sk-all-pool"')

    const claudeBtn = wrapper.findAll('button').find((button) => button.text().trim() === 'Claude')
    expect(claudeBtn).toBeDefined()
    await claudeBtn!.trigger('click')
    await nextTick()
    expect(wrapper.find('pre code').text()).toContain('ANTHROPIC_AUTH_TOKEN="sk-all-pool"')

    const geminiBtn = wrapper.findAll('button').find((button) => button.text().trim() === 'Gemini')
    expect(geminiBtn).toBeDefined()
    await geminiBtn!.trigger('click')
    await nextTick()
    expect(wrapper.find('pre code').text()).toContain('GEMINI_API_KEY="sk-all-pool"')
  })
})
