<template>
  <div class="notification-history space-y-4">
    <!-- Filters -->
    <section
      class="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm dark:border-slate-800 dark:bg-slate-900"
      aria-labelledby="history-filters-heading"
    >
      <div
        class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 px-5 py-4 dark:border-slate-800"
      >
        <h2 id="history-filters-heading" class="text-sm font-semibold text-slate-900 dark:text-slate-100">
          Filters
        </h2>
        <button
          type="button"
          class="rounded-md border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 focus:ring-offset-white dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800 dark:focus:ring-offset-slate-900"
          @click="clearFilters"
        >
          Clear filters
        </button>
      </div>

      <div class="grid grid-cols-1 gap-4 p-5 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
        <div>
          <label for="provider-filter" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
            Provider
          </label>
          <select
            id="provider-filter"
            :value="filters.provider_id"
            class="mt-1 block w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
            @change="onSelectChange('provider_id', $event)"
          >
            <option value="">All providers</option>
            <option v-for="provider in providers" :key="provider.id" :value="provider.id">
              {{ provider.id }} ({{ provider.type }})
            </option>
          </select>
        </div>

        <div>
          <label for="type-filter" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
            Type
          </label>
          <select
            id="type-filter"
            :value="filters.provider_type"
            class="mt-1 block w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
            @change="onSelectChange('provider_type', $event)"
          >
            <option value="">All types</option>
            <option value="telegram">Telegram</option>
            <option value="email">Email</option>
          </select>
        </div>

        <div>
          <label for="status-filter" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
            Status
          </label>
          <select
            id="status-filter"
            :value="filters.status"
            class="mt-1 block w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
            @change="onSelectChange('status', $event)"
          >
            <option value="">All statuses</option>
            <option value="pending">Pending</option>
            <option value="sent">Sent</option>
            <option value="failed">Failed</option>
            <option value="retrying">Retrying</option>
          </select>
        </div>

        <div>
          <label for="date-from" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
            From date
          </label>
          <input
            id="date-from"
            type="datetime-local"
            :value="filters.date_from"
            class="mt-1 block w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
            @change="onDateChange('date_from', $event)"
          />
        </div>

        <div>
          <label for="date-to" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
            To date
          </label>
          <input
            id="date-to"
            type="datetime-local"
            :value="filters.date_to"
            class="mt-1 block w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
            @change="onDateChange('date_to', $event)"
          />
        </div>

        <div class="flex items-end pb-2">
          <label class="flex items-center gap-2 text-sm text-slate-700 dark:text-slate-300">
            <input
              id="include-tests"
              type="checkbox"
              :checked="filters.include_tests"
              class="h-4 w-4 rounded border-slate-300 text-indigo-600 focus:ring-indigo-500 dark:border-slate-600 dark:bg-slate-900 dark:ring-offset-slate-900"
              @change="onIncludeTestsChange"
            />
            Include test notifications
          </label>
        </div>
      </div>
    </section>

    <!-- Loading State -->
    <div
      v-if="loading"
      class="rounded-xl border border-slate-200 bg-white p-8 shadow-sm dark:border-slate-800 dark:bg-slate-900"
    >
      <div class="flex items-center justify-center text-sm text-slate-500 dark:text-slate-400">
        <div class="mr-3 h-8 w-8 animate-spin rounded-full border-b-2 border-indigo-600"></div>
        Loading notifications…
      </div>
    </div>

    <!-- Error State -->
    <div
      v-else-if="error"
      class="rounded-xl border border-red-200 bg-red-50 p-5 dark:border-red-500/30 dark:bg-red-500/10"
      role="alert"
    >
      <div class="flex flex-wrap items-center gap-3">
        <svg class="h-5 w-5 flex-shrink-0 text-red-600 dark:text-red-400" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path fill-rule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zM8.707 7.293a1 1 0 00-1.414 1.414L8.586 10l-1.293 1.293a1 1 0 101.414 1.414L10 11.414l1.293 1.293a1 1 0 001.414-1.414L11.414 10l1.293-1.293a1 1 0 00-1.414-1.414L10 8.586 8.707 7.293z" clip-rule="evenodd" />
        </svg>
        <div class="flex-1">
          <h3 class="text-sm font-semibold text-red-900 dark:text-red-200">Failed to load notifications</h3>
          <p class="mt-1 text-sm text-red-700 dark:text-red-300">{{ error }}</p>
        </div>
        <button
          type="button"
          class="rounded-md bg-red-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-red-700"
          @click="loadHistory"
        >
          Retry
        </button>
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-else-if="notifications.length === 0"
      class="rounded-xl border border-slate-200 bg-white p-10 text-center shadow-sm dark:border-slate-800 dark:bg-slate-900"
    >
      <svg class="mx-auto h-12 w-12 text-slate-400 dark:text-slate-500" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
        <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M20 13V6a2 2 0 00-2-2H6a2 2 0 00-2 2v7m16 0v5a2 2 0 01-2 2H6a2 2 0 01-2-2v-5m16 0h-2.586a1 1 0 00-.707.293l-2.414 2.414a1 1 0 01-.707.293h-3.172a1 1 0 01-.707-.293l-2.414-2.414A1 1 0 006.586 13H4" />
      </svg>
      <h3 class="mt-3 text-lg font-semibold text-slate-900 dark:text-slate-100">No notifications found</h3>
      <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
        Try adjusting your filters or send some notifications first.
      </p>
    </div>

    <!-- Notifications Table -->
    <div
      v-else
      class="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm dark:border-slate-800 dark:bg-slate-900"
    >
      <ul
        class="divide-y divide-slate-200 dark:divide-slate-800 sm:hidden"
        data-testid="notification-cards"
      >
        <li v-for="notification in notifications" :key="notification.id">
          <button
            type="button"
            data-testid="notification-card"
            class="block w-full px-4 py-4 text-left transition-colors hover:bg-slate-50 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-500 dark:hover:bg-slate-800/50"
            @click="showDetail(notification)"
          >
            <span class="flex items-start justify-between gap-3">
              <span class="min-w-0">
                <span class="block break-words text-sm font-medium text-slate-900 dark:text-slate-100">
                  {{ notification.provider_id }}
                  <span
                    v-if="notification.is_test"
                    class="ml-2 inline-flex items-center rounded-full bg-blue-100 px-2 py-0.5 text-xs font-semibold text-blue-800 dark:bg-blue-500/15 dark:text-blue-300"
                  >
                    TEST
                  </span>
                </span>
                <span class="mt-0.5 block text-xs capitalize text-slate-500 dark:text-slate-400">
                  {{ notification.provider_type }}
                </span>
              </span>
              <StatusBadge :status="notification.status" class="flex-shrink-0" />
            </span>
            <span class="mt-2 block break-words text-sm text-slate-700 dark:text-slate-300">
              {{ notification.subject || truncate(notification.message, 80) }}
            </span>
            <time
              class="mt-1 block text-xs text-slate-500 dark:text-slate-400"
              :datetime="notification.created_at"
              :title="formatDate(notification.created_at)"
            >
              {{ formatRelativeTime(notification.created_at) }}
            </time>
          </button>
        </li>
      </ul>

      <div class="hidden overflow-x-auto sm:block" data-testid="notification-table">
        <table class="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
          <thead class="bg-slate-50 dark:bg-slate-950/50">
            <tr>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">Provider</th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">Type</th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">Recipient</th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">Message</th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">Status</th>
              <th scope="col" class="px-6 py-3 text-left text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">Created</th>
              <th scope="col" class="px-6 py-3 text-right text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-200 dark:divide-slate-800">
            <tr
              v-for="notification in notifications"
              :key="notification.id"
              class="cursor-pointer transition-colors hover:bg-slate-50 dark:hover:bg-slate-800/50"
              @click="showDetail(notification)"
            >
              <td class="whitespace-nowrap px-6 py-4 text-sm font-medium text-slate-900 dark:text-slate-100">
                {{ notification.provider_id }}
                <span
                  v-if="notification.is_test"
                  class="ml-2 inline-flex items-center rounded-full bg-blue-100 px-2 py-0.5 text-xs font-semibold text-blue-800 dark:bg-blue-500/15 dark:text-blue-300"
                >
                  TEST
                </span>
              </td>
              <td class="whitespace-nowrap px-6 py-4 text-sm capitalize text-slate-600 dark:text-slate-400">
                {{ notification.provider_type }}
              </td>
              <td class="whitespace-nowrap px-6 py-4 text-sm text-slate-600 dark:text-slate-400">
                {{ truncate(notification.recipient, 30) }}
              </td>
              <td class="px-6 py-4 text-sm text-slate-600 dark:text-slate-400">
                {{ truncate(notification.message, 50) }}
              </td>
              <td class="whitespace-nowrap px-6 py-4">
                <StatusBadge :status="notification.status" />
              </td>
              <td class="whitespace-nowrap px-6 py-4 text-sm text-slate-500 dark:text-slate-400">
                {{ formatDate(notification.created_at) }}
              </td>
              <td class="whitespace-nowrap px-6 py-4 text-right text-sm font-medium">
                <button
                  type="button"
                  class="rounded-md px-2 py-1 text-indigo-600 transition-colors hover:bg-indigo-50 hover:text-indigo-800 focus:outline-none focus:ring-2 focus:ring-indigo-500 dark:text-indigo-400 dark:hover:bg-indigo-500/10 dark:hover:text-indigo-300"
                  @click.stop="showDetail(notification)"
                >
                  Details
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <Pagination
        :has-next="hasMore"
        :has-prev="hasPrev"
        :page-size="PAGE_SIZE"
        :show-page-size="false"
        @next="loadNextPage"
        @prev="loadPrevPage"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  fetchProviders,
  getNotificationHistory,
  type HistoryFilters,
  type NotificationHistoryResponse,
  type NotificationLogEntry,
  type Provider
} from '../services/api'
import StatusBadge from './StatusBadge.vue'
import Pagination from './Pagination.vue'

