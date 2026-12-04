import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import App from '../../src/App.vue'
import Dashboard from '../../src/views/Dashboard.vue'
import {
  API_KEY_STORAGE_KEY,
  clearApiKey,
  isAuthRequired,
  provideApiKey,
  storeApiKey
} from '../../src/services/auth'

function makeRouter(component: unknown) {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: component as any },
      { path: '/history', component: { template: '<div>History</div>' } }
    ]
  })
}

describe('App API key flow', () => {
  beforeEach(() => {
    window.localStorage.clear()
    clearApiKey()
    global.fetch = vi.fn()
    provideApiKey('')
  })

  it('signs out by clearing the stored key and re-opening the prompt', async () => {
    storeApiKey('nm_stored_key')
    const router = makeRouter({ template: '<div>Home</div>' })

    const wrapper = mount(App, { global: { plugins: [router] } })
    await router.isReady()

    expect(wrapper.text()).toContain('Sign out')

    await wrapper.get('button').trigger('click')

    expect(window.localStorage.getItem(API_KEY_STORAGE_KEY)).toBeNull()
    expect(isAuthRequired.value).toBe(true)
    expect(wrapper.text()).toContain('API key required')
  })

  it('prompts after a 401 and loads the dashboard once a valid key is saved', async () => {
    ;(global.fetch as any).mockImplementation(async (_url: string, init?: RequestInit) => {
      const headers = (init?.headers ?? {}) as Record<string, string>
      if (headers['X-API-Key'] === 'nm_valid_key') {
        return {
          ok: true,
          status: 200,
          json: async () => ({ providers: [], count: 0 })
        }
      }
      return { ok: false, status: 401 }
    })

    const router = makeRouter(Dashboard)
    const wrapper = mount(App, { global: { plugins: [router] } })
    await router.isReady()
    await flushPromises()

    expect(wrapper.text()).toContain('API key required')
    expect(window.localStorage.getItem(API_KEY_STORAGE_KEY)).toBeNull()

    await wrapper.get('#api-key-input').setValue('nm_valid_key')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(window.localStorage.getItem(API_KEY_STORAGE_KEY)).toBe('nm_valid_key')
    expect(wrapper.text()).not.toContain('API key required')
    expect(wrapper.text()).toContain('No providers configured')

    wrapper.unmount()
  })
})
