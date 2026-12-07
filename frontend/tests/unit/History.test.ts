import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import History from '../../src/views/History.vue'
import * as api from '../../src/services/api'
import type { NotificationLogEntry } from '../../src/services/api'

vi.mock('../../src/services/api', () => ({
  fetchProviders: vi.fn(),
  getNotificationHistory: vi.fn()
}))

function notification(overrides: Partial<NotificationLogEntry> = {}): NotificationLogEntry {
  return {
    id: 9,
    provider_id: 'email-ops',
    provider_type: 'email',
    recipient: 'ops@example.com',
    message: 'disk almost full',
    subject: 'Alert',
    metadata: '{"host":"db-1"}',
    priority: 'high',
    status: 'failed',
    error_message: 'smtp timeout',
    attempts: 4,
    created_at: '2026-12-07T11:55:00Z',
    delivered_at: null,
    is_test: false,
    ...overrides
  }
}

async function mountHistoryView() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/history', component: { template: '<div />' } }]
  })
  await router.push('/history')
  await router.isReady()

  const wrapper = mount(History, { global: { plugins: [router] } })
  await flushPromises()
  return wrapper
}

describe('History view', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    vi.mocked(api.fetchProviders).mockResolvedValue([])
    vi.mocked(api.getNotificationHistory).mockResolvedValue({
      notifications: [notification()],
      pagination: { page_size: 50, has_more: false }
    })
  })

  it('opens the detail drawer with the selected row', async () => {
    const wrapper = await mountHistoryView()

    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

    const details = wrapper.findAll('button').find((button) => button.text() === 'Details')
    await details!.trigger('click')

    const drawer = wrapper.get('[role="dialog"]')
    expect(drawer.text()).toContain('email-ops')
    expect(drawer.text()).toContain('disk almost full')
    expect(drawer.text()).toContain('smtp timeout')
    expect(drawer.text()).toContain('"host": "db-1"')
    expect(drawer.text()).toContain('4')
    expect(drawer.get('[data-testid="delivered-at"]').text()).toBe('not delivered')
  })

  it('opens the detail drawer from a mobile card', async () => {
    const wrapper = await mountHistoryView()

    await wrapper.get('[data-testid="notification-card"]').trigger('click')

    const drawer = wrapper.get('[role="dialog"]')
    expect(drawer.text()).toContain('email-ops')
    expect(drawer.text()).toContain('disk almost full')
    expect(drawer.text()).toContain('smtp timeout')
  })

  it('closes the drawer and clears the selection', async () => {
    const wrapper = await mountHistoryView()

    const details = wrapper.findAll('button').find((button) => button.text() === 'Details')
    await details!.trigger('click')
    await wrapper.get('[aria-label="Close details"]').trigger('click')

    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })
})
