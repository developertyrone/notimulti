<template>
  <div class="mx-auto max-w-7xl space-y-6 px-4 py-8">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <p class="text-xs font-semibold uppercase tracking-[0.2em] text-indigo-600 dark:text-indigo-400">
          Configuration
        </p>
        <h1 class="mt-1 text-2xl font-semibold tracking-tight text-slate-900 dark:text-slate-100">
          Settings
        </h1>
        <p class="mt-1 max-w-2xl text-sm text-slate-600 dark:text-slate-400">
          Provider configuration is managed by files in
          <code class="rounded bg-slate-200 px-1.5 py-0.5 font-mono text-xs text-slate-800 dark:bg-slate-800 dark:text-slate-200">CONFIG_DIR</code>.
          The console is read-only in this release.
        </p>
      </div>
      <button
        type="button"
        disabled
        title="Provider editing from the console is not available yet"
        class="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-sm transition-colors hover:bg-indigo-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 focus:ring-offset-white disabled:cursor-not-allowed disabled:opacity-50 dark:focus:ring-offset-slate-950"
      >
        <svg class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4" />
        </svg>
        New provider
      </button>
    </div>

    <section
      class="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm dark:border-slate-800 dark:bg-slate-900"
    >
      <div class="flex items-start gap-3 border-b border-slate-200 p-5 dark:border-slate-800">
        <div
          class="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-full bg-indigo-50 text-indigo-600 dark:bg-indigo-500/10 dark:text-indigo-400"
        >
          <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              stroke-width="2"
              d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z"
            />
          </svg>
        </div>
        <div>
          <h2 class="text-sm font-semibold text-slate-900 dark:text-slate-100">Managed by files</h2>
          <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
            Edit provider JSON files directly; the server's watcher applies changes without a restart.
            Creating and editing providers from this page arrives with the admin write API.
          </p>
        </div>
      </div>

      <div v-if="loading" class="p-8 text-center text-sm text-slate-500 dark:text-slate-400">
        Loading providers…
      </div>

      <div v-else-if="error" class="p-5">
        <div
          class="rounded-lg border border-red-200 bg-red-50 p-4 text-sm text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
        >
          <p class="font-medium text-red-900 dark:text-red-200">Failed to load providers</p>
          <p class="mt-1">{{ error }}</p>
          <button
            type="button"
            class="mt-3 rounded-md bg-red-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-red-700"
            @click="loadProviders"
          >
            Retry
          </button>
        </div>
      </div>

      <div v-else-if="providers.length === 0" class="p-8 text-center">
        <p class="text-sm font-medium text-slate-900 dark:text-slate-100">No providers configured</p>
        <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
          Add provider JSON files to
          <code class="rounded bg-slate-200 px-1.5 py-0.5 font-mono text-xs text-slate-800 dark:bg-slate-800 dark:text-slate-200">CONFIG_DIR</code>
          to get started.
        </p>
      </div>

      <div v-else class="overflow-x-auto">
        <table class="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
          <thead class="bg-slate-50 dark:bg-slate-950/50">
            <tr>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                Provider
              </th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                Type
              </th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                Status
              </th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                Last checked
              </th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-200 dark:divide-slate-800">
            <tr
              v-for="provider in providers"
              :key="provider.id"
              :aria-current="provider.id === selectedProviderId ? 'true' : undefined"
              class="transition-colors"
              :class="
                provider.id === selectedProviderId
                  ? 'bg-indigo-50 ring-1 ring-inset ring-indigo-400 dark:bg-indigo-500/10 dark:ring-indigo-500/40'
                  : 'hover:bg-slate-50 dark:hover:bg-slate-800/50'
              "
            >
              <td class="whitespace-nowrap px-6 py-4 text-sm font-medium text-slate-900 dark:text-slate-100">
                {{ provider.id }}
                <span
                  v-if="provider.id === selectedProviderId"
                  class="ml-2 inline-flex items-center rounded-full bg-indigo-100 px-2 py-0.5 text-xs font-semibold text-indigo-800 dark:bg-indigo-500/20 dark:text-indigo-200"
                >
                  Selected
                </span>
              </td>
              <td class="whitespace-nowrap px-6 py-4 text-sm capitalize text-slate-600 dark:text-slate-400">
                {{ provider.type }}
              </td>
              <td class="whitespace-nowrap px-6 py-4">
                <StatusBadge :status="provider.status" />
              </td>
              <td class="whitespace-nowrap px-6 py-4 text-sm text-slate-500 dark:text-slate-400">
                {{ formatDate(provider.last_updated) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import StatusBadge from '../components/StatusBadge.vue'
import { fetchProviders, type Provider } from '../services/api'

const providers = ref<Provider[]>([])
const loading = ref(true)
const error = ref<string | null>(null)

// The dashboard's Edit action deep-links here with ?provider=<id>, so the row
// the operator came for is highlighted as soon as the table renders.
const route = useRoute()
const selectedProviderId = computed(() => {
  const value = route?.query?.provider
  return typeof value === 'string' ? value : ''
})

async function loadProviders(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    providers.value = await fetchProviders()
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Unknown error occurred'
  } finally {
    loading.value = false
  }
}

function formatDate(value: string): string {
  if (!value) return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}

onMounted(loadProviders)
</script>
