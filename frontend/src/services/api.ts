// API service for communication with notification server backend

import { getStoredApiKey, requireApiKey } from './auth'
import { isOffline, markOffline, markOnline } from './connection'

const API_BASE_URL = import.meta.env.VITE_API_URL || window.location.origin
const JSON_HEADERS = { 'Content-Type': 'application/json' }

/** Shown when a write is rejected because the stored key is not an admin key. */
export const WRITE_FORBIDDEN_MESSAGE = 'This key cannot modify providers.'

/** A field-level validation error returned by the API. */
export interface ApiFieldError {
  field: string
  message: string
}

/** An HTTP failure with the status attached, so views can react precisely. */
export class ApiError extends Error {
  readonly status: number
  /** Field-level errors from a 400 (validation) or 409 (duplicate id). */
  readonly details: ApiFieldError[]

  constructor(status: number, message: string, details: ApiFieldError[] = []) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.details = details
  }
}

/** Refused before touching the network because the server is unreachable. */
export class OfflineWriteError extends Error {
  constructor() {
    super('Cannot reach the notification server. Write actions are disabled.')
    this.name = 'OfflineWriteError'
  }
}

/**
 * Maps a non-OK response to an error. A 403 on a write means the key is valid
 * but lacks admin authority: the caller should show this message inline, not
 * reopen the key prompt (which is reserved for 401).
 */
export function apiErrorForResponse(method: string, status: number): ApiError {
  if (status === 403 && method.toUpperCase() !== 'GET') {
    return new ApiError(status, WRITE_FORBIDDEN_MESSAGE)
  }
  return new ApiError(status, `HTTP error! status: ${status}`)
}

/**
 * Builds an ApiError from a non-OK response, preserving the server's message
 * and any field-level details. A 403 on a write keeps the admin-key message.
 */
async function apiErrorFromResponse(method: string, response: Response): Promise<ApiError> {
  if (response.status === 403 && method.toUpperCase() !== 'GET') {
    return apiErrorForResponse(method, response.status)
  }

  let message = `HTTP error! status: ${response.status}`
  let details: ApiFieldError[] = []

  try {
    const body = await response.json()
    if (body && typeof body === 'object') {
      if (typeof body.error === 'string' && body.error) {
        message = body.error
      }
      if (Array.isArray(body.details)) {
        details = body.details.filter(
          (detail: unknown): detail is ApiFieldError =>
            typeof detail === 'object' &&
            detail !== null &&
            typeof (detail as ApiFieldError).field === 'string' &&
            typeof (detail as ApiFieldError).message === 'string'
        )
      }
    }
  } catch {
    // Non-JSON error responses keep the status-based message.
  }

  return new ApiError(response.status, message, details)
}

function apiKeyHeaders(key: string | null): Record<string, string> {
  return key ? { ...JSON_HEADERS, 'X-API-Key': key } : { ...JSON_HEADERS }
}

function networkErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : 'Network request failed'
}

async function send(path: string, init: RequestInit, key: string | null): Promise<Response> {
  try {
    const response = await fetch(`${API_BASE_URL}${path}`, {
      ...init,
      headers: apiKeyHeaders(key),
    })
    // Any HTTP response means the server is reachable, including 4xx/5xx.
    markOnline()
    return response
  } catch (error) {
    markOffline(networkErrorMessage(error))
    throw error
  }
}

async function request(path: string, init: RequestInit = {}): Promise<Response> {
  const method = (init.method ?? 'GET').toUpperCase()
  if (method !== 'GET' && isOffline.value) {
    // Never queue a mutation against a server we know is unreachable.
    throw new OfflineWriteError()
  }

  let response = await send(path, init, getStoredApiKey())

  // A 401 means the UI needs a key. Wait for one submission, then retry the
  // same request so the view loads without a manual refresh.
  while (response.status === 401) {
    const key = await requireApiKey()
    response = await send(path, init, key)
  }

  return response
}

/**
 * Checks a candidate key against a gated endpoint without storing it.
 * Returns false for rejected keys and network failures.
 */
