// Dark-first theme handling.
//
// The stored choice is also applied by an inline script in index.html so the
// correct theme is on <html> before the first paint. `initTheme` keeps this
// module's reactive state in sync with that script; it runs before the app is
// mounted in main.js.

import { readonly, ref } from 'vue'

export type Theme = 'dark' | 'light'

export const THEME_STORAGE_KEY = 'notimulti_theme'
export const DEFAULT_THEME: Theme = 'dark'

const activeTheme = ref<Theme>(DEFAULT_THEME)

/** The current theme, safe to read from components. */
export const theme = readonly(activeTheme)

/** Reads the persisted preference, defaulting to dark. */
export function readStoredTheme(): Theme {
  try {
    return window.localStorage.getItem(THEME_STORAGE_KEY) === 'light' ? 'light' : DEFAULT_THEME
  } catch {
    return DEFAULT_THEME
  }
}

/** Applies a theme to the document root. */
export function applyTheme(value: Theme): void {
  const root = document.documentElement
  root.classList.toggle('dark', value === 'dark')
  root.style.colorScheme = value
}

/**
 * Synchronises the reactive theme with the inline bootstrap script and the
 * stored preference. Call once before mounting the app.
 */
export function initTheme(): Theme {
  const value = readStoredTheme()
  activeTheme.value = value
  applyTheme(value)
  return value
}

/** Persists and applies a theme choice. */
export function setTheme(value: Theme): void {
  activeTheme.value = value
  applyTheme(value)

  try {
    window.localStorage.setItem(THEME_STORAGE_KEY, value)
  } catch {
    // Storage can be unavailable (private mode); the theme still applies for
    // this page view.
  }
}

/** Flips between dark and light, returning the new theme. */
export function toggleTheme(): Theme {
  const next: Theme = activeTheme.value === 'dark' ? 'light' : 'dark'
  setTheme(next)
  return next
}
