<template>
  <article class="flex flex-col gap-4 px-5 py-4 sm:flex-row sm:items-start sm:justify-between">
    <div class="min-w-0 flex-1 space-y-1.5">
      <div class="flex flex-wrap items-center gap-2">
        <h3 class="text-sm font-semibold text-slate-900 dark:text-slate-100">
          {{ provider.id }}
        </h3>
        <StatusBadge :status="provider.status" />
        <span
          v-if="isStale"
          class="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2.5 py-0.5 text-xs font-semibold text-amber-900 dark:bg-amber-500/15 dark:text-amber-200"
        >
          <svg class="h-3 w-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v4m0 4h.01M10.29 3.86L1.82 18a2 2 0 001.71 3h16.94a2 2 0 001.71-3L13.71 3.86a2 2 0 00-3.42 0z" />
          </svg>
          Stale
        </span>
      </div>

      <p class="text-xs text-slate-500 dark:text-slate-400">
        <span class="font-medium capitalize text-slate-700 dark:text-slate-300">{{ provider.type }}</span>
        <span class="mx-1.5" aria-hidden="true">·</span>
        Last updated: {{ formattedTimestamp }}
      </p>

      <p class="text-xs text-slate-500 dark:text-slate-400">
        Status checked {{ checkedAgoText }}
        <span v-if="isStale">— over 5 minutes old</span>
      </p>

      <p v-if="hasLastTest" class="text-xs text-slate-500 dark:text-slate-400">
        Last test: <span :class="testStatusClass">{{ lastTestSummary }}</span>
        <span v-if="provider.last_test_at" class="text-slate-400 dark:text-slate-500">
          ({{ formattedLastTest }})
        </span>
      </p>

      <p v-if="provider.error_message" class="text-sm text-red-600 dark:text-red-400">
        {{ provider.error_message }}
      </p>

      <div v-if="testResult" class="mt-2 rounded-md p-3" :class="testResultClass">
        <p class="text-sm font-medium">{{ testResult.message }}</p>
        <p v-if="testResult.error_details" class="mt-1 text-xs">
          {{ formatErrorMessage(testResult.error_details) }}
        </p>
      </div>
    </div>

    <div class="flex flex-shrink-0 items-center gap-2 sm:pt-0.5">
      <button
        type="button"
        :disabled="isTestLoading || isOffline"
        :title="isOffline ? 'Server unreachable — actions are disabled' : undefined"
        class="rounded-lg bg-indigo-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-indigo-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 focus:ring-offset-white disabled:cursor-not-allowed disabled:opacity-50 dark:bg-indigo-500 dark:hover:bg-indigo-400 dark:focus:ring-offset-slate-900"
        @click="handleTestClick"
      >
        <span v-if="isTestLoading" class="flex items-center gap-2">
          <svg class="h-4 w-4 animate-spin" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24">
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
          </svg>
          Testing…
        </span>
        <span v-else>Test</span>
      </button>

      <router-link
        :to="editLink"
        class="rounded-lg border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 focus:ring-offset-white dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800 dark:focus:ring-offset-slate-900"
      >
        Edit
      </router-link>
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import StatusBadge from './StatusBadge.vue'
import { testProvider, type Provider } from '../services/api'
import { isOffline } from '../services/connection'

const STATUS_STALE_MS = 5 * 60 * 1000

interface Props {
  provider: Provider
}

interface TestResult {
  result: 'success' | 'failed'
  message: string
  error_details?: string
  tested_at: string
}

const props = defineProps<Props>()

const isTestLoading = ref(false)
const testResult = ref<TestResult | null>(null)

// Re-evaluate relative timestamps on the dashboard's polling cadence even if
// the provider payload is unchanged, so a stale marker appears on time.
const now = ref(Date.now())
let clockInterval: number | null = null

onMounted(() => {
  clockInterval = window.setInterval(() => {
    now.value = Date.now()
  }, 30000)
})

onUnmounted(() => {
  if (clockInterval !== null) {
    clearInterval(clockInterval)
  }
})

const editLink = computed(() => ({
  path: '/settings',
  query: { provider: props.provider.id }
}))

