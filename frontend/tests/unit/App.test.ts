import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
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
import { markOffline, markOnline } from '../../src/services/connection'
import { THEME_STORAGE_KEY, initTheme } from '../../src/services/theme'

function makeRouter(component: unknown) {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: component as any },
      { path: '/history', component: { template: '<div>History</div>' } },
      { path: '/settings', component: { template: '<div>Settings</div>' } }
    ]
  })
}

function buttonWithText(wrapper: VueWrapper, text: string) {
  return wrapper.findAll('button').find((button) => button.text() === text)
}

describe('App shell', () => {
  beforeEach(() => {
    window.localStorage.clear()
    clearApiKey()
    markOnline()
    initTheme()
    global.fetch = vi.fn()
    provideApiKey('')
  })

  afterEach(() => {
    markOnline()
    window.localStorage.clear()
    document.documentElement.classList.remove('dark')
    document.documentElement.style.colorScheme = ''
  })

  it('renders navigation for all three routes', async () => {
    const router = makeRouter({ template: '<div>Home</div>' })
    const wrapper = mount(App, { global: { plugins: [router] } })
    await router.isReady()

    const hrefs = wrapper.findAll('nav a').map((link) => link.attributes('href'))
    expect(hrefs).toEqual(['/', '/history', '/settings'])
    expect(wrapper.text()).toContain('Dashboard')
    expect(wrapper.text()).toContain('History')
    expect(wrapper.text()).toContain('Settings')
  })

  it('toggles the theme from the header and persists it', async () => {
    const router = makeRouter({ template: '<div>Home</div>' })
    const wrapper = mount(App, { global: { plugins: [router] } })
    await router.isReady()

    expect(document.documentElement.classList.contains('dark')).toBe(true)

    await wrapper.get('[data-testid="theme-toggle"]').trigger('click')

    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('shows the connection banner while the server is unreachable', async () => {
    markOffline('fetch failed')
    const router = makeRouter({ template: '<div>Home</div>' })
    const wrapper = mount(App, { global: { plugins: [router] } })
    await router.isReady()

    expect(wrapper.get('[role="alert"]').text()).toContain('Cannot reach the notification server')

    markOnline()
    await wrapper.vm.$nextTick()

    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('signs out by clearing the stored key and re-opening the prompt', async () => {
    storeApiKey('nm_stored_key')
    const router = makeRouter({ template: '<div>Home</div>' })

    const wrapper = mount(App, { global: { plugins: [router] } })
    await router.isReady()

    expect(wrapper.text()).toContain('Sign out')

    await buttonWithText(wrapper, 'Sign out')!.trigger('click')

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