export async function validateApiKey(key: string): Promise<boolean> {
  try {
    const response = await fetch(`${API_BASE_URL}/api/v1/providers`, {
      method: 'GET',
      headers: apiKeyHeaders(key),
    })
    markOnline()
    return response.ok
  } catch (error) {
    markOffline(networkErrorMessage(error))
    return false
  }
}

/**
 * Probes the unauthenticated health endpoint so the banner can recover
 * without forcing a key prompt. Returns true when the server answered.
 */
export async function checkServerReachable(): Promise<boolean> {
  try {
    await fetch(`${API_BASE_URL}/api/v1/health`, { method: 'GET' })
    markOnline()
    return true
  } catch (error) {
    markOffline(networkErrorMessage(error))
    return false
  }
}

export interface Provider {
  id: string
  type: string
  status: string
  last_updated: string
  error_message?: string
  config_checksum?: string
  last_test_at?: string
  last_test_status?: string
  /** When the registry last probed the provider; absent until the first probe. */
  status_checked_at?: string
  /** Whether the config file currently enables the provider. */
  enabled?: boolean
  /** Provider-specific config with secret values masked out. */
  config?: Record<string, unknown>
  /** Why the watcher could not apply the latest config file, if it failed. */
  reload_error?: string
}

/** The detail endpoint additionally exposes the editable fields. */
export type ProviderDetail = Provider

export interface ProvidersResponse {
  providers: Provider[]
  count: number
}

export interface CreateProviderInput {
  id: string
  type: 'telegram' | 'email'
  enabled?: boolean
  config: Record<string, unknown>
}

export interface CreatedProvider {
  id: string
  type: string
  enabled: boolean
  config_checksum: string
}

/** The summary every provider write returns. */
export type UpdatedProvider = CreatedProvider

export interface UpdateProviderInput {
  id: string
  type: 'telegram' | 'email'
  enabled: boolean
  config: Record<string, unknown>
}

export interface NotificationLogEntry {
  id: number
  provider_id: string
  provider_type: string
  recipient: string
  message: string
  subject?: string | null
  metadata?: any
  priority: string
  status: string
  error_message?: string | null
  attempts: number
  created_at: string
  delivered_at?: string | null
  is_test: boolean
}

export interface NotificationHistoryResponse {
  /** The API serialises an empty slice as null; callers must treat it as []. */
  notifications: NotificationLogEntry[] | null
  pagination: {
    page_size: number
    has_more: boolean
    next_cursor?: number
  }
}

export interface HistoryFilters {
  provider_id?: string
  provider_type?: string
  status?: string
  date_from?: string
  date_to?: string
  include_tests?: boolean
  cursor?: number
  page_size?: number
}

/**
 * Fetches the list of all providers from the backend
 * @returns Promise resolving to providers array
 * @throws Error if the request fails
 */
export async function fetchProviders(): Promise<Provider[]> {
  try {
    const response = await request('/api/v1/providers', { method: 'GET' })

    if (!response.ok) {
      throw apiErrorForResponse('GET', response.status)
    }

    const data: ProvidersResponse = await response.json()
    return data.providers || []
  } catch (error) {
    console.error('Failed to fetch providers:', error)
    throw error
  }
}

/**
 * Creates a provider. The server validates the input, writes the config file
 * atomically, and returns the checksum the watcher will apply.
 * @throws ApiError with field details on validation failures or 409 duplicate
 */
export async function createProvider(input: CreateProviderInput): Promise<CreatedProvider> {
  const response = await request('/api/v1/providers', {
    method: 'POST',
    body: JSON.stringify(input),
  })

  if (!response.ok) {
    throw await apiErrorFromResponse('POST', response)
  }

  return await response.json()
}

/**
 * Replaces a provider's mutable fields. The server keeps a blank secret and
 * rejects a changed id or type. The returned checksum is the value the watcher
 * must report before the change counts as applied.
 */
export async function updateProvider(
  id: string,
  input: UpdateProviderInput
): Promise<UpdatedProvider> {
  const response = await request(`/api/v1/providers/${id}`, {
    method: 'PUT',
    body: JSON.stringify(input),
  })

  if (!response.ok) {
    throw await apiErrorFromResponse('PUT', response)
  }

  return await response.json()
}

