<template>
  <div
    v-if="isOpen && notification"
    class="fixed inset-0 z-50"
    role="dialog"
    aria-modal="true"
    aria-labelledby="notification-detail-title"
  >
    <!-- Backdrop -->
    <div
      data-testid="detail-overlay"
      class="absolute inset-0 bg-slate-900/60 transition-opacity dark:bg-slate-950/80"
      aria-hidden="true"
      @click="close"
    ></div>

    <!-- Drawer -->
    <div
      class="absolute inset-y-0 right-0 flex w-full max-w-xl flex-col bg-white shadow-xl dark:bg-slate-900 dark:ring-1 dark:ring-slate-800"
    >
      <header class="flex items-start justify-between gap-4 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <div>
          <h2 id="notification-detail-title" class="text-lg font-semibold text-slate-900 dark:text-slate-100">
            Notification Details
          </h2>
          <div class="mt-2 flex flex-wrap items-center gap-2">
            <StatusBadge :status="notification.status" />
            <span
              v-if="notification.is_test"
              class="inline-flex items-center rounded-full bg-blue-100 px-2.5 py-0.5 text-xs font-semibold text-blue-800 dark:bg-blue-500/15 dark:text-blue-300"
            >
              TEST NOTIFICATION
            </span>
          </div>
        </div>
        <button
          type="button"
          aria-label="Close details"
          class="rounded-md p-1 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-600 focus:outline-none focus:ring-2 focus:ring-indigo-500 dark:text-slate-500 dark:hover:bg-slate-800 dark:hover:text-slate-300"
          @click="close"
        >
          <svg class="h-6 w-6" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12" />
          </svg>
        </button>
      </header>

      <div class="flex-1 overflow-y-auto px-5 py-4">
        <dl class="grid grid-cols-1 gap-x-4 gap-y-5 sm:grid-cols-2">
          <div class="sm:col-span-1">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Notification ID</dt>
            <dd class="mt-1 text-sm font-mono text-slate-900 dark:text-slate-100">{{ notification.id }}</dd>
          </div>

          <div class="sm:col-span-1">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Provider</dt>
            <dd class="mt-1 text-sm text-slate-900 dark:text-slate-100">
              {{ notification.provider_id }}
              <span class="capitalize text-slate-500 dark:text-slate-400">({{ notification.provider_type }})</span>
            </dd>
          </div>

          <div class="sm:col-span-1">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Recipient</dt>
            <dd class="mt-1 text-sm font-mono text-slate-900 dark:text-slate-100">{{ notification.recipient }}</dd>
          </div>

          <div class="sm:col-span-1">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Priority</dt>
            <dd class="mt-1 text-sm capitalize text-slate-900 dark:text-slate-100">{{ notification.priority }}</dd>
          </div>

          <div class="sm:col-span-1">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Attempts</dt>
            <dd class="mt-1 text-sm text-slate-900 dark:text-slate-100">{{ notification.attempts }}</dd>
          </div>

          <div class="sm:col-span-1">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Created At</dt>
            <dd class="mt-1 text-sm text-slate-900 dark:text-slate-100">{{ formatDate(notification.created_at) }}</dd>
          </div>

          <div class="sm:col-span-1">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Delivered At</dt>
            <dd data-testid="delivered-at" class="mt-1 text-sm text-slate-900 dark:text-slate-100">
              {{ deliveredText }}
            </dd>
          </div>

          <div v-if="notification.subject" class="sm:col-span-2">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Subject</dt>
            <dd class="mt-1 text-sm text-slate-900 dark:text-slate-100">{{ notification.subject }}</dd>
          </div>

          <div class="sm:col-span-2">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Message</dt>
            <dd class="mt-1 whitespace-pre-wrap rounded-lg border border-slate-200 bg-slate-50 p-3 text-sm text-slate-900 dark:border-slate-800 dark:bg-slate-950 dark:text-slate-100">
              {{ notification.message }}
            </dd>
          </div>

          <div class="sm:col-span-2">
            <dt
              class="text-sm font-medium"
              :class="hasError ? 'text-red-600 dark:text-red-400' : 'text-slate-500 dark:text-slate-400'"
            >
              Error
            </dt>
            <dd
              data-testid="error"
              class="mt-1 whitespace-pre-wrap rounded-lg border p-3 font-mono text-xs"
              :class="
                hasError
                  ? 'border-red-200 bg-red-50 text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300'
                  : 'border-slate-200 bg-slate-50 text-slate-600 dark:border-slate-800 dark:bg-slate-950 dark:text-slate-400'
              "
            >
              {{ errorText }}
            </dd>
          </div>

          <div class="sm:col-span-2">
            <dt class="text-sm font-medium text-slate-500 dark:text-slate-400">Metadata</dt>
            <dd
              data-testid="metadata"
              class="mt-1 rounded-lg border border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-950"
            >
              <pre class="whitespace-pre-wrap text-xs font-mono text-slate-800 dark:text-slate-200">{{ metadataText }}</pre>
            </dd>
          </div>
        </dl>
      </div>

      <footer class="border-t border-slate-200 px-5 py-3 dark:border-slate-800">
        <button
          type="button"
          class="w-full rounded-lg border border-slate-300 px-4 py-2 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-50 focus:outline-none focus:ring-2 focus:ring-indigo-500 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
          @click="close"
        >
          Close
        </button>
      </footer>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import StatusBadge from './StatusBadge.vue'
import type { NotificationLogEntry } from '../services/api'

interface Props {
  notification: NotificationLogEntry | null
  isOpen: boolean
}

const props = defineProps<Props>()

const emit = defineEmits<{
  (event: 'close'): void
}>()

const metadataText = computed(() => {
  const metadata = props.notification?.metadata

  if (metadata === null || metadata === undefined || metadata === '') return 'none'

  if (typeof metadata === 'string') {
    try {
      const parsed = JSON.parse(metadata)
      if (parsed === null || typeof parsed !== 'object' || Object.keys(parsed).length === 0) {
        return 'none'
      }
      return JSON.stringify(parsed, null, 2)
    } catch {
      // Metadata is stored as JSON text but render anything legibly.
      return metadata
    }
  }

  if (typeof metadata === 'object' && Object.keys(metadata).length === 0) return 'none'
  return JSON.stringify(metadata, null, 2)
})

const hasError = computed(() => Boolean(props.notification?.error_message))
const errorText = computed(() => props.notification?.error_message || 'none')

const deliveredText = computed(() => {
  const deliveredAt = props.notification?.delivered_at
  return deliveredAt ? formatDate(deliveredAt) : 'not delivered'
})

function formatDate(value: string): string {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}

function close(): void {
  emit('close')
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && props.isOpen) {
    close()
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>
