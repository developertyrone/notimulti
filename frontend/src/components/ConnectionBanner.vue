<template>
  <div
    v-if="isOffline"
    role="alert"
    aria-live="assertive"
    class="border-b border-amber-300 bg-amber-100 text-amber-950 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200"
  >
    <div class="mx-auto flex max-w-7xl flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5 text-sm">
      <svg class="h-5 w-5 flex-shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
        <path
          stroke-linecap="round"
          stroke-linejoin="round"
          stroke-width="2"
          d="M12 8v4m0 4h.01M5.07 19h13.86a2 2 0 001.74-2.99l-6.93-12a2 2 0 00-3.48 0l-6.93 12A2 2 0 005.07 19z"
        />
      </svg>
      <p class="flex-1">
        <span class="font-semibold">Cannot reach the notification server.</span>
        <span class="ml-1">Write actions are disabled until the connection is restored.</span>
      </p>
      <button
        type="button"
        :disabled="checking"
        class="rounded-lg border border-amber-400/70 px-3 py-1 text-xs font-semibold text-amber-950 transition-colors hover:bg-amber-200/60 focus:outline-none focus:ring-2 focus:ring-amber-500 disabled:cursor-not-allowed disabled:opacity-60 dark:border-amber-400/40 dark:text-amber-100 dark:hover:bg-amber-400/10"
        @click="retry"
      >
        {{ checking ? 'Checking…' : 'Retry' }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { isOffline } from '../services/connection'
import { checkServerReachable } from '../services/api'

const checking = ref(false)

async function retry(): Promise<void> {
  if (checking.value) return
  checking.value = true
  try {
    await checkServerReachable()
  } finally {
    checking.value = false
  }
}
</script>
