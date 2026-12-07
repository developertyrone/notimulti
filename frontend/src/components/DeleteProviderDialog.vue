<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center p-4"
    role="dialog"
    aria-modal="true"
    aria-labelledby="delete-provider-title"
    aria-describedby="delete-provider-description"
  >
    <div
      data-testid="delete-dialog-backdrop"
      class="fixed inset-0 bg-slate-900/60"
      aria-hidden="true"
      @click="requestCancel"
    ></div>

    <div
      class="relative w-full max-w-md rounded-xl border border-slate-200 bg-white p-6 shadow-xl dark:border-slate-800 dark:bg-slate-900"
    >
      <div class="flex items-start gap-3">
        <div
          class="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-full bg-red-50 text-red-600 dark:bg-red-500/10 dark:text-red-400"
        >
          <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              stroke-width="2"
              d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"
            />
          </svg>
        </div>

        <div>
          <h2 id="delete-provider-title" class="text-lg font-semibold text-slate-900 dark:text-slate-100">
            Delete provider?
          </h2>
          <p id="delete-provider-description" class="mt-2 text-sm text-slate-600 dark:text-slate-400">
            Delete <span class="font-mono font-semibold text-slate-900 dark:text-slate-100">{{ providerId }}</span>?
            This removes it from the provider list and deletes its config file. Its notification history is kept as
            an audit trail.
          </p>
        </div>
      </div>

      <p
        v-if="error"
        role="alert"
        class="mt-4 rounded-lg border border-red-200 bg-red-50 p-3 text-sm text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
      >
        {{ error }}
      </p>

      <div class="mt-6 flex flex-wrap justify-end gap-3">
        <button
          type="button"
          :disabled="deleting"
          class="rounded-lg border border-slate-300 px-4 py-2 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
          @click="requestCancel"
        >
          Cancel
        </button>
        <button
          type="button"
          data-testid="confirm-delete"
          :disabled="deleting"
          class="rounded-lg bg-red-600 px-4 py-2 text-sm font-semibold text-white shadow-sm transition-colors hover:bg-red-700 focus:outline-none focus:ring-2 focus:ring-red-500 focus:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-60 dark:focus:ring-offset-slate-900"
          @click="emit('confirm')"
        >
          {{ deleting ? 'Deleting…' : 'Delete provider' }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'

const props = defineProps<{
  providerId: string
  deleting?: boolean
  error?: string | null
}>()

const emit = defineEmits<{
  (event: 'cancel'): void
  (event: 'confirm'): void
}>()

function requestCancel(): void {
  if (props.deleting) return
  emit('cancel')
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    requestCancel()
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>
