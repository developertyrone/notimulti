import { describe, it, expect, beforeEach, vi } from 'vitest'
import { fetchProviders, fetchProviderDetail } from '../../src/services/api'
import { isAuthRequired, provideApiKey } from '../../src/services/auth'

// Mock fetch globally
global.fetch = vi.fn()

describe('API Service', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    window.localStorage.clear()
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
})
