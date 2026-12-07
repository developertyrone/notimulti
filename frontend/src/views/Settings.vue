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
          Providers are validated and written as files in
          <code class="rounded bg-slate-200 px-1.5 py-0.5 font-mono text-xs text-slate-800 dark:bg-slate-800 dark:text-slate-200">CONFIG_DIR</code>;
          the watcher applies changes without a restart.
        </p>
      </div>
      <button
        type="button"
        class="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-sm transition-colors hover:bg-indigo-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 focus:ring-offset-white dark:focus:ring-offset-slate-950"
        @click="showCreate = true"
      >
        <svg class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4" />
        </svg>
        New provider
      </button>
    </div>

    <div
      v-if="notice"
      role="status"
      class="rounded-lg border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200"
    >
      {{ notice }}
    </div>
    <div
      v-if="timeline"
      data-testid="save-timeline"
      role="status"
      aria-live="polite"
      class="rounded-lg border px-4 py-3 text-sm"
      :class="timelineClasses"
    >
      <p class="font-semibold">{{ timelineTitle }}</p>
      <p class="mt-1">{{ timelineDetail }}</p>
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
            Create a provider here or edit its JSON file directly; both paths are validated by the same loader and
            applied by the server's watcher without a restart.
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
          Use <span class="font-medium">New provider</span> to add a Telegram or email provider. Files in
          <code class="rounded bg-slate-200 px-1.5 py-0.5 font-mono text-xs text-slate-800 dark:bg-slate-800 dark:text-slate-200">CONFIG_DIR</code>
          remain the source of truth.
        </p>
      </div>

      <div v-else>
        <ul
          class="divide-y divide-slate-200 dark:divide-slate-800 sm:hidden"
          data-testid="provider-cards"
        >
          <li
            v-for="provider in providers"
            :key="provider.id"
            data-testid="provider-card"
            :aria-current="provider.id === selectedProviderId ? 'true' : undefined"
            class="p-4 transition-colors"
            :class="
              provider.id === selectedProviderId
                ? 'bg-indigo-50 ring-1 ring-inset ring-indigo-400 dark:bg-indigo-500/10 dark:ring-indigo-500/40'
                : 'hover:bg-slate-50 dark:hover:bg-slate-800/50'
            "
          >
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <p class="break-words text-sm font-semibold text-slate-900 dark:text-slate-100">
                  {{ provider.id }}
                  <span
                    v-if="provider.id === selectedProviderId"
                    class="ml-2 inline-flex items-center rounded-full bg-indigo-100 px-2 py-0.5 text-xs font-semibold text-indigo-800 dark:bg-indigo-500/20 dark:text-indigo-200"
                  >
                    Selected
                  </span>
                </p>
                <p
                  class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-600 dark:text-slate-400"
                >
                  <span class="capitalize">{{ provider.type }}</span>
                  <span aria-hidden="true">·</span>
                  <span
                    :class="
                      provider.enabled === false
                        ? 'text-slate-500 dark:text-slate-400'
                        : 'font-medium text-green-700 dark:text-emerald-400'
                    "
                  >
                    {{ provider.enabled === false ? 'Disabled' : 'Enabled' }}
                  </span>
                </p>
              </div>
              <StatusBadge :status="provider.status" class="flex-shrink-0" />
            </div>

            <dl class="mt-3 grid grid-cols-2 gap-3 text-xs">
              <div>
                <dt class="font-medium uppercase tracking-wide text-slate-500 dark:text-slate-400">
                  Last test
                </dt>
                <dd class="mt-1 break-words text-slate-600 dark:text-slate-400">
                  <span v-if="lastTestStatus(provider)" :class="lastTestClass(provider)">
                    {{ lastTestLabel(provider) }}
                  </span>
                  <p v-if="lastTestAt(provider)" class="text-slate-500 dark:text-slate-400">
                    {{ formatDate(lastTestAt(provider)) }}
                  </p>
                  <p
                    v-if="lastTestError(provider)"
                    class="mt-1 break-words text-red-600 dark:text-red-400"
                  >
                    {{ lastTestError(provider) }}
                  </p>
                  <span v-if="!lastTestStatus(provider)">Never tested</span>
                </dd>
              </div>
              <div>
                <dt class="font-medium uppercase tracking-wide text-slate-500 dark:text-slate-400">
                  Last checked
                </dt>
                <dd class="mt-1 break-words text-slate-600 dark:text-slate-400">
                  {{ formatDate(provider.last_updated) }}
                </dd>
              </div>
            </dl>

            <div class="mt-4 flex flex-wrap items-center gap-2">
              <button
                type="button"
                :disabled="isOffline || testingId !== null"
                :title="isOffline ? 'Server unreachable — actions are disabled' : undefined"
                class="rounded-lg border border-indigo-300 px-3 py-1.5 text-sm font-medium text-indigo-700 transition-colors hover:bg-indigo-50 focus:outline-none focus:ring-2 focus:ring-indigo-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-indigo-500/40 dark:text-indigo-300 dark:hover:bg-indigo-500/10"
                @click="runTest(provider)"
              >
                {{ testingId === provider.id ? 'Testing…' : 'Test' }}
              </button>
              <button
                type="button"
                :disabled="isOffline || togglingId === provider.id"
                :title="isOffline ? 'Server unreachable — writes are disabled' : undefined"
                class="rounded-lg border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
                @click="toggleProvider(provider)"
              >
                {{ provider.enabled === false ? 'Enable' : 'Disable' }}
              </button>
              <button
                type="button"
                :disabled="isOffline"
                :title="isOffline ? 'Server unreachable — writes are disabled' : undefined"
                class="rounded-lg border border-indigo-300 px-3 py-1.5 text-sm font-medium text-indigo-700 transition-colors hover:bg-indigo-50 focus:outline-none focus:ring-2 focus:ring-indigo-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-indigo-500/40 dark:text-indigo-300 dark:hover:bg-indigo-500/10"
                @click="openEditor(provider.id)"
              >
                Edit
              </button>
              <button
                type="button"
                :disabled="isOffline || deleting"
                :title="isOffline ? 'Server unreachable — writes are disabled' : undefined"
                class="rounded-lg border border-red-300 px-3 py-1.5 text-sm font-medium text-red-700 transition-colors hover:bg-red-50 focus:outline-none focus:ring-2 focus:ring-red-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-red-500/40 dark:text-red-300 dark:hover:bg-red-500/10"
                @click="requestDelete(provider)"
              >
                Delete
              </button>
            </div>
          </li>
        </ul>

        <div class="hidden overflow-x-auto sm:block" data-testid="provider-table">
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
                Enabled
              </th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                Status
              </th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                Last test
              </th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                Last checked
              </th>
              <th scope="col" class="px-6 py-3 text-right text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                Actions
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
              <td class="whitespace-nowrap px-6 py-4 text-sm">
                <span
                  :class="
                    provider.enabled === false
                      ? 'text-slate-500 dark:text-slate-400'
                      : 'font-medium text-green-700 dark:text-emerald-400'
                  "
                >
                  {{ provider.enabled === false ? 'Disabled' : 'Enabled' }}
                </span>
              </td>
              <td class="whitespace-nowrap px-6 py-4">
                <StatusBadge :status="provider.status" />
              </td>
              <td class="px-6 py-4 text-sm text-slate-500 dark:text-slate-400">
                <span v-if="lastTestStatus(provider)" :class="lastTestClass(provider)">
                  {{ lastTestLabel(provider) }}
                </span>
                <p v-if="lastTestAt(provider)" class="text-xs text-slate-500 dark:text-slate-400">
                  {{ formatDate(lastTestAt(provider)) }}
                </p>
                <p
                  v-if="lastTestError(provider)"
                  class="mt-1 max-w-xs whitespace-normal break-words text-xs text-red-600 dark:text-red-400"
                >
                  {{ lastTestError(provider) }}
                </p>
                <span v-if="!lastTestStatus(provider)">Never tested</span>
              </td>
              <td class="whitespace-nowrap px-6 py-4 text-sm text-slate-500 dark:text-slate-400">
                {{ formatDate(provider.last_updated) }}
              </td>
              <td class="whitespace-nowrap px-6 py-4 text-right text-sm">
                <div class="inline-flex items-center gap-2">
                  <button
                    type="button"
                    :disabled="isOffline || testingId !== null"
                    :title="isOffline ? 'Server unreachable — actions are disabled' : undefined"
                    class="rounded-lg border border-indigo-300 px-3 py-1.5 text-sm font-medium text-indigo-700 transition-colors hover:bg-indigo-50 focus:outline-none focus:ring-2 focus:ring-indigo-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-indigo-500/40 dark:text-indigo-300 dark:hover:bg-indigo-500/10"
                    @click="runTest(provider)"
                  >
                    {{ testingId === provider.id ? 'Testing…' : 'Test' }}
                  </button>
                  <button
                    type="button"
                    :disabled="isOffline || togglingId === provider.id"
                    :title="isOffline ? 'Server unreachable — writes are disabled' : undefined"
                    class="rounded-lg border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
                    @click="toggleProvider(provider)"
                  >
                    {{ provider.enabled === false ? 'Enable' : 'Disable' }}
                  </button>
                  <button
                    type="button"
                    :disabled="isOffline"
                    :title="isOffline ? 'Server unreachable — writes are disabled' : undefined"
                    class="rounded-lg border border-indigo-300 px-3 py-1.5 text-sm font-medium text-indigo-700 transition-colors hover:bg-indigo-50 focus:outline-none focus:ring-2 focus:ring-indigo-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-indigo-500/40 dark:text-indigo-300 dark:hover:bg-indigo-500/10"
                    @click="openEditor(provider.id)"
                  >
                    Edit
                  </button>
                  <button
                    type="button"
                    :disabled="isOffline || deleting"
                    :title="isOffline ? 'Server unreachable — writes are disabled' : undefined"
                    class="rounded-lg border border-red-300 px-3 py-1.5 text-sm font-medium text-red-700 transition-colors hover:bg-red-50 focus:outline-none focus:ring-2 focus:ring-red-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-red-500/40 dark:text-red-300 dark:hover:bg-red-500/10"
                    @click="requestDelete(provider)"
                  >
                    Delete
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
          </table>
        </div>
      </div>
    </section>

    <ProviderCreateDrawer
      v-if="showCreate"
      @close="showCreate = false"
      @saving="handleCreateSaving"
      @save-failed="timeline = null"
      @created="handleCreated"
    />
    <ProviderEditDrawer
      v-if="editingProvider"
      :provider="editingProvider"
      @close="editingProvider = null"
      @saving="handleEditSaving"
      @save-failed="timeline = null"
      @updated="handleUpdated"
    />
    <DeleteProviderDialog
      v-if="deleteTarget"
      :provider-id="deleteTarget.id"
      :deleting="deleting"
      :error="deleteError"
      @cancel="cancelDelete"
      @confirm="confirmDelete"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import DeleteProviderDialog from '../components/DeleteProviderDialog.vue'
