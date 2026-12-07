import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import DeleteProviderDialog from '../../src/components/DeleteProviderDialog.vue'

function mountDialog(props: { providerId: string; deleting?: boolean; error?: string | null } = {
  providerId: 'ops-telegram'
}) {
  return mount(DeleteProviderDialog, { props })
}

describe('DeleteProviderDialog', () => {
  it('names the provider and states the blast radius', () => {
    const wrapper = mountDialog()

    expect(wrapper.attributes('role')).toBe('dialog')
    expect(wrapper.text()).toContain('Delete provider?')
    expect(wrapper.text()).toContain('ops-telegram')
    expect(wrapper.text()).toContain('config file')
    expect(wrapper.text()).toContain('notification history')
    expect(wrapper.text()).toContain('kept')
  })

  it('emits cancel without confirming', async () => {
    const wrapper = mountDialog()

    const cancel = wrapper.findAll('button').find((button) => button.text() === 'Cancel')
    await cancel!.trigger('click')

    expect(wrapper.emitted('cancel')).toHaveLength(1)
    expect(wrapper.emitted('confirm')).toBeUndefined()
  })

  it('emits cancel on Escape', async () => {
    const wrapper = mountDialog()

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await wrapper.vm.$nextTick()

    expect(wrapper.emitted('cancel')).toHaveLength(1)
  })

  it('emits confirm from the destructive action', async () => {
    const wrapper = mountDialog()

    await wrapper.get('[data-testid="confirm-delete"]').trigger('click')

    expect(wrapper.emitted('confirm')).toHaveLength(1)
  })

  it('disables both actions and reports progress while deleting', () => {
    const wrapper = mountDialog({ providerId: 'ops-telegram', deleting: true })

    expect(wrapper.text()).toContain('Deleting…')
    for (const button of wrapper.findAll('button')) {
      expect(button.attributes('disabled')).toBeDefined()
    }
  })

  it('shows the server error when deletion fails', () => {
    const wrapper = mountDialog({ providerId: 'ops-telegram', error: 'admin key required' })

    expect(wrapper.get('[role="alert"]').text()).toContain('admin key required')
  })
})
