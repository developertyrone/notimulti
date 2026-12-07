import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import NotificationHistory from '../../src/components/NotificationHistory.vue'
import * as api from '../../src/services/api'
import type { NotificationLogEntry } from '../../src/services/api'

vi.mock('../../src/services/api', () => ({
  fetchProviders: vi.fn(),
  getNotificationHistory: vi.fn()
}))

function entry(overrides: Partial<NotificationLogEntry> = {}): NotificationLogEntry {
  return {
    id: 20,
    provider_id: 'telegram-ops',
    provider_type: 'telegram',
    recipient: 'chat-42',
    message: 'build finished',
    priority: 'normal',
    status: 'sent',
    attempts: 1,
    created_at: '2026-12-07 12:00:00',
    is_test: false,
    ...overrides
  }
}

function response(
  notifications: NotificationLogEntry[] | null,
  pagination: { page_size: number; has_more: boolean; next_cursor?: number } = {
    page_size: 50,
    has_more: false
  }
) {
  return { notifications, pagination }
}

/**
 * Mounts at a /history URL carrying the given query string, so the tests can
 * assert that filters are read from (and written to) the address bar.
 */
async function mountHistory(path = '/history') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/history', component: { template: '<div />' } }]
  })
  await router.push(path)
  await router.isReady()

  const wrapper = mount(NotificationHistory, { global: { plugins: [router] } })
  await flushPromises()

  return { wrapper, router }
}

/** Matches the backend's SQLite DATETIME text comparison. */
function sqliteTimestamp(value: string): string {
  return new Date(value).toISOString().slice(0, 19).replace('T', ' ')
}

