// Shared connection state.
//
// The API service flips this when a request cannot reach the server. The shell
// renders a banner and write controls read `isOffline` to disable themselves.

import { readonly, ref } from 'vue'

const offline = ref(false)
const lastError = ref<string | null>(null)

/** True while the notification server is unreachable. */
export const isOffline = readonly(offline)

/** The last network error, for display in the banner. */
export const connectionError = readonly(lastError)

/** Records that the server answered a request (any HTTP status means reachable). */
export function markOnline(): void {
  offline.value = false
  lastError.value = null
}

/** Records that a request could not reach the server. */
export function markOffline(message = 'Unable to reach the notification server.'): void {
  offline.value = true
  lastError.value = message
}
