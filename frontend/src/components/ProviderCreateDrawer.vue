<template>
  <div
    class="fixed inset-0 z-50 overflow-y-auto"
    role="dialog"
    aria-modal="true"
    aria-labelledby="provider-form-title"
  >
    <div class="fixed inset-0 bg-slate-900/60" aria-hidden="true" @click="requestClose"></div>

    <div
      class="fixed inset-y-0 right-0 flex w-full max-w-xl flex-col bg-white shadow-xl dark:bg-slate-900 dark:ring-1 dark:ring-slate-800"
    >
      <div class="flex items-start justify-between gap-4 border-b border-slate-200 px-6 py-5 dark:border-slate-800">
        <div>
          <h2 id="provider-form-title" class="text-lg font-semibold text-slate-900 dark:text-slate-100">
            {{ isEdit ? 'Edit provider' : 'New provider' }}
          </h2>
          <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
            <template v-if="isEdit">
              Saving writes the config file; the change is applied only when the watcher reloads it.
              Leave a secret blank to keep the stored value.
            </template>
            <template v-else>
              The server validates the input, writes the config file, and the watcher applies it without a restart.
            </template>
          </p>
        </div>
        <button
          type="button"
          class="rounded-md p-1.5 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-200"
          aria-label="Close"
          @click="requestClose"
        >
          <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12" />
          </svg>
        </button>
      </div>

      <form class="flex flex-1 flex-col overflow-y-auto" @submit.prevent="save">
        <div class="flex-1 space-y-5 px-6 py-5">
          <div
            v-if="generalError"
            role="alert"
            class="rounded-lg border border-red-200 bg-red-50 p-3 text-sm text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
          >
            {{ generalError }}
          </div>

          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <label for="provider-id" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                Provider ID
              </label>
              <input
                id="provider-id"
                ref="idInput"
                v-model="providerId"
                type="text"
                autocomplete="off"
                autocapitalize="off"
                spellcheck="false"
                placeholder="ops-telegram"
                :disabled="isEdit"
                :readonly="isEdit"
                class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40 dark:disabled:bg-slate-800 dark:disabled:text-slate-400"
                :aria-invalid="Boolean(fieldErrors.id)"
                aria-describedby="provider-id-hint"
              />
              <p id="provider-id-hint" class="mt-1 text-xs text-slate-500 dark:text-slate-400">
                {{ isEdit ? 'The id is immutable after creation.' : 'Lowercase letters, numbers and hyphens. Cannot be changed after creation.' }}
              </p>
              <p v-if="fieldErrors.id" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                {{ fieldErrors.id }}
              </p>
            </div>

            <div>
              <label for="provider-type" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                Provider type
              </label>
              <select
                id="provider-type"
                v-model="providerType"
                :disabled="isEdit"
                class="mt-1 block w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40 dark:disabled:bg-slate-800 dark:disabled:text-slate-400"
                :aria-invalid="Boolean(fieldErrors.type)"
              >
                <option value="telegram">Telegram</option>
                <option value="email">Email</option>
              </select>
              <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
                {{ isEdit ? 'The type is immutable after creation.' : 'Cannot be changed after creation.' }}
              </p>
              <p v-if="fieldErrors.type" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                {{ fieldErrors.type }}
              </p>
            </div>
          </div>

          <fieldset v-if="providerType === 'telegram'" class="space-y-4">
            <legend class="text-sm font-semibold text-slate-900 dark:text-slate-100">Telegram</legend>

            <div>
              <label for="telegram-bot-token" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                Bot token
              </label>
              <input
                id="telegram-bot-token"
                v-model="telegram.botToken"
                type="password"
                autocomplete="new-password"
                spellcheck="false"
                class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                :aria-invalid="Boolean(fieldErrors.bot_token)"
              />
              <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
                {{ isEdit ? 'Leave blank to keep the stored token.' : 'Stored write-only; it is never returned by the API.' }}
              </p>
              <p v-if="fieldErrors.bot_token" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                {{ fieldErrors.bot_token }}
              </p>
            </div>

            <div class="grid gap-4 sm:grid-cols-2">
              <div>
                <label for="telegram-chat-id" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                  Default chat ID
                </label>
                <input
                  id="telegram-chat-id"
                  v-model="telegram.defaultChatId"
                  type="text"
                  inputmode="numeric"
                  placeholder="987654321"
                  class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                  :aria-invalid="Boolean(fieldErrors.default_chat_id)"
                />
                <p v-if="fieldErrors.default_chat_id" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                  {{ fieldErrors.default_chat_id }}
                </p>
              </div>

              <div>
                <label for="telegram-parse-mode" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                  Parse mode
                </label>
                <select
                  id="telegram-parse-mode"
                  v-model="telegram.parseMode"
                  class="mt-1 block w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                >
                  <option value="HTML">HTML</option>
                  <option value="MarkdownV2">MarkdownV2</option>
                  <option value="Markdown">Markdown</option>
                </select>
              </div>
            </div>

            <div class="max-w-xs">
              <label for="telegram-timeout" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                Timeout (seconds)
              </label>
              <input
                id="telegram-timeout"
                v-model.number="telegram.timeoutSeconds"
                type="number"
                min="1"
                class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
              />
            </div>
          </fieldset>

          <fieldset v-else class="space-y-4">
            <legend class="text-sm font-semibold text-slate-900 dark:text-slate-100">Email</legend>

            <div class="grid gap-4 sm:grid-cols-3">
              <div class="sm:col-span-2">
                <label for="email-host" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                  SMTP host
                </label>
                <input
                  id="email-host"
                  v-model="email.host"
                  type="text"
                  autocomplete="off"
                  placeholder="smtp.example.com"
                  class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                  :aria-invalid="Boolean(fieldErrors.host)"
                />
                <p v-if="fieldErrors.host" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                  {{ fieldErrors.host }}
                </p>
              </div>

              <div>
                <label for="email-port" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                  Port
                </label>
                <input
                  id="email-port"
                  v-model.number="email.port"
                  type="number"
                  min="1"
                  max="65535"
                  class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                  :aria-invalid="Boolean(fieldErrors.port)"
                />
                <p v-if="fieldErrors.port" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                  {{ fieldErrors.port }}
                </p>
              </div>
            </div>

            <div class="grid gap-4 sm:grid-cols-2">
              <div>
                <label for="email-username" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                  Username
                </label>
                <input
                  id="email-username"
                  v-model="email.username"
                  type="text"
                  autocomplete="off"
                  class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                  :aria-invalid="Boolean(fieldErrors.username)"
                />
                <p v-if="fieldErrors.username" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                  {{ fieldErrors.username }}
                </p>
              </div>

              <div>
                <label for="email-password" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                  Password
                </label>
                <input
                  id="email-password"
                  v-model="email.password"
                  type="password"
                  autocomplete="new-password"
                  class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                  :aria-invalid="Boolean(fieldErrors.password)"
                />
                <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
                  {{ isEdit ? 'Leave blank to keep the stored password.' : 'Stored write-only; it is never returned by the API.' }}
                </p>
                <p v-if="fieldErrors.password" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                  {{ fieldErrors.password }}
                </p>
              </div>
            </div>

            <div>
              <label for="email-from" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                From address
              </label>
              <input
                id="email-from"
                v-model="email.from"
                type="email"
                autocomplete="off"
                placeholder="ops@example.com"
                class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                :aria-invalid="Boolean(fieldErrors.from)"
              />
              <p v-if="fieldErrors.from" role="alert" class="mt-1 text-sm text-red-600 dark:text-red-400">
                {{ fieldErrors.from }}
              </p>
            </div>

            <div class="flex flex-wrap items-center gap-6">
              <label class="inline-flex items-center gap-2 text-sm text-slate-700 dark:text-slate-300">
                <input
                  id="email-use-tls"
                  v-model="email.useTls"
                  type="checkbox"
                  class="h-4 w-4 rounded border-slate-300 text-indigo-600 focus:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950"
                />
                Use TLS
              </label>

              <div class="w-32">
                <label for="email-timeout" class="block text-sm font-medium text-slate-700 dark:text-slate-300">
                  Timeout (s)
                </label>
                <input
                  id="email-timeout"
                  v-model.number="email.timeoutSeconds"
                  type="number"
                  min="1"
                  class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                />
              </div>
            </div>
          </fieldset>
        </div>

        <div
          v-if="confirmingDiscard"
          role="alertdialog"
          aria-labelledby="discard-heading"
          class="border-t border-amber-200 bg-amber-50 px-6 py-4 dark:border-amber-500/30 dark:bg-amber-500/10"
        >
          <p id="discard-heading" class="text-sm font-semibold text-amber-900 dark:text-amber-200">
            Discard unsaved changes?
          </p>
          <p class="mt-1 text-sm text-amber-800 dark:text-amber-300">
            Your edits have not been saved. Closing now loses them.
          </p>
          <div class="mt-3 flex flex-wrap gap-3">
            <button
              type="button"
              class="rounded-lg border border-amber-300 bg-white px-3 py-1.5 text-sm font-medium text-amber-900 transition-colors hover:bg-amber-100 focus:outline-none focus:ring-2 focus:ring-amber-500 dark:border-amber-500/40 dark:bg-transparent dark:text-amber-200 dark:hover:bg-amber-500/10"
              @click="keepEditing"
            >
              Keep editing
            </button>
            <button
              type="button"
              class="rounded-lg bg-amber-600 px-3 py-1.5 text-sm font-semibold text-white transition-colors hover:bg-amber-700 focus:outline-none focus:ring-2 focus:ring-amber-500"
              @click="discardChanges"
            >
              Discard changes
            </button>
          </div>
        </div>

        <div class="flex items-center justify-end gap-3 border-t border-slate-200 px-6 py-4 dark:border-slate-800">
          <button
            type="button"
            class="rounded-lg border border-slate-300 px-4 py-2 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            :disabled="submitting"
            @click="requestClose"
          >
            Cancel
          </button>
          <button
            type="submit"
            :disabled="submitting || isOffline"
            :title="isOffline ? 'Server unreachable — writes are disabled' : undefined"
            class="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-sm transition-colors hover:bg-indigo-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-60 dark:bg-indigo-500 dark:hover:bg-indigo-400 dark:focus:ring-offset-slate-900"
          >
            {{ submitting ? 'Saving…' : isEdit ? 'Save changes' : 'Create provider' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  ApiError,
  OfflineWriteError,
  createProvider,
  updateProvider,
  type CreatedProvider,
  type UpdatedProvider,
} from '../services/api'
import { isOffline } from '../services/connection'

interface EditableProvider {
  id: string
  type: string
  enabled?: boolean
  config?: Record<string, unknown>
}

const props = defineProps<{
  /** Present for edit mode; absent for create mode. */
  provider?: EditableProvider | null
}>()

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'saving'): void
  (event: 'save-failed'): void
  (event: 'created', provider: CreatedProvider): void
  (event: 'updated', provider: UpdatedProvider): void
}>()