import ProviderCreateDrawer from '../components/ProviderCreateDrawer.vue'
import ProviderEditDrawer from '../components/ProviderEditDrawer.vue'
import StatusBadge from '../components/StatusBadge.vue'
import {
  deleteProvider,
  fetchProviderDetail,
  fetchProviders,
  setProviderEnabled,
  testProvider,
  type CreatedProvider,
  type Provider,
  type ProviderDetail,
  type ProviderTestResult,
} from '../services/api'
import { isOffline } from '../services/connection'

// The save timeline follows the checksum, not the write response: pending
// until the watcher reports the new checksum, applied only then.
const APPLY_POLL_INTERVAL_MS = 1000
const APPLY_POLL_TIMEOUT_MS = 10000

type TimelineState = 'saving' | 'pending' | 'applied' | 'reload-failed'

interface SaveTimeline {
  state: TimelineState
  providerId: string
  message?: string
}

const providers = ref<Provider[]>([])
const loading = ref(true)
const error = ref<string | null>(null)
const showCreate = ref(false)
const editingProvider = ref<ProviderDetail | null>(null)
const togglingId = ref<string | null>(null)
const testingId = ref<string | null>(null)
const testResults = ref<Record<string, ProviderTestResult>>({})
const deleteTarget = ref<Provider | null>(null)
const deleting = ref(false)
const deleteError = ref<string | null>(null)
const notice = ref<string | null>(null)
const timeline = ref<SaveTimeline | null>(null)

