<template>
  <div class="mx-auto max-w-7xl space-y-6 px-4 py-8">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <p class="text-xs font-semibold uppercase tracking-[0.2em] text-indigo-600 dark:text-indigo-400">
          Operations
        </p>
        <h1 class="mt-1 text-2xl font-semibold tracking-tight text-slate-900 dark:text-slate-100">
          Dashboard
        </h1>
        <p class="mt-1 max-w-2xl text-sm text-slate-600 dark:text-slate-400">
          Provider status and delivery health at a glance.
        </p>
      </div>
      <button
        type="button"
        class="inline-flex items-center gap-2 rounded-lg border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 focus:ring-offset-white dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800 dark:focus:ring-offset-slate-950"
        @click="refresh"
      >
        <svg class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9M20 20v-5h-.581m-15.357-2a8.003 8.003 0 0115.357 2" />
        </svg>
        Retry
      </button>
    </div>

    <HealthStrip
      :counts="healthCounts"
      :loading="healthLoading"
      :error="healthError"
      :partial="healthPartial"
    />

    <section
      v-if="allProvidersFailing"
      role="alert"
      aria-labelledby="all-error-heading"
      class="rounded-xl border border-red-200 bg-red-50 p-5 dark:border-red-500/30 dark:bg-red-500/10"
    >
      <div class="flex items-start gap-3">
        <svg class="mt-0.5 h-5 w-5 flex-shrink-0 text-red-600 dark:text-red-400" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v4m0 4h.01M10.29 3.86L1.82 18a2 2 0 001.71 3h16.94a2 2 0 001.71-3L13.71 3.86a2 2 0 00-3.42 0z" />
        </svg>
        <div>
          <h2 id="all-error-heading" class="text-sm font-semibold text-red-900 dark:text-red-200">
            All providers are failing
          </h2>
          <p class="mt-1 text-sm text-red-700 dark:text-red-300">
            Every enabled provider reported an error on its last status check.
          </p>
          <ul class="mt-2 space-y-1 text-sm text-red-800 dark:text-red-200">
            <li v-for="provider in failingProviders" :key="provider.id">
              <span class="font-mono font-semibold">{{ provider.id }}</span>
              <span v-if="provider.error_message">— {{ provider.error_message }}</span>
            </li>
          </ul>
        </div>
      </div>
    </section>

    <section
      aria-labelledby="providers-heading"
      class="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm dark:border-slate-800 dark:bg-slate-900"
    >
      <div class="flex flex-wrap items-baseline justify-between gap-2 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <h2 id="providers-heading" class="text-sm font-semibold text-slate-900 dark:text-slate-100">
          Providers
        </h2>
        <p v-if="!loading && !error" class="text-xs text-slate-500 dark:text-slate-400">
          {{ providerCount }} configured
        </p>
      </div>

      <div v-if="loading" class="p-8 text-center text-sm text-slate-500 dark:text-slate-400">
        <div class="mb-3 inline-block h-10 w-10 animate-spin rounded-full border-b-2 border-indigo-600"></div>
        <p>Loading providers…</p>
      </div>

      <div v-else-if="error" class="p-5">
        <div class="rounded-lg border border-red-200 bg-red-50 p-4 dark:border-red-500/30 dark:bg-red-500/10">
          <div class="flex items-center gap-3">
            <svg class="h-5 w-5 flex-shrink-0 text-red-600 dark:text-red-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 8v4m0 4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z" />
            </svg>
            <div class="flex-1">
              <h3 class="text-sm font-semibold text-red-900 dark:text-red-200">Failed to load providers</h3>
              <p class="mt-1 text-sm text-red-700 dark:text-red-300">{{ error }}</p>
            </div>
            <button
              type="button"
              class="rounded-md bg-red-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-red-700"
              @click="refresh"
            >
              Retry
            </button>
          </div>
        </div>
      </div>

      <div v-else-if="providers.length === 0" class="p-10 text-center">
        <svg class="mx-auto h-14 w-14 text-slate-400 dark:text-slate-500" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M20 13V6a2 2 0 00-2-2H6a2 2 0 00-2 2v7m16 0v5a2 2 0 01-2 2H6a2 2 0 01-2-2v-5m16 0h-2.586a1 1 0 00-.707.293l-2.414 2.414a1 1 0 01-.707.293h-3.172a1 1 0 01-.707-.293l-2.414-2.414A1 1 0 006.586 13H4" />
        </svg>
        <h3 class="mt-3 text-lg font-semibold text-slate-900 dark:text-slate-100">
          No providers configured
        </h3>
        <p class="mx-auto mt-1 max-w-md text-sm text-slate-600 dark:text-slate-400">
          Add a Telegram or email provider to start delivering notifications.
        </p>
        <router-link
          to="/settings?new=1"
          class="mt-4 inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-sm transition-colors hover:bg-indigo-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 focus:ring-offset-white dark:bg-indigo-500 dark:hover:bg-indigo-400 dark:focus:ring-offset-slate-900"
        >
          <svg class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4" />
          </svg>
          Add your first provider
        </router-link>
      </div>

      <div v-else class="divide-y divide-slate-200 dark:divide-slate-800">
        <ProviderCard
          v-for="provider in providers"
          :key="provider.id"
          :provider="provider"
        />
      </div>

      <div
        v-if="!loading && !error"
        class="border-t border-slate-200 px-5 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400"
      >
        Last refreshed: {{ lastRefreshed }}
        <span class="mx-1.5" aria-hidden="true">·</span>
        Auto-refresh every 30 seconds
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import HealthStrip from '../components/HealthStrip.vue'
import ProviderCard from '../components/ProviderCard.vue'
import { fetchProviders, getNotificationHistory, type Provider } from '../services/api'
import {
  aggregateDeliveryHealth,
  emptyDeliveryHealth,
  type DeliveryHealthCounts,
} from '../services/health'

