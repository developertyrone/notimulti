import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import Dashboard from '../../src/views/Dashboard.vue'
import ProviderCard from '../../src/components/ProviderCard.vue'
import * as api from '../../src/services/api'

vi.mock('../../src/services/api', () => ({
  fetchProviders: vi.fn(),
  getNotificationHistory: vi.fn(),
  testProvider: vi.fn()
}))

const NOW = new Date('2026-12-07T12:00:00.000Z')

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: { template: '<div />' } },
      { path: '/settings', component: { template: '<div />' } }
    ]
  })
}

async function mountDashboard() {
  const router = makeRouter()
  const wrapper = mount(Dashboard, { global: { plugins: [router] } })
  await router.isReady()
  return wrapper
}

function emptyHistory() {
  return {
    notifications: [],
    pagination: { page_size: 100, has_more: false }
  }
}

describe('Dashboard', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)

    vi.mocked(api.fetchProviders).mockResolvedValue([])
    vi.mocked(api.getNotificationHistory).mockResolvedValue(emptyHistory())
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('should render loading state initially', async () => {
    vi.mocked(api.fetchProviders).mockImplementation(() => new Promise(() => {}))

    const wrapper = await mountDashboard()

    expect(wrapper.text()).toContain('Loading providers')
  })

  it('should render provider list after loading', async () => {
    vi.mocked(api.fetchProviders).mockResolvedValue([
      {
        id: 'test-1',
        type: 'telegram',
        status: 'active',
        last_updated: '2025-01-01T00:00:00Z'
      },
      {
        id: 'test-2',
        type: 'email',
        status: 'error',
        last_updated: '2025-01-01T00:00:00Z',
        error_message: 'Connection failed'
      }
    ])

    const wrapper = await mountDashboard()
    await flushPromises()

    const cards = wrapper.findAllComponents(ProviderCard)
    expect(cards).toHaveLength(2)
    expect(wrapper.text()).not.toContain('Loading providers')
  })

  it('renders the empty state with a create call-to-action when there are no providers', async () => {
    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.text()).toContain('No providers configured')

    const createLink = wrapper.get('a[href="/settings?new=1"]')
    expect(createLink.text()).toContain('Add your first provider')

    // The empty state replaces the provider list rather than showing zero rows.
    expect(wrapper.find('table').exists()).toBe(false)
    expect(wrapper.findAllComponents(ProviderCard)).toHaveLength(0)
  })

  it('should render error state on fetch failure', async () => {
    vi.mocked(api.fetchProviders).mockRejectedValue(new Error('Network error'))

    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.text()).toContain('Failed to load providers')
    expect(wrapper.text()).toContain('Network error')
  })

  it('should have retry button in error state', async () => {
    vi.mocked(api.fetchProviders).mockRejectedValue(new Error('Network error'))

    const wrapper = await mountDashboard()
    await flushPromises()

    const retryButton = wrapper.find('button')
    expect(retryButton.exists()).toBe(true)
    expect(retryButton.text()).toContain('Retry')
  })

  it('should retry loading when retry button clicked', async () => {
    vi.mocked(api.fetchProviders)
      .mockRejectedValueOnce(new Error('Network error'))
      .mockResolvedValueOnce([])

    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.text()).toContain('Failed to load providers')

    const retryButton = wrapper.find('button')
    await retryButton.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('No providers configured')
    expect(wrapper.text()).not.toContain('Failed to load providers')
  })

  it('should set up auto-refresh interval', async () => {
    const wrapper = await mountDashboard()
    await flushPromises()

    expect(api.fetchProviders).toHaveBeenCalledTimes(1)
    expect(api.getNotificationHistory).toHaveBeenCalledTimes(1)

    vi.advanceTimersByTime(30000)
    await flushPromises()

    expect(api.fetchProviders).toHaveBeenCalledTimes(2)
    expect(api.getNotificationHistory).toHaveBeenCalledTimes(2)

    vi.advanceTimersByTime(30000)
    await flushPromises()

    expect(api.fetchProviders).toHaveBeenCalledTimes(3)
    expect(api.getNotificationHistory).toHaveBeenCalledTimes(3)
  })

  it('should clear interval on unmount', async () => {
    const wrapper = await mountDashboard()
    await flushPromises()

    wrapper.unmount()

    vi.advanceTimersByTime(30000)
    await flushPromises()

    expect(api.fetchProviders).toHaveBeenCalledTimes(1)
    expect(api.getNotificationHistory).toHaveBeenCalledTimes(1)
  })

  it('should display last refreshed time', async () => {
    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.text()).toContain('Last refreshed:')
    expect(wrapper.text()).toContain('Auto-refresh every 30 seconds')
  })

  it('should not show last refreshed during loading', async () => {
    vi.mocked(api.fetchProviders).mockImplementation(() => new Promise(() => {}))

    const wrapper = await mountDashboard()

    expect(wrapper.text()).not.toContain('Last refreshed:')
  })

  it('should not show last refreshed in error state', async () => {
    vi.mocked(api.fetchProviders).mockRejectedValue(new Error('Network error'))

    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.text()).not.toContain('Last refreshed:')
  })

  it('aggregates the 24h strip from one history request', async () => {
    vi.mocked(api.getNotificationHistory).mockResolvedValue({
      notifications: [
        { status: 'sent' },
        { status: 'sent' },
        { status: 'failed' },
        { status: 'retrying' },
        { status: 'pending' },
        { status: 'sent' }
      ],
      pagination: { page_size: 100, has_more: false }
    })

    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.get('[data-testid="health-sent"]').text()).toContain('3')
    expect(wrapper.get('[data-testid="health-failed"]').text()).toContain('1')
    expect(wrapper.get('[data-testid="health-retrying"]').text()).toContain('1')
    expect(wrapper.get('[data-testid="health-pending"]').text()).toContain('1')

    expect(api.getNotificationHistory).toHaveBeenCalledTimes(1)
    expect(api.getNotificationHistory).toHaveBeenCalledWith({
      date_from: '2026-12-06 12:00:00',
      page_size: 100
    })
  })

  it('keeps provider rows visible when delivery history is unavailable', async () => {
    vi.mocked(api.fetchProviders).mockResolvedValue([
      {
        id: 'ops-telegram',
        type: 'telegram',
        status: 'active',
        last_updated: '2026-12-07T11:59:00Z'
      }
    ])
    vi.mocked(api.getNotificationHistory).mockRejectedValue(new Error('history offline'))

    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.text()).toContain('Delivery history unavailable')
    expect(wrapper.text()).toContain('ops-telegram')
  })

  it('renders the all-error state naming every failing provider', async () => {
    vi.mocked(api.fetchProviders).mockResolvedValue([
      {
        id: 'broken-telegram',
        type: 'telegram',
        status: 'error',
        last_updated: '2026-12-07T11:59:00Z',
        error_message: 'bot token rejected'
      },
      {
        id: 'broken-email',
        type: 'email',
        status: 'error',
        last_updated: '2026-12-07T11:59:00Z',
        error_message: 'smtp unreachable'
      }
    ])

    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.get('#all-error-heading').text()).toContain('All providers are failing')

    const alert = wrapper.get('[role="alert"]')
    expect(alert.text()).toContain('broken-telegram')
    expect(alert.text()).toContain('broken-email')
  })

  it('does not render the all-error state while any provider is healthy', async () => {
    vi.mocked(api.fetchProviders).mockResolvedValue([
      {
        id: 'broken-telegram',
        type: 'telegram',
        status: 'error',
        last_updated: '2026-12-07T11:59:00Z'
      },
      {
        id: 'healthy-email',
        type: 'email',
        status: 'active',
        last_updated: '2026-12-07T11:59:00Z'
      }
    ])

    const wrapper = await mountDashboard()
    await flushPromises()

    expect(wrapper.find('#all-error-heading').exists()).toBe(false)
  })
})