// The dashboard's Edit action deep-links here with ?provider=<id>, so the row
// the operator came for is highlighted as soon as the table renders.
const route = useRoute()
const selectedProviderId = computed(() => {
  const value = route?.query?.provider
  return typeof value === 'string' ? value : ''
})

const timelineTitle = computed(() => {
  switch (timeline.value?.state) {
    case 'saving':
      return 'Saving…'
    case 'pending':
      return 'Pending reload'
    case 'applied':
      return 'Applied'
    case 'reload-failed':
      return 'Reload failed'
    default:
      return ''
  }
})

const timelineDetail = computed(() => {
  if (!timeline.value) return ''
  const { state, providerId, message } = timeline.value
  const name = providerId ? `Provider "${providerId}"` : 'The provider'

  switch (state) {
    case 'saving':
      return `${name} is being written to CONFIG_DIR.`
    case 'pending':
      return `${name} was saved. Waiting for the watcher to reload it…`
    case 'applied':
      return `${name} was reloaded by the watcher.`
    case 'reload-failed':
      return message
        ? `${name} could not be reloaded: ${message}`
        : `${name} could not be reloaded. The server did not confirm the change.`
  }
})

const timelineClasses = computed(() => {
  switch (timeline.value?.state) {
    case 'applied':
      return 'border-green-200 bg-green-50 text-green-800 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-200'
    case 'reload-failed':
      return 'border-red-200 bg-red-50 text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300'
    default:
      return 'border-indigo-200 bg-indigo-50 text-indigo-800 dark:border-indigo-500/30 dark:bg-indigo-500/10 dark:text-indigo-200'
  }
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

interface RowTestState {
  status: string
  at: string
  error?: string
}

/**
 * The last test shown for a row is the one just run if this page triggered it;
 * otherwise it is the result the server persisted for the provider. A failed
 * test carries the provider's actual error text, not a generic message.
 */
function lastTestState(provider: Provider): RowTestState | null {
  const live = testResults.value[provider.id]
  if (live) {
    return {
      status: live.result,
      at: live.tested_at,
      error: live.result === 'failed' ? live.error_details : undefined,
    }
  }

  if (!provider.last_test_at && !provider.last_test_status) return null

  return {
    status: provider.last_test_status ?? 'unknown',
    at: provider.last_test_at ?? '',
    error: provider.last_test_status === 'failed' ? provider.error_message : undefined,
  }
}

function lastTestStatus(provider: Provider): string {
  return lastTestState(provider)?.status ?? ''
}

function lastTestAt(provider: Provider): string {
  return lastTestState(provider)?.at ?? ''
}

function lastTestError(provider: Provider): string {
  return lastTestState(provider)?.error ?? ''
}

function lastTestLabel(provider: Provider): string {
  const status = lastTestStatus(provider)
  if (!status) return ''
  return status.charAt(0).toUpperCase() + status.slice(1)
}

function lastTestClass(provider: Provider): string {
  if (lastTestStatus(provider) === 'success') {
    return 'font-medium text-green-700 dark:text-emerald-400'
  }
  if (lastTestStatus(provider) === 'failed') {
    return 'font-medium text-red-600 dark:text-red-400'
  }
  return 'text-slate-600 dark:text-slate-400'
}

async function runTest(provider: Provider): Promise<void> {
  if (isOffline.value || testingId.value) return

  testingId.value = provider.id
  notice.value = null

  try {
    const result = await testProvider(provider.id)
    testResults.value = { ...testResults.value, [provider.id]: result }
    // Reflect the persisted result on the row immediately; the next list read
    // returns the same values from the registry cache.
    provider.last_test_at = result.tested_at
    provider.last_test_status = result.result
  } catch (err) {
    notice.value = err instanceof Error ? err.message : `Could not test provider "${provider.id}".`
  } finally {
    testingId.value = null
  }
}

function requestDelete(provider: Provider): void {
  if (isOffline.value) return

  deleteError.value = null
  deleteTarget.value = provider
}

function cancelDelete(): void {
  if (deleting.value) return
  deleteTarget.value = null
}

/**
 * Deletion is applied by the watcher observing the file removal, like every
 * other mutation. Poll until the list reflects that before claiming success.
 */
async function waitForProviderRemoval(id: string): Promise<boolean> {
  const deadline = Date.now() + APPLY_POLL_TIMEOUT_MS

  while (Date.now() < deadline) {
    try {
      const list = await fetchProviders()
      providers.value = list
      if (!list.some((provider) => provider.id === id)) {
        return true
      }
    } catch {
      // Keep polling; a transient read failure must not claim the delete failed.
    }
    await new Promise((resolve) => setTimeout(resolve, APPLY_POLL_INTERVAL_MS))
  }

  return false
}

async function confirmDelete(): Promise<void> {
  if (!deleteTarget.value || deleting.value) return

  const id = deleteTarget.value.id
  deleting.value = true
  deleteError.value = null
  notice.value = null

  try {
    await deleteProvider(id)
    deleteTarget.value = null
    delete testResults.value[id]

    const removed = await waitForProviderRemoval(id)
    notice.value = removed
      ? `Provider "${id}" deleted. Its notification history is kept.`
      : `Provider "${id}" file was deleted, but the server did not confirm the removal within 10 seconds.`
  } catch (err) {
    // The dialog stays open so the operator sees why the delete was refused.
    deleteError.value = err instanceof Error ? err.message : `Could not delete provider "${id}".`
  } finally {
    deleting.value = false
  }
}

interface ApplyOutcome {
  applied: boolean
  message?: string
}

/**
 * Poll the detail endpoint until it reports the checksum the write returned.
 * A reload error means the watcher rejected the file, so surface the server's
 * text instead of waiting out the full timeout.
 */
async function waitForApplied(result: CreatedProvider): Promise<ApplyOutcome> {
  const deadline = Date.now() + APPLY_POLL_TIMEOUT_MS

  while (Date.now() < deadline) {
    try {
      const detail = await fetchProviderDetail(result.id)
      if (detail.reload_error) {
        return { applied: false, message: detail.reload_error }
      }
      if (detail.config_checksum === result.config_checksum) {
        return { applied: true }
      }
    } catch {
      // The watcher has not registered the provider yet; keep polling.
    }
    await new Promise((resolve) => setTimeout(resolve, APPLY_POLL_INTERVAL_MS))
  }

  return {
    applied: false,
    message: 'The server did not confirm the reload within 10 seconds.'
  }
}

async function applyMutation(result: CreatedProvider): Promise<void> {
  notice.value = null
  timeline.value = { state: 'pending', providerId: result.id }

  const outcome = await waitForApplied(result)
  timeline.value = outcome.applied
    ? { state: 'applied', providerId: result.id }
    : { state: 'reload-failed', providerId: result.id, message: outcome.message }

  await loadProviders()
}

function handleCreateSaving(): void {
  timeline.value = { state: 'saving', providerId: '' }
}

function handleEditSaving(): void {
  timeline.value = editingProvider.value
    ? { state: 'saving', providerId: editingProvider.value.id }
    : null
}

async function handleCreated(created: CreatedProvider): Promise<void> {
  showCreate.value = false
  await applyMutation(created)
}

async function handleUpdated(updated: CreatedProvider): Promise<void> {
  editingProvider.value = null
  await applyMutation(updated)
}

async function openEditor(id: string): Promise<void> {
  if (isOffline.value) return

  notice.value = null
  try {
    editingProvider.value = await fetchProviderDetail(id)
  } catch (err) {
    notice.value = err instanceof Error ? err.message : `Could not load provider "${id}".`
  }
}

async function toggleProvider(provider: Provider): Promise<void> {
  if (isOffline.value || togglingId.value) return

  const nextEnabled = provider.enabled === false
  togglingId.value = provider.id
  notice.value = null
  timeline.value = { state: 'saving', providerId: provider.id }

  try {
    const result = await setProviderEnabled(provider.id, nextEnabled)
    await applyMutation(result)
  } catch (err) {
    // A 403 keeps the key modal closed: the key is valid, its authority is not.
    timeline.value = null
    notice.value = err instanceof Error ? err.message : `Could not change provider "${provider.id}".`
    await loadProviders()
  } finally {
    togglingId.value = null
  }
}

// The dashboard's empty state links here with ?new=1. Watch as well as read on
// mount so the drawer still opens when Settings is reused by the router.
watch(
  () => route?.query?.new,
  (value) => {
    if (value === '1') {
      showCreate.value = true
    }
  }
)

onMounted(() => {
  if (route?.query?.new === '1') {
    showCreate.value = true
  }
  void loadProviders()
})
</script>
