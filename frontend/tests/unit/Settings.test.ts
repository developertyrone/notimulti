import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import Settings from '../../src/views/Settings.vue'
import { fetchProviders } from '../../src/services/api'

vi.mock('../../src/services/api', () => ({
  fetchProviders: vi.fn()
}))

describe('Settings', () => {
  beforeEach(() => {
    vi.mocked(fetchProviders).mockReset()
  })

  it('explains that configuration is managed by files', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([])

    const wrapper = mount(Settings)
    await flushPromises()

    expect(wrapper.text()).toContain('Managed by files')
    expect(wrapper.text()).toContain('No providers configured')

    const newProvider = wrapper.findAll('button').find((button) => button.text().includes('New provider'))
    expect(newProvider?.attributes('disabled')).toBeDefined()
  })

  it('lists provider configuration read-only', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([
      {
        id: 'ops-telegram',
        type: 'telegram',
        status: 'active',
        last_updated: '2026-12-07T10:00:00Z'
      },
      {
        id: 'ops-email',
        type: 'email',
        status: 'error',
        last_updated: '2026-12-07T10:05:00Z'
      }
    ])

    const wrapper = mount(Settings)
    await flushPromises()

    expect(wrapper.text()).toContain('ops-telegram')
    expect(wrapper.text()).toContain('ops-email')
    expect(wrapper.text()).toContain('telegram')
    expect(wrapper.text()).toContain('email')

    const buttonLabels = wrapper.findAll('button').map((button) => button.text())
    expect(buttonLabels).not.toContain('Edit')
    expect(buttonLabels).not.toContain('Delete')
  })

  it('shows a load error and retries', async () => {
    vi.mocked(fetchProviders)
      .mockRejectedValueOnce(new Error('Network error'))
      .mockResolvedValueOnce([])

    const wrapper = mount(Settings)
    await flushPromises()

    expect(wrapper.text()).toContain('Failed to load providers')
    expect(wrapper.text()).toContain('Network error')

    const retry = wrapper.findAll('button').find((button) => button.text() === 'Retry')
    await retry!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('No providers configured')
  })
})