describe('NotificationHistory', () => {
  beforeEach(() => {
    vi.resetAllMocks()

    vi.mocked(api.fetchProviders).mockResolvedValue([
      {
        id: 'telegram-ops',
        type: 'telegram',
        status: 'active',
        last_updated: '2026-12-07T11:59:00Z'
      },
      {
        id: 'email-ops',
        type: 'email',
        status: 'active',
        last_updated: '2026-12-07T11:59:00Z'
      }
    ])
    vi.mocked(api.getNotificationHistory).mockResolvedValue(response([entry()]))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('renders every notification as a stacked mobile card with relative time', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-12-07T14:00:00Z'))
    vi.mocked(api.getNotificationHistory).mockResolvedValue(
      response([
        entry({
          id: 20,
          subject: 'Build finished',
          status: 'sent',
          created_at: '2026-12-07T12:00:00Z'
        }),
        entry({
          id: 21,
          provider_id: 'email-ops',
          provider_type: 'email',
          recipient: 'oncall@example.com',
          message: 'disk almost full',
          subject: null,
          status: 'failed',
          created_at: '2026-12-07T13:59:30Z'
        })
      ])
    )

    const { wrapper } = await mountHistory()

    const cards = wrapper.findAll('[data-testid="notification-card"]')
    expect(cards).toHaveLength(2)

    expect(cards[0].text()).toContain('telegram-ops')
    expect(cards[0].text()).toContain('telegram')
    expect(cards[0].text()).toContain('Sent')
    expect(cards[0].text()).toContain('Build finished')
    expect(cards[0].text()).toContain('2 hr ago')

    expect(cards[1].text()).toContain('email-ops')
    expect(cards[1].text()).toContain('Failed')
    expect(cards[1].text()).toContain('disk almost full')
    expect(cards[1].text()).toContain('just now')
  })

  it('opens the detail view when a mobile card is clicked', async () => {
    vi.mocked(api.getNotificationHistory).mockResolvedValue(
      response([entry({ id: 77 })])
    )

    const { wrapper } = await mountHistory()

    await wrapper.get('[data-testid="notification-card"]').trigger('click')

    expect(wrapper.emitted('show-detail')).toHaveLength(1)
    expect(wrapper.emitted('show-detail')![0][0]).toMatchObject({ id: 77 })
  })

  it('keeps the desktop table presentation with every notification', async () => {
    vi.mocked(api.getNotificationHistory).mockResolvedValue(
      response([entry({ id: 20 }), entry({ id: 21, provider_id: 'email-ops' })])
    )

    const { wrapper } = await mountHistory()

    const table = wrapper.get('[data-testid="notification-table"]')
    expect(table.findAll('tbody tr')).toHaveLength(2)
    expect(table.text()).toContain('telegram-ops')
    expect(table.text()).toContain('email-ops')
  })

  it('renders notification rows after loading', async () => {
    const { wrapper } = await mountHistory()

    expect(api.getNotificationHistory).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).toContain('telegram-ops')
    expect(wrapper.text()).toContain('chat-42')
    expect(wrapper.text()).toContain('build finished')
    expect(wrapper.find('table').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('Loading notifications')
  })

  it('renders the empty state when the API returns no rows', async () => {
    vi.mocked(api.getNotificationHistory).mockResolvedValue(response([]))

    const { wrapper } = await mountHistory()

    expect(wrapper.text()).toContain('No notifications found')
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('treats a null notifications list as an empty list', async () => {
    vi.mocked(api.getNotificationHistory).mockResolvedValue(response(null))

    const { wrapper } = await mountHistory()

    expect(wrapper.text()).toContain('No notifications found')
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('renders the error state and can retry', async () => {
    vi.mocked(api.getNotificationHistory).mockRejectedValueOnce(new Error('history offline'))

    const { wrapper } = await mountHistory()

    expect(wrapper.text()).toContain('Failed to load notifications')
    expect(wrapper.text()).toContain('history offline')

    vi.mocked(api.getNotificationHistory).mockResolvedValueOnce(response([entry()]))
    const retry = wrapper.findAll('button').find((button) => button.text() === 'Retry')
    await retry!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('telegram-ops')
    expect(wrapper.text()).not.toContain('history offline')
  })

  it('renders every filter control, including the provider type', async () => {
    const { wrapper } = await mountHistory()

    expect(wrapper.find('#provider-filter').exists()).toBe(true)
    expect(wrapper.find('#type-filter').exists()).toBe(true)
    expect(wrapper.find('#status-filter').exists()).toBe(true)
    expect(wrapper.find('#date-from').exists()).toBe(true)
    expect(wrapper.find('#date-to').exists()).toBe(true)
    expect(wrapper.find('#include-tests').exists()).toBe(true)

    const typeValues = wrapper
      .findAll('#type-filter option')
      .map((option) => (option.element as HTMLOptionElement).value)
    expect(typeValues).toEqual(['', 'telegram', 'email'])
  })

  it('reads shareable filters from the query string and requests them once', async () => {
    await mountHistory(
      '/history?provider_id=telegram-ops&provider_type=telegram&status=failed' +
        '&date_from=2026-12-01T10:00&date_to=2026-12-02T11:30&include_tests=false'
    )

    expect(api.getNotificationHistory).toHaveBeenCalledTimes(1)
    expect(api.getNotificationHistory).toHaveBeenCalledWith({
      page_size: 50,
      include_tests: false,
      provider_id: 'telegram-ops',
      provider_type: 'telegram',
      status: 'failed',
      date_from: sqliteTimestamp('2026-12-01T10:00'),
      date_to: sqliteTimestamp('2026-12-02T11:30')
    })
  })

  it('reflects shareable filters in the controls', async () => {
    const { wrapper } = await mountHistory(
      '/history?provider_id=email-ops&provider_type=email&status=sent&include_tests=false'
    )

    expect((wrapper.get('#provider-filter').element as HTMLSelectElement).value).toBe('email-ops')
    expect((wrapper.get('#type-filter').element as HTMLSelectElement).value).toBe('email')
    expect((wrapper.get('#status-filter').element as HTMLSelectElement).value).toBe('sent')
    expect((wrapper.get('#include-tests').element as HTMLInputElement).checked).toBe(false)
  })

  it('changing a filter resets the cursor and issues exactly one request', async () => {
    vi.mocked(api.getNotificationHistory).mockResolvedValue(
      response([entry()], { page_size: 50, has_more: true, next_cursor: 10 })
    )

    const { wrapper, router } = await mountHistory()

    // Move off the first page so the reset is observable.
    await wrapper.get('[aria-label="Next page"]').trigger('click')
    await flushPromises()
    expect(api.getNotificationHistory).toHaveBeenLastCalledWith(
      expect.objectContaining({ cursor: 10 })
    )

    vi.mocked(api.getNotificationHistory).mockClear()

    await wrapper.get('#provider-filter').setValue('telegram-ops')
    await flushPromises()

    expect(api.getNotificationHistory).toHaveBeenCalledTimes(1)
    const request = vi.mocked(api.getNotificationHistory).mock.calls[0][0]
    expect(request).toMatchObject({
      page_size: 50,
      provider_id: 'telegram-ops',
      include_tests: true
    })
    expect(request?.cursor).toBeUndefined()
    expect(router.currentRoute.value.query.provider_id).toBe('telegram-ops')
  })

  it('serialises the include-tests toggle into the query string', async () => {
    const { wrapper, router } = await mountHistory()

    await wrapper.get('#include-tests').setValue(false)
    await flushPromises()

    expect(router.currentRoute.value.query.include_tests).toBe('false')
    expect(api.getNotificationHistory).toHaveBeenLastCalledWith(
      expect.objectContaining({ include_tests: false })
    )
  })

  it('serialises type, status and date filters into the query string', async () => {
    const { wrapper, router } = await mountHistory()

    await wrapper.get('#type-filter').setValue('email')
    await wrapper.get('#status-filter').setValue('failed')
    await wrapper.get('#date-from').setValue('2026-12-01T10:00')
    await wrapper.get('#date-to').setValue('2026-12-02T11:30')
    await flushPromises()

    expect(router.currentRoute.value.query).toMatchObject({
      provider_type: 'email',
      status: 'failed',
      date_from: '2026-12-01T10:00',
      date_to: '2026-12-02T11:30'
    })
    expect(api.getNotificationHistory).toHaveBeenLastCalledWith(
      expect.objectContaining({
        provider_type: 'email',
        status: 'failed',
        date_from: sqliteTimestamp('2026-12-01T10:00'),
        date_to: sqliteTimestamp('2026-12-02T11:30')
      })
    )
  })

  it('pages forward with next_cursor and back to the same rows', async () => {
    const firstPage = response([entry({ id: 20, provider_id: 'first-page' })], {
      page_size: 50,
      has_more: true,
      next_cursor: 10
    })
    const secondPage = response([entry({ id: 10, provider_id: 'second-page' })], {
      page_size: 50,
      has_more: false
    })
    vi.mocked(api.getNotificationHistory).mockImplementation(async (filters) =>
      filters?.cursor === 10 ? secondPage : firstPage
    )

    const { wrapper } = await mountHistory()

    expect(wrapper.text()).toContain('first-page')

    await wrapper.get('[aria-label="Next page"]').trigger('click')
    await flushPromises()

    expect(api.getNotificationHistory).toHaveBeenLastCalledWith(
      expect.objectContaining({ cursor: 10, page_size: 50 })
    )
    expect(wrapper.text()).toContain('second-page')
    expect(wrapper.text()).not.toContain('first-page')

    await wrapper.get('[aria-label="Previous page"]').trigger('click')
    await flushPromises()

    const backRequest = vi.mocked(api.getNotificationHistory).mock.calls.at(-1)?.[0]
    expect(backRequest?.cursor).toBeUndefined()
    expect(wrapper.text()).toContain('first-page')
    expect(wrapper.text()).not.toContain('second-page')
  })

  it('disables next when the API returns no next_cursor', async () => {
    const { wrapper } = await mountHistory()

    expect(
      wrapper.get('[aria-label="Next page"]').attributes('disabled')
    ).toBeDefined()
    expect(
      wrapper.get('[aria-label="Previous page"]').attributes('disabled')
    ).toBeDefined()
  })

  it('emits the full notification when Details is clicked', async () => {
    const notification = entry({ id: 77 })
    vi.mocked(api.getNotificationHistory).mockResolvedValue(response([notification]))

    const { wrapper } = await mountHistory()
    const details = wrapper.findAll('button').find((button) => button.text() === 'Details')
    await details!.trigger('click')

    expect(wrapper.emitted('show-detail')).toHaveLength(1)
    expect(wrapper.emitted('show-detail')![0][0]).toMatchObject({ id: 77 })
  })
})
