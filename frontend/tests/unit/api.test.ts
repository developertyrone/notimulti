import { describe, it, expect, beforeEach, vi } from 'vitest'
import {
  ApiError,
  WRITE_FORBIDDEN_MESSAGE,
  apiErrorForResponse,
  checkServerReachable,
  createProvider,
  deleteProvider,
  fetchProviders,
  fetchProviderDetail,
  setProviderEnabled,
  testProvider,
  updateProvider
} from '../../src/services/api'
import { isAuthRequired, provideApiKey } from '../../src/services/auth'
import { isOffline, markOffline, markOnline } from '../../src/services/connection'

// Mock fetch globally
global.fetch = vi.fn()

describe('API Service', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    window.localStorage.clear()
    markOnline()
  })

  const baseUrl = window.location.origin

  describe('API key header', () => {
    it('adds X-API-Key from localStorage when a key is stored', async () => {
      window.localStorage.setItem('notimulti_api_key', 'nm_test_key')
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        json: async () => ({ providers: [], count: 0 })
      })

      await fetchProviders()

      expect(global.fetch).toHaveBeenCalledWith(
        `${baseUrl}/api/v1/providers`,
        expect.objectContaining({
          method: 'GET',
          headers: {
            'Content-Type': 'application/json',
            'X-API-Key': 'nm_test_key'
          }
        })
      )
    })
  })

  describe('401 handling', () => {
    it('raises auth-required and retries the failed request with the submitted key', async () => {
      ;(global.fetch as any)
        .mockResolvedValueOnce({ ok: false, status: 401 })
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({ providers: [], count: 0 })
        })

      const pending = fetchProviders()

      await vi.waitFor(() => expect(isAuthRequired.value).toBe(true))
      expect(global.fetch).toHaveBeenCalledTimes(1)

      provideApiKey('nm_valid_key')

      await expect(pending).resolves.toEqual([])
      expect(global.fetch).toHaveBeenCalledTimes(2)
      expect((global.fetch as any).mock.calls[1][1].headers).toEqual({
        'Content-Type': 'application/json',
        'X-API-Key': 'nm_valid_key'
      })
    })
  })

  describe('connection state', () => {
    it('marks the server offline when a request cannot be sent, then online once it answers', async () => {
      ;(global.fetch as any).mockRejectedValueOnce(new Error('Network down'))

      await expect(fetchProviders()).rejects.toThrow('Network down')
      expect(isOffline.value).toBe(true)

      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        json: async () => ({ providers: [], count: 0 })
      })

      await fetchProviders()
      expect(isOffline.value).toBe(false)
    })

    it('probes the unauthenticated health endpoint', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({ ok: true })

      await expect(checkServerReachable()).resolves.toBe(true)

      expect(global.fetch).toHaveBeenCalledWith(`${baseUrl}/api/v1/health`, { method: 'GET' })
      expect(isOffline.value).toBe(false)
    })

    it('keeps the banner state when the health probe fails', async () => {
      ;(global.fetch as any).mockRejectedValueOnce(new Error('connect ECONNREFUSED'))

      await expect(checkServerReachable()).resolves.toBe(false)

      expect(isOffline.value).toBe(true)
    })
  })

  describe('403 handling', () => {
    it('maps a 403 on a write to the admin-key message', () => {
      const error = apiErrorForResponse('POST', 403)

      expect(error).toBeInstanceOf(ApiError)
      expect(error.status).toBe(403)
      expect(error.message).toBe(WRITE_FORBIDDEN_MESSAGE)
      expect(isAuthRequired.value).toBe(false)
    })

    it('keeps the generic message for a 403 on a read', () => {
      expect(apiErrorForResponse('GET', 403).message).toBe('HTTP error! status: 403')
    })

    it('surfaces the admin-key message from a write request', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({ ok: false, status: 403 })

      await expect(testProvider('ops-telegram')).rejects.toThrow(WRITE_FORBIDDEN_MESSAGE)
      expect(isAuthRequired.value).toBe(false)
    })
  })

  describe('offline guard', () => {
    it('refuses to start a write while the server is unreachable', async () => {
      markOffline()

      await expect(testProvider('ops-telegram')).rejects.toThrow(
        'Write actions are disabled'
      )
      expect(global.fetch).not.toHaveBeenCalled()
    })

    it('still allows reads so polling can detect recovery', async () => {
      markOffline()
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        json: async () => ({ providers: [], count: 0 })
      })

      await expect(fetchProviders()).resolves.toEqual([])
      expect(isOffline.value).toBe(false)
    })
  })

  describe('fetchProviders', () => {
    it('should fetch providers successfully', async () => {
      const mockData = {
        providers: [
          {
            id: 'test-1',
            type: 'telegram',
            status: 'active',
            last_updated: '2025-01-01T00:00:00Z'
          },
          {
            id: 'test-2',
            type: 'email',
            status: 'error',
            last_updated: '2025-01-01T00:00:00Z',
            error_message: 'Connection failed'
          }
        ],
        count: 2
      }

      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        json: async () => mockData
      })

      const result = await fetchProviders()

      expect(result).toEqual(mockData.providers)
      expect(global.fetch).toHaveBeenCalledWith(
        `${baseUrl}/api/v1/providers`,
        expect.objectContaining({
          method: 'GET',
          headers: { 'Content-Type': 'application/json' }
        })
      )
    })

    it('should throw error on HTTP error', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 500
      })

      await expect(fetchProviders()).rejects.toThrow('HTTP error! status: 500')
    })

    it('should handle network error', async () => {
      ;(global.fetch as any).mockRejectedValueOnce(new Error('Network error'))

      await expect(fetchProviders()).rejects.toThrow('Network error')
    })

    it('should return empty array when no providers', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        json: async () => ({ providers: [], count: 0 })
      })

      const result = await fetchProviders()

      expect(result).toEqual([])
    })
  })

  describe('createProvider', () => {
    const input = {
      id: 'ops-telegram',
      type: 'telegram' as const,
      enabled: true,
      config: {
        bot_token: '123456:token',
        default_chat_id: '987654321'
      }
    }

    it('posts the payload and returns the created summary', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        status: 201,
        json: async () => ({
          id: 'ops-telegram',
          type: 'telegram',
          enabled: true,
          config_checksum: 'checksum-1'
        })
      })

      const result = await createProvider(input)

      expect(result).toEqual({
        id: 'ops-telegram',
        type: 'telegram',
        enabled: true,
        config_checksum: 'checksum-1'
      })
      expect(global.fetch).toHaveBeenCalledWith(
        `${baseUrl}/api/v1/providers`,
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify(input),
          headers: { 'Content-Type': 'application/json' }
        })
      )
    })

    it('preserves field details from a validation failure', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 400,
        json: async () => ({
          error: 'validation failed',
          details: [{ field: 'port', message: 'port must be between 1 and 65535' }]
        })
      })

      await expect(createProvider(input)).rejects.toMatchObject({
        status: 400,
        message: 'validation failed',
        details: [{ field: 'port', message: 'port must be between 1 and 65535' }]
      })
    })

    it('preserves the duplicate-id field detail from a 409', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 409,
        json: async () => ({
          error: 'provider id already exists',
          details: [{ field: 'id', message: 'provider id "ops-telegram" already exists' }]
        })
      })

      await expect(createProvider(input)).rejects.toMatchObject({
        status: 409,
        details: [{ field: 'id', message: 'provider id "ops-telegram" already exists' }]
      })
    })

    it('maps a 403 to the admin-key message', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 403,
        json: async () => ({ error: 'admin key required' })
      })

      await expect(createProvider(input)).rejects.toThrow(WRITE_FORBIDDEN_MESSAGE)
      expect(isAuthRequired.value).toBe(false)
    })
  })

  describe('deleteProvider', () => {
    it('sends DELETE and resolves on 204', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({ ok: true, status: 204 })

      await expect(deleteProvider('ops-telegram')).resolves.toBeUndefined()

      expect(global.fetch).toHaveBeenCalledWith(
        `${baseUrl}/api/v1/providers/ops-telegram`,
        expect.objectContaining({
          method: 'DELETE',
          headers: { 'Content-Type': 'application/json' }
        })
      )
    })

    it('maps a 403 to the admin-key message', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 403,
        json: async () => ({ error: 'admin key required' })
      })

      await expect(deleteProvider('ops-telegram')).rejects.toThrow(WRITE_FORBIDDEN_MESSAGE)
      expect(isAuthRequired.value).toBe(false)
    })

    it('surfaces a 404 as a not-found error', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 404,
        json: async () => ({ error: 'provider not found' })
      })

      await expect(deleteProvider('never-existed')).rejects.toMatchObject({
        status: 404,
        message: 'provider not found'
      })
    })
  })

  describe('fetchProviderDetail', () => {
    it('should fetch provider detail successfully', async () => {
      const mockProvider = {
        id: 'test-provider',
        type: 'telegram',
        status: 'active',
        last_updated: '2025-01-01T00:00:00Z',
        config_checksum: 'abc123'
      }

      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        json: async () => mockProvider
      })

      const result = await fetchProviderDetail('test-provider')

      expect(result).toEqual(mockProvider)
      expect(global.fetch).toHaveBeenCalledWith(
        `${baseUrl}/api/v1/providers/test-provider`,
        expect.objectContaining({
          method: 'GET',
          headers: { 'Content-Type': 'application/json' }
        })
      )
    })

    it('should throw error on 404', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 404
      })

      await expect(fetchProviderDetail('non-existent')).rejects.toThrow(
        'Provider not found: non-existent'
      )
    })

    it('should throw error on other HTTP errors', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 500
      })

      await expect(fetchProviderDetail('test-provider')).rejects.toThrow(
        'HTTP error! status: 500'
      )
    })

    it('should handle network error', async () => {
      ;(global.fetch as any).mockRejectedValueOnce(new Error('Network error'))

      await expect(fetchProviderDetail('test-provider')).rejects.toThrow('Network error')
    })
  })

  describe('updateProvider', () => {
    const input = {
      id: 'ops-telegram',
      type: 'telegram' as const,
      enabled: true,
      config: {
        bot_token: '',
        default_chat_id: '987654321'
      }
    }

    it('puts the mutable fields and returns the new checksum', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          id: 'ops-telegram',
          type: 'telegram',
          enabled: true,
          config_checksum: 'checksum-2'
        })
      })

      const result = await updateProvider('ops-telegram', input)

      expect(result.config_checksum).toBe('checksum-2')
      expect(global.fetch).toHaveBeenCalledWith(
        `${baseUrl}/api/v1/providers/ops-telegram`,
        expect.objectContaining({
          method: 'PUT',
          body: JSON.stringify(input),
          headers: { 'Content-Type': 'application/json' }
        })
      )
    })

    it('preserves validation field details', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 400,
        json: async () => ({
          error: 'validation failed',
          details: [{ field: 'default_chat_id', message: 'default_chat_id must be a valid integer' }]
        })
      })

      await expect(updateProvider('ops-telegram', input)).rejects.toMatchObject({
        status: 400,
        details: [{ field: 'default_chat_id', message: 'default_chat_id must be a valid integer' }]
      })
    })

    it('maps a 403 to the admin-key message', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 403,
        json: async () => ({ error: 'admin key required' })
      })

      await expect(updateProvider('ops-telegram', input)).rejects.toThrow(WRITE_FORBIDDEN_MESSAGE)
    })
  })

  describe('setProviderEnabled', () => {
    it('patches only the enabled flag', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          id: 'ops-telegram',
          type: 'telegram',
          enabled: false,
          config_checksum: 'checksum-3'
        })
      })

      const result = await setProviderEnabled('ops-telegram', false)

      expect(result.enabled).toBe(false)
      expect(global.fetch).toHaveBeenCalledWith(
        `${baseUrl}/api/v1/providers/ops-telegram`,
        expect.objectContaining({
          method: 'PATCH',
          body: JSON.stringify({ enabled: false }),
          headers: { 'Content-Type': 'application/json' }
        })
      )
    })

    it('maps a 403 to the admin-key message', async () => {
      ;(global.fetch as any).mockResolvedValueOnce({
        ok: false,
        status: 403,
        json: async () => ({ error: 'admin key required' })
      })

      await expect(setProviderEnabled('ops-telegram', false)).rejects.toThrow(
        WRITE_FORBIDDEN_MESSAGE
      )
    })
  })
})