const PAGE_SIZE = 50
const PROVIDER_TYPES = ['telegram', 'email']
const STATUSES = ['pending', 'sent', 'failed', 'retrying']

interface Filters {
  provider_id: string
  provider_type: string
  status: string
  date_from: string
  date_to: string
  include_tests: boolean
}

const DEFAULT_FILTERS: Filters = {
  provider_id: '',
  provider_type: '',
  status: '',
  date_from: '',
  date_to: '',
  include_tests: true
}

const emit = defineEmits<{
  (event: 'show-detail', notification: NotificationLogEntry): void
}>()

const route = useRoute()
const router = useRouter()

const notifications = ref<NotificationLogEntry[]>([])
const providers = ref<Provider[]>([])
const loading = ref(true)
const error = ref<string | null>(null)
const filters = ref<Filters>(filtersFromQuery(route?.query ?? {}))
const cursor = ref<number | null>(null)
const cursorHistory = ref<(number | null)[]>([])
const nextCursor = ref<number | null>(null)

const hasMore = computed(() => nextCursor.value !== null)
const hasPrev = computed(() => cursorHistory.value.length > 0)

function firstQueryValue(value: unknown): string {
  if (Array.isArray(value)) {
    return typeof value[0] === 'string' ? value[0] : ''
  }
  return typeof value === 'string' ? value : ''
}