const isEdit = computed(() => Boolean(props.provider))

const providerId = ref('')
const providerType = ref<'telegram' | 'email'>('telegram')
const idInput = ref<HTMLInputElement | null>(null)
const submitting = ref(false)
const generalError = ref<string | null>(null)
const fieldErrors = ref<Record<string, string>>({})
const confirmingDiscard = ref(false)

const telegram = reactive({
  botToken: '',
  defaultChatId: '',
  parseMode: 'HTML',
  timeoutSeconds: 5,
})

const email = reactive({
  host: '',
  port: 587,
  username: '',
  password: '',
  from: '',
  useTls: true,
  timeoutSeconds: 10,
})

function stringValue(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function numberValue(value: unknown, fallback: number): number {
  const parsed = Number(value)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback
}

/**
 * Edit mode prefills every non-secret value. Secret fields always start blank:
 * an empty value means "keep the stored secret", and a stored secret is never
 * rendered back into the DOM.
 */
function prefill(provider: EditableProvider): void {
  providerId.value = provider.id
  providerType.value = provider.type === 'email' ? 'email' : 'telegram'
  const config = provider.config ?? {}

  if (providerType.value === 'telegram') {
    telegram.botToken = ''
    telegram.defaultChatId = String(config.default_chat_id ?? '')
    telegram.parseMode = stringValue(config.parse_mode) || 'HTML'
    telegram.timeoutSeconds = numberValue(config.timeout_seconds, 5)
  } else {
    email.host = stringValue(config.host) || stringValue(config.smtp_host)
    email.port = numberValue(config.port ?? config.smtp_port, 587)
    email.username = stringValue(config.username)
    email.password = ''
    email.from = stringValue(config.from) || stringValue(config.from_address)
    email.useTls = typeof config.use_tls === 'boolean' ? config.use_tls : true
    email.timeoutSeconds = numberValue(config.timeout_seconds, 10)
  }
}

if (props.provider) {
  prefill(props.provider)
}

// Switching type invalidates errors from the previous field set; values for
// the other type are kept locally but never sent.
watch(providerType, () => {
  fieldErrors.value = {}
  generalError.value = null
})

function snapshot(): string {
  return JSON.stringify({
    id: providerId.value,
    type: providerType.value,
    telegram: { ...telegram },
    email: { ...email }
  })
}

// Captured after prefill, so opening an untouched edit form is not "dirty".
const initialSnapshot = snapshot()

function hasUnsavedChanges(): boolean {
  return snapshot() !== initialSnapshot
}

function buildConfig(): Record<string, unknown> {
  if (providerType.value === 'telegram') {
    return {
      bot_token: telegram.botToken,
      default_chat_id: telegram.defaultChatId,
      parse_mode: telegram.parseMode,
      timeout_seconds: Number(telegram.timeoutSeconds),
    }
  }

  return {
    host: email.host,
    port: Number(email.port),
    username: email.username,
    password: email.password,
    from: email.from,
    use_tls: email.useTls,
    timeout_seconds: Number(email.timeoutSeconds),
  }
}

function clearSecrets(): void {
  // Never leave secret material in the DOM once the request has succeeded.
  telegram.botToken = ''
  email.password = ''
}

async function save(): Promise<void> {
  if (submitting.value) return

  submitting.value = true
  generalError.value = null
  fieldErrors.value = {}
  confirmingDiscard.value = false
  emit('saving')

  try {
    const config = buildConfig()

    if (props.provider) {
      const updated = await updateProvider(props.provider.id, {
        id: props.provider.id,
        type: providerType.value,
        enabled: props.provider.enabled ?? true,
        config,
      })
      clearSecrets()
      emit('updated', updated)
      return
    }

    const created = await createProvider({
      id: providerId.value.trim(),
      type: providerType.value,
      enabled: true,
      config,
    })
    clearSecrets()
    emit('created', created)
  } catch (error) {
    emit('save-failed')

    if (error instanceof ApiError && error.details.length > 0) {
      const mapped: Record<string, string> = {}
      for (const detail of error.details) {
        if (!mapped[detail.field]) {
          mapped[detail.field] = detail.message
        }
      }
      fieldErrors.value = mapped
    } else if (error instanceof ApiError || error instanceof OfflineWriteError) {
      generalError.value = error.message
    } else {
      generalError.value =
        error instanceof Error
          ? error.message
          : isEdit.value
            ? 'Could not save the provider.'
            : 'Could not create the provider.'
    }
  } finally {
    submitting.value = false
  }
}

function requestClose(): void {
  if (submitting.value) return

  if (hasUnsavedChanges() && !confirmingDiscard.value) {
    confirmingDiscard.value = true
    return
  }

  emit('close')
}

function keepEditing(): void {
  confirmingDiscard.value = false
}

function discardChanges(): void {
  emit('close')
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Escape') return
  if (confirmingDiscard.value) {
    keepEditing()
    return
  }
  requestClose()
}

onMounted(() => {
  if (!isEdit.value) {
    idInput.value?.focus()
  }
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>
