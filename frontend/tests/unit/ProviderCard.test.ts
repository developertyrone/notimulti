import { describe, it, expect, vi, afterEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ProviderCard from '../../src/components/ProviderCard.vue'
import StatusBadge from '../../src/components/StatusBadge.vue'
import type { Provider } from '../../src/services/api'
import { isAuthRequired, provideApiKey } from '../../src/services/auth'
import { markOffline, markOnline } from '../../src/services/connection'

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

async function mountCard(provider: Provider) {
  const router = makeRouter()
  const wrapper = mount(ProviderCard, {
    props: { provider },
    global: { plugins: [router] }
  })
  await router.isReady()
  return wrapper
}

describe('ProviderCard', () => {
  const mockProvider = {
    id: 'test-telegram',
    type: 'telegram',
    status: 'active',
    last_updated: '2025-01-01T12:00:00Z'
  }

  afterEach(() => {
    vi.useRealTimers()
    markOnline()
  })

  it('should render provider information', async () => {
    const wrapper = await mountCard(mockProvider)

    expect(wrapper.text()).toContain('test-telegram')
    expect(wrapper.text()).toContain('telegram')
  })

  it('should render StatusBadge component', async () => {
    const wrapper = await mountCard(mockProvider)

    const badge = wrapper.findComponent(StatusBadge)
    expect(badge.exists()).toBe(true)
    expect(badge.props('status')).toBe('active')
  })

  it('should format timestamp correctly', async () => {
    const wrapper = await mountCard(mockProvider)

    expect(wrapper.text()).toContain('Last updated:')
  })

  it('should display error message when present', async () => {
    const wrapper = await mountCard({
      ...mockProvider,
      status: 'error',
      error_message: 'Connection failed'
    })

    expect(wrapper.text()).toContain('Connection failed')
  })

  it('should not display error message when not present', async () => {
    const wrapper = await mountCard(mockProvider)

    const errorText = wrapper.find('.text-red-600')
    expect(errorText.exists()).toBe(false)
  })

  it('should handle invalid timestamp gracefully', async () => {
    const wrapper = await mountCard({ ...mockProvider, last_updated: 'invalid-date' })

    expect(wrapper.text()).toContain('Invalid Date')
  })

  it('should display provider type', async () => {
    const wrapper = await mountCard(mockProvider)

    expect(wrapper.text()).toContain('telegram')
  })

  it('renders Test and Edit row actions', async () => {
    const wrapper = await mountCard(mockProvider)

    const buttonLabels = wrapper.findAll('button').map((button) => button.text())
    expect(buttonLabels).toContain('Test')

    const editLink = wrapper.get('a')
    expect(editLink.text()).toBe('Edit')
    expect(editLink.attributes('href')).toBe('/settings?provider=test-telegram')
  })

  it('disables the test action while the server is unreachable', async () => {
    markOffline()
    const wrapper = await mountCard(mockProvider)

    const testButton = wrapper.findAll('button').find((button) => button.text() === 'Test')
    expect(testButton).toBeDefined()
    expect(testButton!.attributes('disabled')).toBeDefined()
  })

  it('shows the admin-key message inline for a 403 on a write', async () => {
    provideApiKey('')
    const fetchMock = vi.fn().mockResolvedValue({ ok: false, status: 403 })
    global.fetch = fetchMock

    const wrapper = await mountCard(mockProvider)

    const testButton = wrapper.findAll('button').find((button) => button.text() === 'Test')
    await testButton!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('This key cannot modify providers.')
    expect(isAuthRequired.value).toBe(false)
  })

  it('shows the last test result when present', async () => {
    const wrapper = await mountCard({
      ...mockProvider,
      last_test_at: '2026-12-07T11:50:00Z',
      last_test_status: 'success'
    })

    expect(wrapper.text()).toContain('Last test:')
    expect(wrapper.text()).toContain('Success')
  })

  it('does not mark a status exactly 5 minutes old as stale', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(NOW)

    const wrapper = await mountCard({
      ...mockProvider,
      status_checked_at: '2026-12-07T11:55:00.000Z'
    })

    expect(wrapper.text()).toContain('Status checked 5 min ago')
    expect(wrapper.text()).not.toContain('Stale')
  })

  it('marks a status older than 5 minutes as stale', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(NOW)

    const wrapper = await mountCard({
      ...mockProvider,
      status_checked_at: '2026-12-07T11:54:59.999Z'
    })

    expect(wrapper.text()).toContain('Stale')
    expect(wrapper.text()).toContain('over 5 minutes old')
  })

  it('does not mark a fresh status as stale', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(NOW)

    const wrapper = await mountCard({
      ...mockProvider,
      status_checked_at: '2026-12-07T11:59:30.000Z'
    })

    expect(wrapper.text()).toContain('Status checked just now')
    expect(wrapper.text()).not.toContain('Stale')
  })
})