const HEALTH_WINDOW_MS = 24 * 60 * 60 * 1000

const providers = ref<Provider[]>([])
const loading = ref(true)
const error = ref<string | null>(null)
const lastRefreshed = ref<string>('')

const healthCounts = ref<DeliveryHealthCounts>(emptyDeliveryHealth())
const healthLoading = ref(true)
const healthError = ref<string | null>(null)
const healthPartial = ref(false)

let refreshInterval: number | null = null

const providerCount = computed(() => providers.value.length)

const failingProviders = computed(() =>
  providers.value.filter((provider) => provider.status.toLowerCase() === 'error')
)

const allProvidersFailing = computed(
  () => providers.value.length > 0 && failingProviders.value.length === providers.value.length
)

async function loadProviders(): Promise<void> {
  try {
    error.value = null
    providers.value = await fetchProviders()
    lastRefreshed.value = new Date().toLocaleTimeString()
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Unknown error occurred'
  } finally {
    loading.value = false
  }
}

/**
 * The history filter is compared against SQLite's DATETIME text
 * (`YYYY-MM-DD HH:MM:SS`), not RFC 3339, so send the matching shape.
 */
function sqliteTimestamp(date: Date): string {
  return date.toISOString().slice(0, 19).replace('T', ' ')
}

async function loadHealth(): Promise<void> {
  try {
    healthError.value = null
    const since = sqliteTimestamp(new Date(Date.now() - HEALTH_WINDOW_MS))
    const response = await getNotificationHistory({ date_from: since, page_size: 100 })
    healthCounts.value = aggregateDeliveryHealth(response.notifications ?? [])
    healthPartial.value = response.pagination?.has_more === true
  } catch (err) {
    healthError.value = err instanceof Error ? err.message : 'Unknown error occurred'
  } finally {
    healthLoading.value = false
  }
}

function refresh(): void {
  void loadProviders()
  void loadHealth()
}

onMounted(() => {
  refresh()

  refreshInterval = window.setInterval(refresh, 30000)
})

onUnmounted(() => {
  if (refreshInterval !== null) {
    clearInterval(refreshInterval)
  }
})
</script>
