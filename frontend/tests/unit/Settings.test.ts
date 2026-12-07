import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import Settings from '../../src/views/Settings.vue'
import ProviderCreateDrawer from '../../src/components/ProviderCreateDrawer.vue'
import { fetchProviderDetail, fetchProviders } from '../../src/services/api'

vi.mock('../../src/services/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../src/services/api')>()
  return {
    ...actual,
    fetchProviders: vi.fn(),
    fetchProviderDetail: vi.fn()
  }
})

async function mountSettings(path = '/settings') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/settings', component: { template: '<div />' } }]
  })
  await router.push(path)
  await router.isReady()
  return mount(Settings, { global: { plugins: [router] } })
}

function findNewProviderButton(wrapper: Awaited<ReturnType<typeof mountSettings>>) {
  return wrapper.findAll('button').find((button) => button.text().includes('New provider'))
}

describe('Settings', () => {
  beforeEach(() => {
    vi.mocked(fetchProviders).mockReset()
    vi.mocked(fetchProviderDetail).mockReset()
  })

  it('explains that configuration is managed by files and offers creation', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([])

    const wrapper = await mountSettings()
    await flushPromises()

    expect(wrapper.text()).toContain('Managed by files')
    expect(wrapper.text()).toContain('No providers configured')

    const newProvider = findNewProviderButton(wrapper)
    expect(newProvider?.attributes('disabled')).toBeUndefined()

    await newProvider!.trigger('click')
    expect(wrapper.findComponent(ProviderCreateDrawer).exists()).toBe(true)
  })

  it('opens the create drawer from the dashboard empty-state link', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([])

    const wrapper = await mountSettings('/settings?new=1')
    await flushPromises()

    expect(wrapper.findComponent(ProviderCreateDrawer).exists()).toBe(true)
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

  it('waits for the applied checksum and refreshes the list after create', async () => {
    vi.mocked(fetchProviders)
      .mockResolvedValueOnce([])
      .mockResolvedValueOnce([
        {
          id: 'new-email',
          type: 'email',
          status: 'initializing',
          last_updated: '2026-12-07T10:10:00Z'
        }
      ])
    vi.mocked(fetchProviderDetail).mockResolvedValue({
      id: 'new-email',
      type: 'email',
      status: 'initializing',
      last_updated: '2026-12-07T10:10:00Z',
      config_checksum: 'checksum-1'
    })

    const wrapper = await mountSettings()
    await flushPromises()

    await findNewProviderButton(wrapper)!.trigger('click')
    const drawer = wrapper.findComponent(ProviderCreateDrawer)
    drawer.vm.$emit('created', {
      id: 'new-email',
      type: 'email',
      enabled: true,
      config_checksum: 'checksum-1'
    })
    await flushPromises()

    expect(fetchProviderDetail).toHaveBeenCalledWith('new-email')
    expect(fetchProviders).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('new-email')
    expect(wrapper.findComponent(ProviderCreateDrawer).exists()).toBe(false)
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
