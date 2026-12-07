import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import NotificationDetail from '../../src/components/NotificationDetail.vue'
import type { NotificationLogEntry } from '../../src/services/api'

function notification(overrides: Partial<NotificationLogEntry> = {}): NotificationLogEntry {
  return {
    id: 42,
    provider_id: 'telegram-ops',
    provider_type: 'telegram',
    recipient: 'chat-42',
    message: 'build 1234 failed',
    subject: 'CI failure',
    metadata: '{"build":1234,"branch":"main"}',
    priority: 'high',
    status: 'failed',
    error_message: 'chat not found',
    attempts: 3,
    created_at: '2026-12-07T11:55:00Z',
    delivered_at: null,
    is_test: false,
    ...overrides
  }
}

function mountDetail(overrides: Partial<NotificationLogEntry> = {}, isOpen = true) {
  return mount(NotificationDetail, {
    props: { notification: notification(overrides), isOpen }
  })
}

describe('NotificationDetail drawer', () => {
  it('does not render while closed', () => {
    const wrapper = mountDetail({}, false)

    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('renders the full notification body and metadata', () => {
    const wrapper = mountDetail()
    const text = wrapper.text()

    expect(wrapper.get('[role="dialog"]').exists()).toBe(true)
    expect(text).toContain('Notification Details')
    expect(text).toContain('42')
    expect(text).toContain('telegram-ops')
    expect(text).toContain('chat-42')
    expect(text).toContain('build 1234 failed')
    expect(text).toContain('CI failure')
    expect(text).toContain('chat not found')
    expect(text).toContain('"build": 1234')
    expect(text).toContain('"branch": "main"')
    expect(text).toContain('3')
    expect(text).toContain('Failed')
  })

  it('renders a null delivered_at as "not delivered"', () => {
    const wrapper = mountDetail({ delivered_at: null })

    expect(wrapper.get('[data-testid="delivered-at"]').text()).toBe('not delivered')
  })

  it('renders the delivered timestamp when present', () => {
    const wrapper = mountDetail({ status: 'sent', delivered_at: '2026-12-07T12:00:00Z' })

    expect(wrapper.get('[data-testid="delivered-at"]').text()).not.toBe('not delivered')
    expect(wrapper.get('[data-testid="delivered-at"]').text()).not.toBe('')
  })

  it('renders explicit empty values for absent metadata and error', () => {
    const wrapper = mountDetail({ metadata: null, error_message: null })

    expect(wrapper.get('[data-testid="metadata"]').text()).toBe('none')
    expect(wrapper.get('[data-testid="error"]').text()).toBe('none')
  })

  it('emits close from the close button and the overlay', async () => {
    const wrapper = mountDetail()

    await wrapper.get('[aria-label="Close details"]').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)

    await wrapper.get('[data-testid="detail-overlay"]').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(2)
  })

  it('does not render without a notification', () => {
    const wrapper = mount(NotificationDetail, {
      props: { notification: null, isOpen: true }
    })

    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })
})
