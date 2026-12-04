// Browser-side API key handling.
//
// The key lives in localStorage only. It is never rendered back into the DOM
// and never logged.

import { readonly, ref } from 'vue'

export const API_KEY_STORAGE_KEY = 'notimulti_api_key'

const authRequired = ref(false)
const storedKeyPresent = ref(getStoredApiKey() !== null)

/** True while the UI must ask the user for an API key. */
export const isAuthRequired = readonly(authRequired)

/** True when a key is stored, which is when signing out is meaningful. */
export const hasStoredApiKey = readonly(storedKeyPresent)

let pendingKeyPromise: Promise<string> | null = null
let resolvePendingKey: ((key: string) => void) | null = null

/**
 * Returns the stored API key, or null when none has been saved.
 */
export function getStoredApiKey(): string | null {
  return window.localStorage.getItem(API_KEY_STORAGE_KEY)
}

/**
 * Opens the key prompt and resolves when the user submits a key. Every
 * request that hit a 401 awaits the same promise, so one submission retries
 * all of them.
 */
export function requireApiKey(): Promise<string> {
  authRequired.value = true
  if (!pendingKeyPromise) {
    pendingKeyPromise = new Promise<string>((resolve) => {
      resolvePendingKey = resolve
    })
  }
  return pendingKeyPromise
}

/**
 * Persists a validated key for subsequent requests.
 */
export function storeApiKey(key: string): void {
  window.localStorage.setItem(API_KEY_STORAGE_KEY, key)
  storedKeyPresent.value = true
}

/**
 * Removes the stored key. The next gated request will raise the prompt again.
 */
export function clearApiKey(): void {
  window.localStorage.removeItem(API_KEY_STORAGE_KEY)
  storedKeyPresent.value = false
}

/**
 * Clears the key and asks for a new one.
 */
export function signOut(): void {
  clearApiKey()
  authRequired.value = true
}

/**
 * Hands a submitted key to the waiting requests and closes the prompt.
 * Persisting the key is the caller's responsibility.
 */
export function provideApiKey(key: string): void {
  authRequired.value = false
  const resolve = resolvePendingKey
  pendingKeyPromise = null
  resolvePendingKey = null
  resolve?.(key)
}
