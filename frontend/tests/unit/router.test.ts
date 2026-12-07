import { describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { routes } from '../../src/router'

async function routerAt(path: string) {
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  await router.isReady()
  return router
}

describe('router', () => {
  it.each([
    ['/', 'dashboard'],
    ['/history', 'history'],
    ['/settings', 'settings']
  ])('resolves the shell route %s as %s', async (path, name) => {
    const router = await routerAt(path)

    expect(router.currentRoute.value.name).toBe(name)
    expect(router.currentRoute.value.path).toBe(path)
  })

  it('deep-links to a route served by the SPA fallback', async () => {
    // The embedded server returns index.html for any non-API path, so the
    // client router must resolve the URL on its own.
    const router = await routerAt('/settings')

    expect(router.currentRoute.value.name).toBe('settings')
  })

  it('redirects unknown paths to the dashboard', async () => {
    const router = await routerAt('/does-not-exist')

    expect(router.currentRoute.value.name).toBe('dashboard')
    expect(router.currentRoute.value.path).toBe('/')
  })
})
