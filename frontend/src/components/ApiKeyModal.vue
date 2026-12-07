<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/60 px-4 py-6"
    role="dialog"
    aria-modal="true"
    aria-labelledby="api-key-modal-title"
  >
    <div class="w-full max-w-md rounded-2xl bg-white p-6 shadow-xl dark:bg-slate-900 dark:ring-1 dark:ring-slate-800">
      <div class="flex items-start gap-3">
        <div class="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-full bg-indigo-50 text-indigo-600 dark:bg-indigo-500/10 dark:text-indigo-400">
          <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              stroke-width="2"
              d="M15 7a4 4 0 11-8 0 4 4 0 018 0zm-3.5 3.5L4 18v2h2l1-1v-2h2v-2h2l1.5-1.5"
            />
          </svg>
        </div>
        <div>
          <h2 id="api-key-modal-title" class="text-lg font-semibold text-slate-900 dark:text-slate-100">API key required</h2>
          <p class="mt-1 text-sm text-gray-600 dark:text-slate-400">Enter an API key to access the notification server.</p>
        </div>
      </div>

      <form class="mt-5 space-y-4" @submit.prevent="save">
        <div>
          <label for="api-key-input" class="block text-sm font-medium text-gray-700 dark:text-slate-300">API key</label>
          <input
            id="api-key-input"
            ref="inputRef"
            v-model="candidate"
            type="password"
            name="api-key"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            class="mt-1 block w-full rounded-lg border border-gray-300 px-3 py-2 text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40 sm:text-sm"
          />
          <p v-if="error" role="alert" class="mt-2 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
        </div>

        <div class="flex justify-end">
          <button
            type="submit"
            :disabled="saving"
            class="inline-flex items-center rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow hover:bg-indigo-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-60"
          >
            {{ saving ? 'Verifying…' : 'Save' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { provideApiKey, storeApiKey } from '../services/auth'
import { validateApiKey } from '../services/api'
import { isOffline } from '../services/connection'

const candidate = ref('')
const error = ref<string | null>(null)
const saving = ref(false)
const inputRef = ref<HTMLInputElement | null>(null)

onMounted(() => {
  inputRef.value?.focus()
})

async function save() {
  if (saving.value) return

  const key = candidate.value.trim()
  if (!key) {
    error.value = 'Enter an API key.'
    return
  }

  saving.value = true
  error.value = null

  try {
    const isValid = await validateApiKey(key)
    candidate.value = ''

    if (!isValid) {
      error.value = isOffline.value
        ? 'Cannot reach the server. Check the connection and try again.'
        : 'Invalid API key. Check the key and try again.'
      return
    }

    storeApiKey(key)
    provideApiKey(key)
  } catch {
    candidate.value = ''
    error.value = 'Could not verify the API key. Try again.'
  } finally {
    saving.value = false
  }
}
</script>
