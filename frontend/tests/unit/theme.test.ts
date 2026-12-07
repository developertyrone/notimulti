import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import {
  DEFAULT_THEME,
  THEME_STORAGE_KEY,
  initTheme,
  readStoredTheme,
  setTheme,
  theme,
  toggleTheme
} from '../../src/services/theme'

function resetDocumentTheme(): void {
  document.documentElement.classList.remove('dark')
  document.documentElement.style.colorScheme = ''
}

describe('theme', () => {
  beforeEach(() => {
    window.localStorage.clear()
    resetDocumentTheme()
  })

  afterEach(() => {
    window.localStorage.clear()
    resetDocumentTheme()
  })

  it('defaults to dark when no preference is stored', () => {
    expect(readStoredTheme()).toBe('dark')

    expect(initTheme()).toBe('dark')
    expect(theme.value).toBe('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(document.documentElement.style.colorScheme).toBe('dark')
  })

  it('restores a stored light preference', () => {
    window.localStorage.setItem(THEME_STORAGE_KEY, 'light')

    expect(initTheme()).toBe('light')
    expect(theme.value).toBe('light')
    expect(document.documentElement.classList.contains('dark')).toBe(false)
    expect(document.documentElement.style.colorScheme).toBe('light')
  })

  it('ignores invalid stored values', () => {
    window.localStorage.setItem(THEME_STORAGE_KEY, 'purple')

    expect(readStoredTheme()).toBe(DEFAULT_THEME)
  })

  it('persists and applies a toggle', () => {
    initTheme()

    expect(toggleTheme()).toBe('light')
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(document.documentElement.classList.contains('dark')).toBe(false)

    setTheme('dark')
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
  })

  it('applies the stored theme in index.html before the app mounts', () => {
    const html = readFileSync(resolve(process.cwd(), 'index.html'), 'utf8')
    const head = html.slice(0, html.indexOf('</head>'))

    // The inline script must read the persisted key and set the root class in
    // <head>, before the module that mounts the app is fetched.
    expect(head).toContain(`window.localStorage.getItem('${THEME_STORAGE_KEY}')`)
    expect(head).toContain("root.classList.toggle('dark'")
    expect(head).toContain('html:not(.dark)')
  })
})