function filtersFromQuery(query: Record<string, unknown>): Filters {
  const providerType = firstQueryValue(query.provider_type)
  const status = firstQueryValue(query.status)

  return {
    provider_id: firstQueryValue(query.provider_id),
    provider_type: PROVIDER_TYPES.includes(providerType) ? providerType : '',
    status: STATUSES.includes(status) ? status : '',
    date_from: firstQueryValue(query.date_from),
    date_to: firstQueryValue(query.date_to),
    include_tests: firstQueryValue(query.include_tests) !== 'false'
  }
}

function filtersToQuery(value: Filters): Record<string, string> {
  const query: Record<string, string> = {}
  if (value.provider_id) query.provider_id = value.provider_id
  if (value.provider_type) query.provider_type = value.provider_type
  if (value.status) query.status = value.status
  if (value.date_from) query.date_from = value.date_from
  if (value.date_to) query.date_to = value.date_to
  // The default is true, so only the opt-out needs to be shareable.
  if (!value.include_tests) query.include_tests = 'false'
  return query
}

function sameFilters(a: Filters, b: Filters): boolean {
  return (
    a.provider_id === b.provider_id &&
    a.provider_type === b.provider_type &&
    a.status === b.status &&
    a.date_from === b.date_from &&
    a.date_to === b.date_to &&
    a.include_tests === b.include_tests
  )
}

function sameQuery(current: Record<string, unknown>, next: Record<string, string>): boolean {
  const keys = Object.keys(next)
  if (keys.length !== Object.keys(current).length) return false
  return keys.every((key) => firstQueryValue(current[key]) === next[key])
}

/**
 * The history API compares dates against SQLite's DATETIME text
 * (`YYYY-MM-DD HH:MM:SS`), not RFC 3339, so send the matching shape.
 */
function toSqliteTimestamp(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toISOString().slice(0, 19).replace('T', ' ')
}

function buildRequest(): HistoryFilters {
  const request: HistoryFilters = {
    page_size: PAGE_SIZE,
    include_tests: filters.value.include_tests
  }

  if (filters.value.provider_id) request.provider_id = filters.value.provider_id
  if (filters.value.provider_type) request.provider_type = filters.value.provider_type
  if (filters.value.status) request.status = filters.value.status
  if (filters.value.date_from) request.date_from = toSqliteTimestamp(filters.value.date_from)
  if (filters.value.date_to) request.date_to = toSqliteTimestamp(filters.value.date_to)
  if (cursor.value !== null) request.cursor = cursor.value

  return request
}

