<template>
  <section
    aria-labelledby="health-strip-heading"
    class="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm dark:border-slate-800 dark:bg-slate-900"
  >
    <div
      class="flex flex-wrap items-baseline justify-between gap-2 border-b border-slate-200 px-5 py-4 dark:border-slate-800"
    >
      <h2 id="health-strip-heading" class="text-sm font-semibold text-slate-900 dark:text-slate-100">
        Delivery health
      </h2>
      <p class="text-xs font-medium uppercase tracking-wide text-slate-500 dark:text-slate-400">
        Last 24 hours
      </p>
    </div>

    <div v-if="loading" class="px-5 py-6 text-sm text-slate-500 dark:text-slate-400">
      Loading delivery health…
    </div>

    <div v-else-if="error" role="alert" class="px-5 py-4">
      <p class="text-sm font-medium text-red-900 dark:text-red-200">
        Delivery history unavailable
      </p>
      <p class="mt-1 text-sm text-red-700 dark:text-red-300">{{ error }}</p>
    </div>

    <dl v-else class="grid grid-cols-2 sm:grid-cols-4">
      <div
        v-for="stat in stats"
        :key="stat.key"
        :data-testid="`health-${stat.key}`"
        :aria-label="`${stat.label} in the last 24 hours: ${stat.value}`"
        role="group"
        class="border-slate-200 px-5 py-4 even:border-l sm:border-l sm:first:border-l-0 dark:border-slate-800"
      >
        <dt class="text-xs font-medium uppercase tracking-wide text-slate-500 dark:text-slate-400">
          {{ stat.label }}
        </dt>
        <dd class="mt-1 text-2xl font-semibold tabular-nums" :class="stat.valueClass">
          {{ stat.value }}
        </dd>
      </div>
    </dl>

    <p
      v-if="partial && !loading && !error"
      class="border-t border-slate-200 px-5 py-2 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400"
    >
      Based on the latest page of deliveries.
    </p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  DELIVERY_HEALTH_STATUSES,
  type DeliveryHealthCounts,
  type DeliveryHealthStatus,
} from '../services/health'

interface Props {
  counts: DeliveryHealthCounts
  loading?: boolean
  error?: string | null
  partial?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  loading: false,
  error: null,
  partial: false,
})

const labels: Record<DeliveryHealthStatus, string> = {
  sent: 'Sent',
  failed: 'Failed',
  retrying: 'Retrying',
  pending: 'Pending',
}

const valueClasses: Record<DeliveryHealthStatus, string> = {
  sent: 'text-emerald-600 dark:text-emerald-400',
  failed: 'text-red-600 dark:text-red-400',
  retrying: 'text-amber-600 dark:text-amber-400',
  pending: 'text-slate-600 dark:text-slate-300',
}

const stats = computed(() =>
  DELIVERY_HEALTH_STATUSES.map((key) => ({
    key,
    label: labels[key],
    value: props.counts[key],
    valueClass: valueClasses[key],
  })),
)
</script>
