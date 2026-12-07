import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import Settings from '../../src/views/Settings.vue'
import DeleteProviderDialog from '../../src/components/DeleteProviderDialog.vue'
import ProviderCreateDrawer from '../../src/components/ProviderCreateDrawer.vue'
import ProviderEditDrawer from '../../src/components/ProviderEditDrawer.vue'
import {
  ApiError,
  WRITE_FORBIDDEN_MESSAGE,
  deleteProvider,
  fetchProviderDetail,
  fetchProviders,
  setProviderEnabled,
  testProvider,
  updateProvider
} from '../../src/services/api'
import { isAuthRequired } from '../../src/services/auth'

vi.mock('../../src/services/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../src/services/api')>()
  return {
    ...actual,
    fetchProviders: vi.fn(),
    fetchProviderDetail: vi.fn(),
    setProviderEnabled: vi.fn(),
    updateProvider: vi.fn(),
    testProvider: vi.fn(),
    deleteProvider: vi.fn()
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

const telegramProvider = {
  id: 'ops-telegram',
  type: 'telegram',
  status: 'active',
  last_updated: '2026-12-07T10:00:00Z',
  enabled: true
}

const telegramDetail = {
  ...telegramProvider,
  config_checksum: 'old-checksum',
  config: {
    bot_token: '***oken',
    default_chat_id: '123456',
    parse_mode: 'HTML',
    timeout_seconds: 5
  }
}

describe('Settings', () => {
  beforeEach(() => {
    vi.mocked(fetchProviders).mockReset()
    vi.mocked(fetchProviderDetail).mockReset()
    vi.mocked(setProviderEnabled).mockReset()
    vi.mocked(updateProvider).mockReset()
    vi.mocked(testProvider).mockReset()
    vi.mocked(deleteProvider).mockReset()
  })

  afterEach(() => {
    vi.useRealTimers()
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

  it('lists providers with enabled state, edit and toggle actions', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([
      telegramProvider,
      {
        id: 'ops-email',
        type: 'email',
        status: 'disabled',
        last_updated: '2026-12-07T10:05:00Z',
        enabled: false
      }
    ])

    const wrapper = await mountSettings()
    await flushPromises()

    expect(wrapper.text()).toContain('ops-telegram')
    expect(wrapper.text()).toContain('ops-email')
    expect(wrapper.text()).toContain('telegram')
    expect(wrapper.text()).toContain('email')
    expect(wrapper.text()).toContain('Enabled')
    expect(wrapper.text()).toContain('Disabled')

    const buttonLabels = wrapper.findAll('button').map((button) => button.text())
    expect(buttonLabels).toContain('Test')
    expect(buttonLabels).toContain('Edit')
    expect(buttonLabels).toContain('Disable')
    expect(buttonLabels).toContain('Enable')
    expect(buttonLabels).toContain('Delete')
  })

  it('renders every provider as a stacked mobile card with all fields and actions', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([
      {
        ...telegramProvider,
        last_test_at: '2026-12-07T11:30:00Z',
        last_test_status: 'success'
      },
      {
        id: 'ops-email',
        type: 'email',
        status: 'disabled',
        last_updated: '2026-12-07T10:05:00Z',
        enabled: false
      }
    ])

    const wrapper = await mountSettings()
    await flushPromises()

    const cards = wrapper.findAll('[data-testid="provider-card"]')
    expect(cards).toHaveLength(2)

    expect(cards[0].text()).toContain('ops-telegram')
    expect(cards[0].text()).toContain('telegram')
    expect(cards[0].text()).toContain('Enabled')
    expect(cards[0].text()).toContain('Active')
    expect(cards[0].text()).toContain('Success')
    expect(cards[0].text()).toContain(new Date('2026-12-07T11:30:00Z').toLocaleString())
    expect(cards[0].text()).toContain(new Date('2026-12-07T10:00:00Z').toLocaleString())
    expect(cards[0].findAll('button').map((button) => button.text())).toEqual([
      'Test',
      'Disable',
      'Edit',
      'Delete'
    ])

    expect(cards[1].text()).toContain('ops-email')
    expect(cards[1].text()).toContain('email')
    expect(cards[1].text()).toContain('Disabled')
    expect(cards[1].findAll('button').map((button) => button.text())).toEqual([
      'Test',
      'Enable',
      'Edit',
      'Delete'
    ])
  })

  it('runs a test from a mobile card and reflects the result in that card', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([telegramProvider])
    vi.mocked(testProvider).mockResolvedValue({
      result: 'success',
      message: 'Test notification sent successfully',
      tested_at: '2026-12-07T12:00:00Z'
    })

    const wrapper = await mountSettings()
    await flushPromises()

    const card = wrapper.get('[data-testid="provider-card"]')
    await card.findAll('button').find((button) => button.text() === 'Test')!.trigger('click')
    await flushPromises()

    expect(testProvider).toHaveBeenCalledWith('ops-telegram')
    expect(card.text()).toContain('Success')
    expect(card.text()).toContain(new Date('2026-12-07T12:00:00Z').toLocaleString())
  })

  it('opens the edit drawer from a mobile card', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([
      telegramProvider,
      {
        id: 'ops-email',
        type: 'email',
        status: 'active',
        last_updated: '2026-12-07T10:05:00Z',
        enabled: true
      }
    ])
    vi.mocked(fetchProviderDetail).mockResolvedValue({
      ...telegramDetail,
      id: 'ops-email',
      type: 'email'
    })

    const wrapper = await mountSettings()
    await flushPromises()

    const card = wrapper.findAll('[data-testid="provider-card"]')[1]
    await card.findAll('button').find((button) => button.text() === 'Edit')!.trigger('click')
    await flushPromises()

    expect(fetchProviderDetail).toHaveBeenCalledWith('ops-email')
    expect(wrapper.findComponent(ProviderEditDrawer).exists()).toBe(true)
  })

  it('keeps the desktop table presentation with all providers', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([
      telegramProvider,
      {
        id: 'ops-email',
        type: 'email',
        status: 'disabled',
        last_updated: '2026-12-07T10:05:00Z',
        enabled: false
      }
    ])

    const wrapper = await mountSettings()
    await flushPromises()

    const table = wrapper.get('[data-testid="provider-table"]')
    expect(table.findAll('thead th')).toHaveLength(7)
    expect(table.findAll('tbody tr')).toHaveLength(2)
    expect(table.text()).toContain('ops-telegram')
    expect(table.text()).toContain('ops-email')
  })

  it('shows the persisted last test result, time and error on the row', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([
      {
        ...telegramProvider,
        last_test_at: '2026-12-07T11:30:00Z',
        last_test_status: 'failed',
        error_message: 'smtp authentication failed'
      }
    ])

    const wrapper = await mountSettings()
    await flushPromises()

    const row = wrapper.findAll('tr').find((candidate) => candidate.text().includes('ops-telegram'))
    expect(row!.text()).toContain('Failed')
    expect(row!.text()).toContain(new Date('2026-12-07T11:30:00Z').toLocaleString())
    expect(row!.text()).toContain('smtp authentication failed')
  })

  it('runs a test send and shows the result and time on the row', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([telegramProvider])
    vi.mocked(testProvider).mockResolvedValue({
      result: 'success',
      message: 'Test notification sent successfully',
      tested_at: '2026-12-07T12:00:00Z'
    })

    const wrapper = await mountSettings()
    await flushPromises()

    const test = wrapper.findAll('button').find((button) => button.text() === 'Test')
    await test!.trigger('click')
    await flushPromises()

    expect(testProvider).toHaveBeenCalledWith('ops-telegram')

    const row = wrapper.findAll('tr').find((candidate) => candidate.text().includes('ops-telegram'))
    expect(row!.text()).toContain('Success')
    expect(row!.text()).toContain(new Date('2026-12-07T12:00:00Z').toLocaleString())
  })

  it('shows the provider’s actual error text when a test send fails', async () => {
    const errorText =
      'test notification failed: non-retryable error: dial failed: SMTP AUTH failed: 535 "5.7.8 authentication failed"'
    vi.mocked(fetchProviders).mockResolvedValue([telegramProvider])
    vi.mocked(testProvider).mockResolvedValue({
      result: 'failed',
      message: 'Test notification failed',
      error_details: errorText,
      tested_at: '2026-12-07T12:05:00Z'
    })

    const wrapper = await mountSettings()
    await flushPromises()

    const test = wrapper.findAll('button').find((button) => button.text() === 'Test')
    await test!.trigger('click')
    await flushPromises()

    const row = wrapper.findAll('tr').find((candidate) => candidate.text().includes('ops-telegram'))
    expect(row!.text()).toContain('Failed')
    expect(row!.text()).toContain(errorText)
    expect(row!.text()).toContain(new Date('2026-12-07T12:05:00Z').toLocaleString())
  })

  it('requires confirmation naming the provider before deleting', async () => {
    vi.mocked(fetchProviders)
      .mockResolvedValueOnce([telegramProvider])
      .mockResolvedValueOnce([])
    vi.mocked(deleteProvider).mockResolvedValue(undefined)

    const wrapper = await mountSettings()
    await flushPromises()

    const openDelete = () =>
      wrapper.findAll('button').find((button) => button.text() === 'Delete')!.trigger('click')

    await openDelete()
    await flushPromises()

    const dialog = wrapper.findComponent(DeleteProviderDialog)
    expect(dialog.exists()).toBe(true)
    expect(dialog.text()).toContain('ops-telegram')
    expect(dialog.text()).toContain('notification history')
    expect(deleteProvider).not.toHaveBeenCalled()

    const cancel = dialog.findAll('button').find((button) => button.text() === 'Cancel')
    await cancel!.trigger('click')
    await flushPromises()
    expect(wrapper.findComponent(DeleteProviderDialog).exists()).toBe(false)
    expect(deleteProvider).not.toHaveBeenCalled()

    await openDelete()
    await flushPromises()
    await wrapper.get('[data-testid="confirm-delete"]').trigger('click')
    await flushPromises()

    expect(deleteProvider).toHaveBeenCalledWith('ops-telegram')
    expect(wrapper.findComponent(DeleteProviderDialog).exists()).toBe(false)
    expect(wrapper.text()).toContain('deleted')
    expect(wrapper.text()).toContain('notification history')
    expect(
      wrapper.findAll('tr').find((candidate) => candidate.text().includes('ops-telegram'))
    ).toBeUndefined()
  })

  it('keeps the confirmation open with the admin-key message on a 403 delete', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([telegramProvider])
    vi.mocked(deleteProvider).mockRejectedValue(
      new ApiError(403, WRITE_FORBIDDEN_MESSAGE)
    )

    const wrapper = await mountSettings()
    await flushPromises()

    const openDelete = wrapper.findAll('button').find((button) => button.text() === 'Delete')
    await openDelete!.trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="confirm-delete"]').trigger('click')
    await flushPromises()

    const dialog = wrapper.findComponent(DeleteProviderDialog)
    expect(dialog.exists()).toBe(true)
    expect(dialog.text()).toContain(WRITE_FORBIDDEN_MESSAGE)
    expect(fetchProviders).toHaveBeenCalledTimes(1)
    expect(
      wrapper.findAll('tr').find((candidate) => candidate.text().includes('ops-telegram'))
    ).toBeDefined()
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

  it('opens the edit drawer with non-secret values and a blank secret', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([telegramProvider])
    vi.mocked(fetchProviderDetail).mockResolvedValue(telegramDetail)

    const wrapper = await mountSettings()
    await flushPromises()

    const edit = wrapper.findAll('button').find((button) => button.text() === 'Edit')
    await edit!.trigger('click')
    await flushPromises()

    expect(wrapper.findComponent(ProviderEditDrawer).exists()).toBe(true)
    expect((wrapper.find('#provider-id').element as HTMLInputElement).value).toBe('ops-telegram')
    expect(wrapper.find('#provider-id').attributes('disabled')).toBeDefined()
    expect(wrapper.find('#provider-type').attributes('disabled')).toBeDefined()
    expect((wrapper.find('#telegram-chat-id').element as HTMLInputElement).value).toBe('123456')
    expect((wrapper.find('#telegram-bot-token').element as HTMLInputElement).value).toBe('')

    expect(fetchProviderDetail).toHaveBeenCalledWith('ops-telegram')
  })

  it('reports saving, pending reload, then applied once the checksum changes', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    vi.mocked(fetchProviders).mockResolvedValue([telegramProvider])
    vi.mocked(fetchProviderDetail)
      .mockResolvedValueOnce(telegramDetail)
      .mockResolvedValueOnce({ ...telegramDetail })
      .mockResolvedValueOnce({ ...telegramDetail, config_checksum: 'new-checksum' })

    let resolveUpdate!: (value: {
      id: string
      type: string
      enabled: boolean
      config_checksum: string
    }) => void
    vi.mocked(updateProvider).mockReturnValue(
      new Promise((resolve) => {
        resolveUpdate = resolve
      })
    )

    const wrapper = await mountSettings()
    await flushPromises()

    const edit = wrapper.findAll('button').find((button) => button.text() === 'Edit')
    await edit!.trigger('click')
    await flushPromises()

    await wrapper.find('#telegram-chat-id').setValue('999999')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('Saving…')

    resolveUpdate({
      id: 'ops-telegram',
      type: 'telegram',
      enabled: true,
      config_checksum: 'new-checksum'
    })
    await flushPromises()

    expect(wrapper.text()).toContain('Pending reload')

    await vi.advanceTimersByTimeAsync(1000)
    await flushPromises()

    expect(wrapper.text()).toContain('Applied')
    expect(updateProvider).toHaveBeenCalledWith('ops-telegram', {
      id: 'ops-telegram',
      type: 'telegram',
      enabled: true,
      config: {
        bot_token: '',
        default_chat_id: '999999',
        parse_mode: 'HTML',
        timeout_seconds: 5
      }
    })
  })

  it('reports reload failed with the server text when the watcher rejects the file', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([telegramProvider])
    vi.mocked(fetchProviderDetail)
      .mockResolvedValueOnce(telegramDetail)
      .mockResolvedValueOnce({
        ...telegramDetail,
        reload_error: 'failed to parse JSON: unexpected end of JSON input'
      })
    vi.mocked(updateProvider).mockResolvedValue({
      id: 'ops-telegram',
      type: 'telegram',
      enabled: true,
      config_checksum: 'new-checksum'
    })

    const wrapper = await mountSettings()
    await flushPromises()

    const edit = wrapper.findAll('button').find((button) => button.text() === 'Edit')
    await edit!.trigger('click')
    await flushPromises()

    await wrapper.find('#telegram-chat-id').setValue('999999')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('Reload failed')
    expect(wrapper.text()).toContain('failed to parse JSON: unexpected end of JSON input')
  })

  it('toggles a provider from the list and waits for the applied checksum', async () => {
    vi.mocked(fetchProviders)
      .mockResolvedValueOnce([telegramProvider])
      .mockResolvedValueOnce([
        {
          ...telegramProvider,
          status: 'disabled',
          enabled: false,
          config_checksum: 'disabled-checksum'
        }
      ])
    vi.mocked(setProviderEnabled).mockResolvedValue({
      id: 'ops-telegram',
      type: 'telegram',
      enabled: false,
      config_checksum: 'disabled-checksum'
    })
    vi.mocked(fetchProviderDetail).mockResolvedValue({
      ...telegramDetail,
      status: 'disabled',
      enabled: false,
      config_checksum: 'disabled-checksum'
    })

    const wrapper = await mountSettings()
    await flushPromises()

    const disable = wrapper.findAll('button').find((button) => button.text() === 'Disable')
    await disable!.trigger('click')
    await flushPromises()

    expect(setProviderEnabled).toHaveBeenCalledWith('ops-telegram', false)
    expect(wrapper.text()).toContain('Applied')
    expect(wrapper.text()).toContain('Disabled')

    const enable = wrapper.findAll('button').find((button) => button.text() === 'Enable')
    expect(enable).toBeTruthy()
  })

  it('shows the admin-key message on a 403 toggle without opening the key prompt', async () => {
    vi.mocked(fetchProviders).mockResolvedValue([telegramProvider])
    vi.mocked(setProviderEnabled).mockRejectedValue(
      new ApiError(403, WRITE_FORBIDDEN_MESSAGE)
    )

    const wrapper = await mountSettings()
    await flushPromises()

    const disable = wrapper.findAll('button').find((button) => button.text() === 'Disable')
    await disable!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain(WRITE_FORBIDDEN_MESSAGE)
    expect(isAuthRequired.value).toBe(false)
    expect(wrapper.find('[data-testid="save-timeline"]').exists()).toBe(false)
  })
})