const checkedAt = computed(() => {
  if (!props.provider.status_checked_at) return null
  const time = new Date(props.provider.status_checked_at).getTime()
  return Number.isNaN(time) ? null : time
})

const statusAgeMs = computed(() => {
  if (checkedAt.value === null) return null
  return Math.max(0, now.value - checkedAt.value)
})

const isStale = computed(
  () => statusAgeMs.value !== null && statusAgeMs.value > STATUS_STALE_MS
)

const checkedAgoText = computed(() => {
  if (checkedAt.value === null) return 'unknown'
  const minutes = Math.floor(statusAgeMs.value! / 60000)
  if (minutes < 1) return 'just now'
  if (minutes < 60) return `${minutes} min ago`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} hr ago`
  return new Date(checkedAt.value).toLocaleString()
})

const formattedTimestamp = computed(() => {
  try {
    return new Date(props.provider.last_updated).toLocaleString()
  } catch {
    return props.provider.last_updated
  }
})

const hasLastTest = computed(
  () => Boolean(props.provider.last_test_at || props.provider.last_test_status)
)

const lastTestSummary = computed(() => {
  const status = props.provider.last_test_status
  if (!status) return 'unknown'
  return status.charAt(0).toUpperCase() + status.slice(1)
})

const formattedLastTest = computed(() => {
  if (!props.provider.last_test_at) return ''
  const date = new Date(props.provider.last_test_at)
  if (Number.isNaN(date.getTime())) return props.provider.last_test_at

  const diffMins = Math.floor((now.value - date.getTime()) / 60000)
  if (diffMins < 1) return 'just now'
  if (diffMins < 60) return `${diffMins} minute${diffMins === 1 ? '' : 's'} ago`

  const diffHours = Math.floor(diffMins / 60)
  if (diffHours < 24) return `${diffHours} hour${diffHours === 1 ? '' : 's'} ago`

  return date.toLocaleString()
})

const testStatusClass = computed(() => {
  if (props.provider.last_test_status === 'success') {
    return 'font-medium text-green-600 dark:text-green-400'
  }
  if (props.provider.last_test_status === 'failed') {
    return 'font-medium text-red-600 dark:text-red-400'
  }
  return 'text-slate-600 dark:text-slate-400'
})

const testResultClass = computed(() => {
  if (!testResult.value) return ''
  if (testResult.value.result === 'success') {
    return 'bg-green-50 border border-green-200 text-green-800 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-200'
  }
  return 'bg-red-50 border border-red-200 text-red-800 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-200'
})

const formatErrorMessage = (error: string): string => {
  // Collapse multiline Go stack traces to the human-readable part.
  const cleanError = error.replace(/\n.*at .*/g, '')

  if (error.includes('connection refused')) {
    return 'Unable to connect to the service. Please check network connectivity and firewall settings.'
  }
  if (error.includes('timeout')) {
    return 'Request timed out. The service may be slow or unavailable.'
  }
  if (error.includes('401') || error.includes('unauthorized')) {
    return 'Authentication failed. Please verify credentials in the provider configuration.'
  }
  if (error.includes('403') || error.includes('forbidden')) {
    return 'Access denied. Please check permissions for this provider.'
  }
  if (error.includes('SMTP')) {
    const match = error.match(/smtp\.([^:]+):(\d+)/)
    if (match) {
      return `Failed to connect to SMTP server at ${match[1]}:${match[2]}. Please verify server address and port, and check firewall rules.`
    }
  }
  if (error.includes('Telegram API')) {
    if (error.includes('401')) {
      return 'Telegram bot token is invalid. Please verify the bot token in the provider configuration.'
    }
  }

  return cleanError.trim() || error
}

const handleTestClick = async () => {
  isTestLoading.value = true
  testResult.value = null

  try {
    const result = await testProvider(props.provider.id)
    testResult.value = result

    if (result.result === 'success') {
      setTimeout(() => {
        testResult.value = null
      }, 5000)
    }
  } catch (error) {
    testResult.value = {
      result: 'failed',
      message: 'Test request failed',
      error_details: error instanceof Error ? error.message : 'Unknown error occurred',
      tested_at: new Date().toISOString()
    }
  } finally {
    isTestLoading.value = false
  }
}
</script>
