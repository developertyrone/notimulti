<template>
  <div
    class="fixed inset-0 z-50 overflow-y-auto"
    role="dialog"
    aria-modal="true"
    aria-labelledby="provider-create-title"
  >
    <div class="fixed inset-0 bg-slate-900/60" aria-hidden="true" @click="requestClose"></div>

    <div
      class="fixed inset-y-0 right-0 flex w-full max-w-xl flex-col bg-white shadow-xl dark:bg-slate-900 dark:ring-1 dark:ring-slate-800"
    >
      <div class="flex items-start justify-between gap-4 border-b border-slate-200 px-6 py-5 dark:border-slate-800">
        <div>
          <h2 id="provider-create-title" class="text-lg font-semibold text-slate-900 dark:text-slate-100">
            New provider
          </h2>
          <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">
            The server validates the input, writes the config file, and the watcher applies it without a restart.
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
                class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                :aria-invalid="Boolean(fieldErrors.id)"
                aria-describedby="provider-id-hint"
              />
              <p id="provider-id-hint" class="mt-1 text-xs text-slate-500 dark:text-slate-400">
                Lowercase letters, numbers and hyphens. Cannot be changed after creation.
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
                class="mt-1 block w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-200 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:focus:ring-indigo-500/40"
                :aria-invalid="Boolean(fieldErrors.type)"
              >
                <option value="telegram">Telegram</option>
                <option value="email">Email</option>
              </select>
              <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
                Cannot be changed after creation.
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
                Stored write-only; it is never returned by the API.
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
                  Stored write-only; it is never returned by the API.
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
            :disabled="submitting"
            class="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-sm transition-colors hover:bg-indigo-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-60 dark:bg-indigo-500 dark:hover:bg-indigo-400 dark:focus:ring-offset-slate-900"
          >
            {{ submitting ? 'Saving…' : 'Create provider' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  ApiError,
  OfflineWriteError,
  createProvider,
  type CreatedProvider,
} from '../services/api'

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'created', provider: CreatedProvider): void
}>()

const providerId = ref('')
const providerType = ref<'telegram' | 'email'>('telegram')
const idInput = ref<HTMLInputElement | null>(null)
const submitting = ref(false)
const generalError = ref<string | null>(null)
const fieldErrors = ref<Record<string, string>>({})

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

// Switching type invalidates errors from the previous field set; values for
// the other type are kept locally but never sent.
watch(providerType, () => {
  fieldErrors.value = {}
  generalError.value = null
})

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

async function save(): Promise<void> {
  if (submitting.value) return

  submitting.value = true
  generalError.value = null
  fieldErrors.value = {}

  try {
    const created = await createProvider({
      id: providerId.value.trim(),
      type: providerType.value,
      enabled: true,
      config: buildConfig(),
    })

    // Never leave secret material in the DOM once the request has succeeded.
    telegram.botToken = ''
    email.password = ''

    emit('created', created)
  } catch (error) {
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
      generalError.value = error instanceof Error ? error.message : 'Could not create the provider.'
    }
  } finally {
    submitting.value = false
  }
}

function requestClose(): void {
  if (submitting.value) return
  emit('close')
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    requestClose()
  }
}

onMounted(() => {
  idInput.value?.focus()
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>
