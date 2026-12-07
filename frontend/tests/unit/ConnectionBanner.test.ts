import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ConnectionBanner from '../../src/components/ConnectionBanner.vue'
import { markOffline, markOnline } from '../../src/services/connection'
import { checkServerReachable } from '../../src/services/api'

vi.mock('../../src/services/api', () => ({
  checkServerReachable: vi.fn()
}))

describe('ConnectionBanner', () => {
  beforeEach(() => {
    markOnline()
    vi.mocked(checkServerReachable).mockReset()
  })

  afterEach(() => {
    markOnline()
  })

  it('stays hidden while the server is reachable', () => {
    const wrapper = mount(ConnectionBanner)

    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('explains that write actions are disabled while unreachable', () => {
    markOffline()

    const wrapper = mount(ConnectionBanner)

    const banner = wrapper.get('[role="alert"]')
    expect(banner.text()).toContain('Cannot reach the notification server')
    expect(banner.text()).toContain('Write actions are disabled')
    expect(banner.text()).toContain('Retry')
  })

  it('probes the health endpoint when Retry is pressed', async () => {
    markOffline()
    vi.mocked(checkServerReachable).mockResolvedValue(true)

    const wrapper = mount(ConnectionBanner)
    await wrapper.get('button').trigger('click')
    await flushPromises()

    expect(checkServerReachable).toHaveBeenCalledTimes(1)
  })
})
