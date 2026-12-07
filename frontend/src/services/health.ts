// Delivery-health aggregation for the dashboard's 24h strip.
//
// The dashboard fetches one page of recent history and counts the statuses
// client-side; the backend stays unchanged.

export interface DeliveryHealthCounts {
  sent: number
  failed: number
  retrying: number
  pending: number
}

/** Statuses counted by the 24h strip, in display order. */
export const DELIVERY_HEALTH_STATUSES = ['sent', 'failed', 'retrying', 'pending'] as const

export type DeliveryHealthStatus = (typeof DELIVERY_HEALTH_STATUSES)[number]

export function emptyDeliveryHealth(): DeliveryHealthCounts {
  return { sent: 0, failed: 0, retrying: 0, pending: 0 }
}

/**
 * Counts delivery statuses in the given history rows. Unknown statuses are
 * ignored so a future backend status cannot inflate a known bucket.
 */
export function aggregateDeliveryHealth(
  entries: ReadonlyArray<{ status?: string | null }>,
): DeliveryHealthCounts {
  const counts = emptyDeliveryHealth()

  for (const entry of entries) {
    const status = entry.status?.toLowerCase()
    if (status && (DELIVERY_HEALTH_STATUSES as readonly string[]).includes(status)) {
      counts[status as DeliveryHealthStatus] += 1
    }
  }

  return counts
}
