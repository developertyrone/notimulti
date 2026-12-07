import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import Settings from '../../src/views/Settings.vue'
import ProviderCreateDrawer from '../../src/components/ProviderCreateDrawer.vue'
import ProviderEditDrawer from '../../src/components/ProviderEditDrawer.vue'
import {
  ApiError,
  WRITE_FORBIDDEN_MESSAGE,
  fetchProviderDetail,
  fetchProviders,
  setProviderEnabled,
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
    updateProvider: vi.fn()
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
    expect(buttonLabels).toContain('Edit')
    expect(buttonLabels).toContain('Disable')
    expect(buttonLabels).toContain('Enable')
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