/** Toggles enabled without resending the config or its secrets. */
export async function setProviderEnabled(id: string, enabled: boolean): Promise<UpdatedProvider> {
  const response = await request(`/api/v1/providers/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ enabled }),
  })

  if (!response.ok) {
    throw await apiErrorFromResponse('PATCH', response)
  }

  return await response.json()
}

/**
 * Deletes a provider's config file. The server keeps the provider's
 * notification history as an audit trail; only the configuration is removed.
 */
export async function deleteProvider(id: string): Promise<void> {
  const response = await request(`/api/v1/providers/${id}`, { method: 'DELETE' })

  if (!response.ok) {
    throw await apiErrorFromResponse('DELETE', response)
  }
}

/**
 * Fetches detailed information for a specific provider
 * @param id - The provider ID
 * @returns Promise resolving to provider details
 * @throws Error if the request fails or provider not found (404)
 */
export async function fetchProviderDetail(id: string): Promise<ProviderDetail> {
  try {
    const response = await request(`/api/v1/providers/${id}`, { method: 'GET' })

    if (!response.ok) {
      if (response.status === 404) {
        throw new Error(`Provider not found: ${id}`)
      }
      throw apiErrorForResponse('GET', response.status)
    }

    const data: Provider = await response.json()
    return data
  } catch (error) {
    console.error(`Failed to fetch provider detail for ${id}:`, error)
    throw error
  }
}

/**
 * Fetches notification history with optional filters and pagination
 * @param filters - Query filters for notification history
 * @returns Promise resolving to notification history with pagination
 * @throws Error if the request fails
 */
export async function getNotificationHistory(filters?: HistoryFilters): Promise<NotificationHistoryResponse> {
  try {
    const params = new URLSearchParams()
    if (filters?.provider_id) params.append('provider_id', filters.provider_id)
    if (filters?.provider_type) params.append('provider_type', filters.provider_type)
    if (filters?.status) params.append('status', filters.status)
    if (filters?.date_from) params.append('date_from', filters.date_from)
    if (filters?.date_to) params.append('date_to', filters.date_to)
    if (filters?.include_tests !== undefined) params.append('include_tests', String(filters.include_tests))
    if (filters?.cursor) params.append('cursor', String(filters.cursor))
    if (filters?.page_size) params.append('page_size', String(filters.page_size))

    const response = await request(`/api/v1/notifications/history?${params}`, { method: 'GET' })

    if (!response.ok) {
      throw apiErrorForResponse('GET', response.status)
    }

    return await response.json()
  } catch (error) {
    console.error('Failed to fetch notification history:', error)
    throw error
  }
}

/**
 * Fetches detailed information for a specific notification
 * @param id - The notification log entry ID
 * @returns Promise resolving to notification details
 * @throws Error if the request fails or notification not found (404)
 */
export async function getNotificationDetail(id: number): Promise<NotificationLogEntry> {
  try {
    const response = await request(`/api/v1/notifications/${id}`, { method: 'GET' })

    if (!response.ok) {
      if (response.status === 404) {
        throw new Error(`Notification not found: ${id}`)
      }
      throw apiErrorForResponse('GET', response.status)
    }

    return await response.json()
  } catch (error) {
    console.error(`Failed to fetch notification detail for ${id}:`, error)
    throw error
  }
}

/** The outcome of a real test delivery through a provider. */
export interface ProviderTestResult {
  result: 'success' | 'failed'
  message: string
  /** The provider's actual error text when the test delivery failed. */
  error_details?: string
  tested_at: string
}

/**
 * Tests a provider configuration by sending a test notification
 * @param providerId - The provider ID to test
 * @returns Promise resolving to test result
 * @throws Error if the request fails
 */
export async function testProvider(providerId: string): Promise<ProviderTestResult> {
  try {
    const response = await request(`/api/v1/providers/${providerId}/test`, { method: 'POST' })

    if (!response.ok) {
      throw apiErrorForResponse('POST', response.status)
    }

    return await response.json()
  } catch (error) {
    console.error(`Failed to test provider ${providerId}:`, error)
    throw error
  }
}
