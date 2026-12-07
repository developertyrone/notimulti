import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import Settings from '../../src/views/Settings.vue'
import { fetchProviders } from '../../src/services/api'

vi.mock('../../src/services/api', () => ({
  fetchProviders: vi.fn()
}))

async function mountSettings(path = '/settings') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/settings', component: { template: '<div />' } }]
  })
  await router.push(path)
  await router.isReady()
  return mount(Settings, { global: { plugins: [router] } })
}

describe('Settings', () => {
  beforeEach(() => {
    vi.mocked(fetchProviders).mockReset()
  })

  it('explains that configuration is managed by files', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([])

    const wrapper = await mountSettings()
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

    const wrapper = await mountSettings()
    await flushPromises()

    expect(wrapper.text()).toContain('ops-telegram')
    expect(wrapper.text()).toContain('ops-email')
    expect(wrapper.text()).toContain('telegram')
    expect(wrapper.text()).toContain('email')

    const buttonLabels = wrapper.findAll('button').map((button) => button.text())
    expect(buttonLabels).not.toContain('Edit')
    expect(buttonLabels).not.toContain('Delete')
  })

  it('preselects the provider named in the query string', async () => {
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

    const wrapper = await mountSettings('/settings?provider=ops-email')
    await flushPromises()

    const selectedRow = wrapper.findAll('tr').find((row) => row.text().includes('ops-email'))
    expect(selectedRow?.attributes('aria-current')).toBe('true')
    expect(selectedRow?.text()).toContain('Selected')

    const otherRow = wrapper.findAll('tr').find((row) => row.text().includes('ops-telegram'))
    expect(otherRow?.attributes('aria-current')).toBeUndefined()
  })

  it('shows a load error and retries', async () => {
    vi.mocked(fetchProviders)
      .mockRejectedValueOnce(new Error('Network error'))
      .mockResolvedValueOnce([])

    const wrapper = await mountSettings()
    await flushPromises()

    expect(wrapper.text()).toContain('Failed to load providers')
    expect(wrapper.text()).toContain('Network error')

    const retry = wrapper.findAll('button').find((button) => button.text() === 'Retry')
    await retry!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('No providers configured')
  })
})
