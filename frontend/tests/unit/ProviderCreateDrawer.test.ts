import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ProviderCreateDrawer from '../../src/components/ProviderCreateDrawer.vue'
import { ApiError, WRITE_FORBIDDEN_MESSAGE, createProvider } from '../../src/services/api'

vi.mock('../../src/services/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../src/services/api')>()
  return {
    ...actual,
    createProvider: vi.fn()
  }
})

function mountDrawer() {
  return mount(ProviderCreateDrawer)
}

async function submit(wrapper: ReturnType<typeof mountDrawer>) {
  await wrapper.find('form').trigger('submit')
  await flushPromises()
}

async function fillTelegram(wrapper: ReturnType<typeof mountDrawer>) {
  await wrapper.find('#provider-id').setValue('ops-telegram')
  await wrapper.find('#telegram-bot-token').setValue('123456:test-bot-token')
  await wrapper.find('#telegram-chat-id').setValue('987654321')
}

async function fillEmail(wrapper: ReturnType<typeof mountDrawer>) {
  await wrapper.find('#provider-id').setValue('ops-email')
  await wrapper.find('#provider-type').setValue('email')
  await wrapper.find('#email-host').setValue('smtp.example.com')
  await wrapper.find('#email-port').setValue('587')
  await wrapper.find('#email-username').setValue('ops@example.com')
  await wrapper.find('#email-password').setValue('smtp-password')
  await wrapper.find('#email-from').setValue('ops@example.com')
}

describe('ProviderCreateDrawer', () => {
  beforeEach(() => {
    vi.mocked(createProvider).mockReset()
  })

  it('shows only the fields for the selected provider type', async () => {
    const wrapper = mountDrawer()

    expect(wrapper.find('#telegram-bot-token').exists()).toBe(true)
    expect(wrapper.find('#telegram-chat-id').exists()).toBe(true)
    expect(wrapper.find('#email-host').exists()).toBe(false)

    await wrapper.find('#provider-type').setValue('email')

    expect(wrapper.find('#email-host').exists()).toBe(true)
    expect(wrapper.find('#email-port').exists()).toBe(true)
    expect(wrapper.find('#email-use-tls').exists()).toBe(true)
    expect(wrapper.find('#telegram-bot-token').exists()).toBe(false)
  })

  it('submits a telegram provider and clears the secret after success', async () => {
    const created = {
      id: 'ops-telegram',
      type: 'telegram',
      enabled: true,
      config_checksum: 'checksum-telegram'
    }
    vi.mocked(createProvider).mockResolvedValue(created)

    const wrapper = mountDrawer()
    await fillTelegram(wrapper)
    await submit(wrapper)

    expect(createProvider).toHaveBeenCalledWith({
      id: 'ops-telegram',
      type: 'telegram',
      enabled: true,
      config: {
        bot_token: '123456:test-bot-token',
        default_chat_id: '987654321',
        parse_mode: 'HTML',
        timeout_seconds: 5
      }
    })
    expect(wrapper.emitted('created')?.[0]).toEqual([created])

    const tokenInput = wrapper.find('#telegram-bot-token').element as HTMLInputElement
    expect(tokenInput.value).toBe('')
  })

  it('submits an email provider with its own field set', async () => {
    vi.mocked(createProvider).mockResolvedValue({
      id: 'ops-email',
      type: 'email',
      enabled: true,
      config_checksum: 'checksum-email'
    })

    const wrapper = mountDrawer()
    await fillEmail(wrapper)
    await submit(wrapper)

    expect(createProvider).toHaveBeenCalledWith({
      id: 'ops-email',
      type: 'email',
      enabled: true,
      config: {
        host: 'smtp.example.com',
        port: 587,
        username: 'ops@example.com',
        password: 'smtp-password',
        from: 'ops@example.com',
        use_tls: true,
        timeout_seconds: 10
      }
    })
    expect(wrapper.emitted('created')).toBeTruthy()

    const passwordInput = wrapper.find('#email-password').element as HTMLInputElement
    expect(passwordInput.value).toBe('')
  })

  it('shows a duplicate id as a field-level message', async () => {
    vi.mocked(createProvider).mockRejectedValue(
      new ApiError(409, 'provider id already exists', [
        { field: 'id', message: 'provider id "ops-telegram" already exists' }
      ])
    )

    const wrapper = mountDrawer()
    await fillTelegram(wrapper)
    await submit(wrapper)

    expect(wrapper.text()).toContain('provider id "ops-telegram" already exists')
    expect(wrapper.emitted('created')).toBeUndefined()
    expect(wrapper.find('#provider-id').attributes('aria-invalid')).toBe('true')
  })

  it('shows validation errors against their fields', async () => {
    vi.mocked(createProvider).mockRejectedValue(
      new ApiError(400, 'validation failed', [
        { field: 'port', message: 'port must be between 1 and 65535' }
      ])
    )

    const wrapper = mountDrawer()
    await fillEmail(wrapper)
    await submit(wrapper)

    expect(wrapper.text()).toContain('port must be between 1 and 65535')
    expect(wrapper.emitted('created')).toBeUndefined()
  })

  it('shows the admin-key message on 403 without reopening the key prompt', async () => {
    vi.mocked(createProvider).mockRejectedValue(new ApiError(403, WRITE_FORBIDDEN_MESSAGE))

    const wrapper = mountDrawer()
    await fillTelegram(wrapper)
    await submit(wrapper)

    expect(wrapper.text()).toContain(WRITE_FORBIDDEN_MESSAGE)
    expect(wrapper.emitted('created')).toBeUndefined()
  })

  it('emits close from the cancel and close controls', async () => {
    const wrapper = mountDrawer()

    await wrapper.find('button[aria-label="Close"]').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)

    const cancel = wrapper.findAll('button').find((button) => button.text() === 'Cancel')
    await cancel!.trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(2)
  })
})