let loadToken = 0

async function loadHistory(): Promise<void> {
  const token = ++loadToken
  loading.value = true
  error.value = null

  try {
    const response: NotificationHistoryResponse | null = await getNotificationHistory(buildRequest())
    if (token !== loadToken) return

    // The API serializes an empty SQL slice as null; treat it as no rows.
    notifications.value = response?.notifications ?? []
    const next = response?.pagination?.next_cursor
    nextCursor.value = typeof next === 'number' ? next : null
  } catch (err) {
    if (token !== loadToken) return

    notifications.value = []
    nextCursor.value = null
    error.value = err instanceof Error ? err.message : 'Failed to load notifications'
  } finally {
    if (token === loadToken) {
      loading.value = false
    }
  }
}

async function loadProviders(): Promise<void> {
  try {
    providers.value = await fetchProviders()
  } catch (err) {
    // The provider list only powers a filter; history remains usable without it.
    console.error('Error loading providers:', err)
  }
}

function resetCursor(): void {
  cursor.value = null
  cursorHistory.value = []
  nextCursor.value = null
}

/**
 * Mirrors the active filters into the address bar. The watcher below ignores
 * this write because the parsed query already matches the local filters, so a
 * filter change still results in exactly one history request.
 */
function syncQuery(): void {
  const next = filtersToQuery(filters.value)
  if (sameQuery(route?.query ?? {}, next)) return
  void router?.replace({ query: next })
}

function updateFilter<K extends keyof Filters>(field: K, value: Filters[K]): void {
  if (filters.value[field] === value) return

  filters.value = { ...filters.value, [field]: value }
  resetCursor()
  syncQuery()
  void loadHistory()
}

function onSelectChange(
  field: 'provider_id' | 'provider_type' | 'status',
  event: Event
): void {
  updateFilter(field, (event.target as HTMLSelectElement).value)
}

function onDateChange(field: 'date_from' | 'date_to', event: Event): void {
  updateFilter(field, (event.target as HTMLInputElement).value)
}

function onIncludeTestsChange(event: Event): void {
  updateFilter('include_tests', (event.target as HTMLInputElement).checked)
}

function clearFilters(): void {
  filters.value = { ...DEFAULT_FILTERS }
  resetCursor()
  syncQuery()
  void loadHistory()
}

function loadNextPage(): void {
  if (nextCursor.value === null) return

  cursorHistory.value = [...cursorHistory.value, cursor.value]
  cursor.value = nextCursor.value
  void loadHistory()
}

function loadPrevPage(): void {
  if (cursorHistory.value.length === 0) return

  const history = [...cursorHistory.value]
  cursor.value = history.pop() ?? null
  cursorHistory.value = history
  void loadHistory()
}

function showDetail(notification: NotificationLogEntry): void {
  emit('show-detail', notification)
}

function truncate(text: string | null | undefined, length: number): string {
  if (!text) return ''
  return text.length > length ? `${text.slice(0, length)}…` : text
}

function formatDate(dateString: string | null | undefined): string {
  if (!dateString) return ''
  const date = new Date(dateString)
  return Number.isNaN(date.getTime()) ? dateString : date.toLocaleString()
}

/** Compact age for the mobile cards; the full timestamp stays in the title. */
function formatRelativeTime(dateString: string | null | undefined): string {
  if (!dateString) return ''
  const date = new Date(dateString)
  if (Number.isNaN(date.getTime())) return dateString

  const seconds = Math.round((Date.now() - date.getTime()) / 1000)
  if (seconds < 60) return 'just now'

  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes} min ago`

  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} hr ago`

  const days = Math.floor(hours / 24)
  if (days < 30) return `${days} day${days === 1 ? '' : 's'} ago`

  const months = Math.floor(days / 30)
  if (months < 12) return `${months} mo ago`

  return `${Math.floor(months / 12)} yr ago`
}

// Browser back/forward and hand-edited URLs update the filters. Our own
// router.replace calls land here too; sameFilters() makes them no-ops.
watch(
  () => route?.query,
  (query) => {
    if (!query) return

    const next = filtersFromQuery(query)
    if (sameFilters(next, filters.value)) return

    filters.value = next
    resetCursor()
    void loadHistory()
  }
)

onMounted(() => {
  void loadHistory()
  void loadProviders()
})
</script>
