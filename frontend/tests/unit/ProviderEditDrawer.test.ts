import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ProviderEditDrawer from '../../src/components/ProviderEditDrawer.vue'
import { ApiError, WRITE_FORBIDDEN_MESSAGE, updateProvider } from '../../src/services/api'

vi.mock('../../src/services/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../src/services/api')>()
  return {
    ...actual,
    updateProvider: vi.fn()
  }
})

const provider = {
  id: 'ops-email',
  type: 'email',
  status: 'active',
  last_updated: '2026-12-07T10:00:00Z',
  enabled: false,
  config_checksum: 'old-checksum',
  config: {
    host: 'smtp.example.com',
    port: 587,
    username: 'ops@example.com',
    password: '****masked****',
    from: 'ops@example.com',
    use_tls: true,
    timeout_seconds: 10
  }
}

function mountDrawer() {
  return mount(ProviderEditDrawer, { props: { provider } })
}

async function submit(wrapper: ReturnType<typeof mountDrawer>) {
  await wrapper.find('form').trigger('submit')
  await flushPromises()
}

describe('ProviderEditDrawer', () => {
  beforeEach(() => {
    vi.mocked(updateProvider).mockReset()
  })

  it('prefills non-secret values and leaves the secret blank', () => {
    const wrapper = mountDrawer()

    expect(wrapper.text()).toContain('Edit provider')
    expect((wrapper.find('#provider-id').element as HTMLInputElement).value).toBe('ops-email')
    expect(wrapper.find('#provider-id').attributes('disabled')).toBeDefined()
    expect(wrapper.find('#provider-type').attributes('disabled')).toBeDefined()

    expect((wrapper.find('#email-host').element as HTMLInputElement).value).toBe('smtp.example.com')
    expect((wrapper.find('#email-port').element as HTMLInputElement).value).toBe('587')
    expect((wrapper.find('#email-username').element as HTMLInputElement).value).toBe('ops@example.com')
    expect((wrapper.find('#email-from').element as HTMLInputElement).value).toBe('ops@example.com')
    expect((wrapper.find('#email-use-tls').element as HTMLInputElement).checked).toBe(true)
    expect((wrapper.find('#email-password').element as HTMLInputElement).value).toBe('')
  })

  it('submits the mutable fields, keeps the secret blank and preserves enabled', async () => {
    const updated = {
      id: 'ops-email',
      type: 'email',
      enabled: false,
      config_checksum: 'new-checksum'
    }
    vi.mocked(updateProvider).mockResolvedValue(updated)

    const wrapper = mountDrawer()
    await wrapper.find('#email-host').setValue('smtp2.example.com')
    await submit(wrapper)

    expect(updateProvider).toHaveBeenCalledWith('ops-email', {
      id: 'ops-email',
      type: 'email',
      enabled: false,
      config: {
        host: 'smtp2.example.com',
        port: 587,
        username: 'ops@example.com',
        password: '',
        from: 'ops@example.com',
        use_tls: true,
        timeout_seconds: 10
      }
    })
    expect(wrapper.emitted('updated')?.[0]).toEqual([updated])
    expect((wrapper.find('#email-password').element as HTMLInputElement).value).toBe('')
  })

  it('closes immediately when nothing changed', async () => {
    const wrapper = mountDrawer()

    await wrapper.find('button[aria-label="Close"]').trigger('click')

    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(wrapper.text()).not.toContain('Discard unsaved changes?')
  })

  it('prompts before discarding a dirty form', async () => {
    const wrapper = mountDrawer()
    await wrapper.find('#email-host').setValue('edited.example.com')

    await wrapper.find('button[aria-label="Close"]').trigger('click')
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(wrapper.text()).toContain('Discard unsaved changes?')

    const keepEditing = wrapper.findAll('button').find((button) => button.text() === 'Keep editing')
    await keepEditing!.trigger('click')
    expect(wrapper.text()).not.toContain('Discard unsaved changes?')

    await wrapper.find('button[aria-label="Close"]').trigger('click')
    expect(wrapper.emitted('close')).toBeUndefined()

    const discard = wrapper.findAll('button').find((button) => button.text() === 'Discard changes')
    await discard!.trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('shows the admin-key message on 403 without emitting an update', async () => {
    vi.mocked(updateProvider).mockRejectedValue(new ApiError(403, WRITE_FORBIDDEN_MESSAGE))

    const wrapper = mountDrawer()
    await wrapper.find('#email-username').setValue('other@example.com')
    await submit(wrapper)

    expect(wrapper.text()).toContain(WRITE_FORBIDDEN_MESSAGE)
    expect(wrapper.emitted('updated')).toBeUndefined()
    expect(wrapper.emitted('save-failed')).toHaveLength(1)
  })
})
