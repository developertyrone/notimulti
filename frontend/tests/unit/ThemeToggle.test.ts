import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import ThemeToggle from '../../src/components/ThemeToggle.vue'
import { THEME_STORAGE_KEY, initTheme } from '../../src/services/theme'

describe('ThemeToggle', () => {
  beforeEach(() => {
    window.localStorage.clear()
    document.documentElement.classList.remove('dark')
    initTheme()
  })

  afterEach(() => {
    window.localStorage.clear()
    document.documentElement.classList.remove('dark')
    document.documentElement.style.colorScheme = ''
  })

  it('labels the action with the theme it switches to', () => {
    const wrapper = mount(ThemeToggle)

    expect(wrapper.attributes('aria-label')).toBe('Switch to light theme')
  })

  it('persists the choice and updates the document root', async () => {
    const wrapper = mount(ThemeToggle)

    await wrapper.trigger('click')

    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(document.documentElement.classList.contains('dark')).toBe(false)
    expect(wrapper.attributes('aria-label')).toBe('Switch to dark theme')
  })
})
