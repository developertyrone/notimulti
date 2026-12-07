import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import ApiKeyModal from '../../src/components/ApiKeyModal.vue'
import {
  API_KEY_STORAGE_KEY,
  isAuthRequired,
  provideApiKey,
  requireApiKey
} from '../../src/services/auth'
import { validateApiKey } from '../../src/services/api'
import { markOffline, markOnline } from '../../src/services/connection'

vi.mock('../../src/services/api', () => ({
  validateApiKey: vi.fn()
}))

describe('ApiKeyModal', () => {
  beforeEach(() => {
    window.localStorage.clear()
    // Close any prompt left open by an earlier test.
    provideApiKey('')
    markOnline()
    vi.mocked(validateApiKey).mockReset()
  })

  async function mountForPrompt() {
    const pending = requireApiKey()
    const wrapper = mount(ApiKeyModal)
    return { pending, wrapper }
  }

  it('shows an inline error and does not persist a rejected key', async () => {
    const log = vi.spyOn(console, 'log').mockImplementation(() => {})
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {})
    vi.mocked(validateApiKey).mockResolvedValue(false)

    const { pending, wrapper } = await mountForPrompt()
    const input = wrapper.get('input[type="password"]')
    await input.setValue('nm_bad_key')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('Invalid API key')
    expect(window.localStorage.getItem(API_KEY_STORAGE_KEY)).toBeNull()
    expect(isAuthRequired.value).toBe(true)
    expect((input.element as HTMLInputElement).value).toBe('')
    expect(wrapper.html()).not.toContain('nm_bad_key')
    expect(JSON.stringify([...log.mock.calls, ...errorLog.mock.calls])).not.toContain('nm_bad_key')

    log.mockRestore()
    errorLog.mockRestore()
    provideApiKey('cleanup')
    await pending
  })

  it('persists a valid key and resolves the waiting request', async () => {
    vi.mocked(validateApiKey).mockResolvedValue(true)

    const { pending, wrapper } = await mountForPrompt()
    const input = wrapper.get('input[type="password"]')
    await input.setValue('nm_good_key')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(validateApiKey).toHaveBeenCalledWith('nm_good_key')
    expect(window.localStorage.getItem(API_KEY_STORAGE_KEY)).toBe('nm_good_key')
    expect(isAuthRequired.value).toBe(false)
    expect((input.element as HTMLInputElement).value).toBe('')
    await expect(pending).resolves.toBe('nm_good_key')
  })

  it('reports an unreachable server instead of a bad key', async () => {
    markOffline()
    vi.mocked(validateApiKey).mockResolvedValue(false)

    const { pending, wrapper } = await mountForPrompt()
    await wrapper.get('input[type="password"]').setValue('nm_any_key')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('Cannot reach the server')
    expect(wrapper.text()).not.toContain('Invalid API key')
    expect(isAuthRequired.value).toBe(true)

    markOnline()
    provideApiKey('cleanup')
    await pending
  })

  it('requires a key before validating', async () => {
    const { pending, wrapper } = await mountForPrompt()

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('Enter an API key')
    expect(validateApiKey).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(API_KEY_STORAGE_KEY)).toBeNull()

    provideApiKey('cleanup')
    await pending
  })
})
